package bayeux

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bmizerany/assert"
)

// scriptedServer answers Bayeux requests in place of Salesforce. Each connect
// request takes the next reply from connects; when none is left the request
// blocks until the test ends, as a long poll with no events does.
//
// A connect request is held until the first subscribe request has arrived.
// The client starts polling as soon as the handshake succeeds, and a scripted
// reply taken before the test's subscription exists would be delivered to no
// subscriber.
type scriptedServer struct {
	mtx        sync.Mutex
	url        string
	requests   []request
	handshakes int
	connects   []connectReply
	subscribe  func(req request) string
	// handshake, when set, answers a handshake request. It returns "" to
	// accept the handshake.
	handshake  func(attempt int) string
	refreshes  int
	refreshErr error
	subscribed chan struct{}
	subscribe1 sync.Once
	done       chan struct{}
}

type connectReply struct {
	body string
	err  error
}

func newScriptedServer(t *testing.T, connects ...connectReply) *scriptedServer {
	s := &scriptedServer{connects: connects, subscribed: make(chan struct{}), done: make(chan struct{})}
	t.Cleanup(func() { close(s.done) })
	return s
}

func (s *scriptedServer) PostAbsolute(url string, content string) (string, error) {
	var reqs []request
	if err := json.Unmarshal([]byte(content), &reqs); err != nil {
		return "", err
	}
	req := reqs[0]

	s.mtx.Lock()
	s.url = url
	s.requests = append(s.requests, req)
	switch req.Channel {
	case "/meta/handshake":
		s.handshakes++
		if s.handshake != nil {
			if refusal := s.handshake(s.handshakes); refusal != "" {
				s.mtx.Unlock()
				return refusal, nil
			}
		}
		reply := fmt.Sprintf(`[{"channel":"/meta/handshake","clientId":"client-%d","successful":true}]`, s.handshakes)
		s.mtx.Unlock()
		return reply, nil
	case "/meta/subscribe":
		subscribe := s.subscribe
		s.mtx.Unlock()
		s.subscribe1.Do(func() { close(s.subscribed) })
		if subscribe != nil {
			return subscribe(req), nil
		}
		return `[{"channel":"/meta/subscribe","successful":true}]`, nil
	case "/meta/connect":
		s.mtx.Unlock()
		select {
		case <-s.subscribed:
		case <-s.done:
		}
		s.mtx.Lock()
		if len(s.connects) == 0 {
			s.mtx.Unlock()
			<-s.done
			return `[{"channel":"/meta/connect","successful":true}]`, nil
		}
		reply := s.connects[0]
		s.connects = s.connects[1:]
		s.mtx.Unlock()
		return reply.body, reply.err
	}
	s.mtx.Unlock()
	return fmt.Sprintf(`[{"channel":%q,"successful":true}]`, req.Channel), nil
}

func (s *scriptedServer) RefreshSession() error {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.refreshes++
	return s.refreshErr
}

func (s *scriptedServer) refreshCount() int {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.refreshes
}

// sent returns the requests received on channel so far.
func (s *scriptedServer) sent(channel string) []request {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	var matching []request
	for _, req := range s.requests {
		if req.Channel == channel {
			matching = append(matching, req)
		}
	}
	return matching
}

func eventually(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func receive(t *testing.T, messages <-chan *Message) *Message {
	t.Helper()
	select {
	case msg := <-messages:
		return msg
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a message")
		return nil
	}
}

func event(channel string, replayId int) string {
	return fmt.Sprintf(`{"channel":%q,"data":{"payload":{"Name__c":"n"},"event":{"replayId":%d}}}`, channel, replayId)
}

func replayIdSent(t *testing.T, req request, channel string) float64 {
	t.Helper()
	ext, ok := req.Extension.(map[string]interface{})
	if !ok {
		t.Fatalf("subscribe ext is %#v, want a replay extension", req.Extension)
	}
	replay, ok := ext["replay"].(map[string]interface{})
	if !ok {
		t.Fatalf("subscribe ext is %#v, want a replay extension", req.Extension)
	}
	return replay[channel].(float64)
}

func TestApiVersionOptionSetsTheEndpoint(t *testing.T) {
	server := newScriptedServer(t)
	client := newClient(server, WithApiVersion("68.0"))
	assert.Equal(t, nil, client.Connect())
	defer client.Close()

	server.mtx.Lock()
	defer server.mtx.Unlock()
	assert.Equal(t, "/cometd/68.0", server.url)
}

func TestDefaultEndpointIsUnchanged(t *testing.T) {
	server := newScriptedServer(t)
	client := newClient(server)
	assert.Equal(t, nil, client.Connect())
	defer client.Close()

	server.mtx.Lock()
	defer server.mtx.Unlock()
	assert.Equal(t, "/cometd/36.0", server.url)
}

func TestSubscribeReplaySendsTheReplayExtension(t *testing.T) {
	server := newScriptedServer(t)
	client := newClient(server)
	defer client.Close()

	assert.Equal(t, nil, client.SubscribeReplay("/event/Order__e", ReplayAllEvents, make(chan *Message, 1)))

	subscribes := server.sent("/meta/subscribe")
	assert.Equal(t, 1, len(subscribes))
	assert.Equal(t, "/event/Order__e", subscribes[0].Subscription)
	assert.Equal(t, float64(-2), replayIdSent(t, subscribes[0], "/event/Order__e"))
}

func TestServerDroppingTheClientCausesANewHandshakeAndResubscribeAfterTheLastEvent(t *testing.T) {
	channel := "/event/Order__e"
	server := newScriptedServer(t,
		connectReply{body: `[` + event(channel, 41) + `,` + event(channel, 42) + `,{"channel":"/meta/connect","successful":true}]`},
		connectReply{body: `[{"channel":"/meta/connect","successful":false,"error":"403::Unknown client","advice":{"reconnect":"handshake"}}]`},
		connectReply{body: `[` + event(channel, 43) + `,{"channel":"/meta/connect","successful":true}]`},
	)
	client := newClient(server)
	defer client.Close()

	messages := make(chan *Message, 10)
	assert.Equal(t, nil, client.SubscribeReplay(channel, ReplayNewEvents, messages))

	for _, want := range []int64{41, 42, 43} {
		got, ok := receive(t, messages).ReplayId()
		assert.Equal(t, true, ok)
		assert.Equal(t, want, got)
	}

	assert.Equal(t, 2, len(server.sent("/meta/handshake")))
	subscribes := server.sent("/meta/subscribe")
	assert.Equal(t, 2, len(subscribes))
	assert.Equal(t, float64(-1), replayIdSent(t, subscribes[0], channel))
	assert.Equal(t, float64(42), replayIdSent(t, subscribes[1], channel))
	assert.Equal(t, "client-2", subscribes[1].ClientId)
}

func TestSubscribeExtResubscribesWithTheSameExtension(t *testing.T) {
	server := newScriptedServer(t,
		connectReply{body: `[{"channel":"/meta/connect","successful":false,"error":"403::Unknown client"}]`},
	)
	client := newClient(server)
	defer client.Close()

	assert.Equal(t, nil, client.SubscribeExt("/systemTopic/Logging", make(chan *Message, 1), map[string]string{"k": "v"}))

	eventually(t, "a second subscribe", func() bool { return len(server.sent("/meta/subscribe")) == 2 })
	second := server.sent("/meta/subscribe")[1]
	assert.Equal(t, map[string]interface{}{"k": "v"}, second.Extension)
}

func TestOneLostConnectIsNotReportedAndTheSubscriptionResumesAfterTheLastEvent(t *testing.T) {
	channel := "/event/Order__e"
	server := newScriptedServer(t,
		connectReply{body: `[` + event(channel, 7) + `,{"channel":"/meta/connect","successful":true}]`},
		connectReply{err: errors.New("unhandled error: 502 html response (228 bytes)")},
		connectReply{body: `[` + event(channel, 8) + `,{"channel":"/meta/connect","successful":true}]`},
	)
	var reported atomic.Int32
	client := newClient(server, WithErrorHandler(func(error) { reported.Add(1) }))
	defer client.Close()

	messages := make(chan *Message, 2)
	assert.Equal(t, nil, client.SubscribeReplay(channel, ReplayNewEvents, messages))

	for _, want := range []int64{7, 8} {
		got, _ := receive(t, messages).ReplayId()
		assert.Equal(t, want, got)
	}
	assert.Equal(t, int32(0), reported.Load())
	// The lost reply may have held events, so the client starts a new
	// session and asks for the events after the last one it received.
	assert.Equal(t, 2, len(server.sent("/meta/handshake")))
	subscribes := server.sent("/meta/subscribe")
	assert.Equal(t, 2, len(subscribes))
	assert.Equal(t, float64(7), replayIdSent(t, subscribes[1], channel))
	assert.Equal(t, "client-2", subscribes[1].ClientId)
	connects := server.sent("/meta/connect")
	assert.Equal(t, "client-2", connects[len(connects)-1].ClientId)
}

func TestRepeatedConnectErrorsAreReportedAndRetried(t *testing.T) {
	channel := "/event/Order__e"
	server := newScriptedServer(t,
		connectReply{err: errors.New("connection reset")},
		connectReply{err: errors.New("connection reset")},
		connectReply{err: errors.New("connection reset")},
		connectReply{body: `[` + event(channel, 7) + `,{"channel":"/meta/connect","successful":true}]`},
	)
	reported := make(chan error, 10)
	client := newClient(server, WithErrorHandler(func(err error) { reported <- err }))
	client.retryDelay = time.Millisecond
	defer client.Close()

	messages := make(chan *Message, 1)
	assert.Equal(t, nil, client.SubscribeReplay(channel, ReplayNewEvents, messages))

	replayId, _ := receive(t, messages).ReplayId()
	assert.Equal(t, int64(7), replayId)
	// The first failure is not reported; the second and third are.
	assert.Equal(t, 2, len(reported))
	assert.Equal(t, "connect failed: connection reset", (<-reported).Error())
}

func TestFailedHandshakeAfterALostConnectIsReportedAndRetriedBeforePollingAgain(t *testing.T) {
	channel := "/event/Order__e"
	server := newScriptedServer(t,
		connectReply{err: errors.New("connection reset")},
		connectReply{body: `[` + event(channel, 7) + `,{"channel":"/meta/connect","successful":true}]`},
	)
	server.handshake = func(attempt int) string {
		if attempt == 2 {
			return `[{"channel":"/meta/handshake","error":"503::Service unavailable","successful":false}]`
		}
		return ""
	}
	reported := make(chan error, 10)
	client := newClient(server, WithErrorHandler(func(err error) { reported <- err }))
	client.retryDelay = time.Millisecond
	defer client.Close()

	messages := make(chan *Message, 1)
	assert.Equal(t, nil, client.SubscribeReplay(channel, ReplayNewEvents, messages))

	replayId, _ := receive(t, messages).ReplayId()
	assert.Equal(t, int64(7), replayId)
	assert.Equal(t, 1, len(reported))
	assert.Equal(t, "handshake failed: 503::Service unavailable", (<-reported).Error())
	assert.Equal(t, 3, len(server.sent("/meta/handshake")))
	// No connect is sent between the failed handshake and the one that
	// succeeds, so the event arrives on the new session.
	connects := server.sent("/meta/connect")
	assert.Equal(t, "client-1", connects[0].ClientId)
	assert.Equal(t, "client-3", connects[1].ClientId)
}

func TestRefusedResubscribeIsReported(t *testing.T) {
	server := newScriptedServer(t,
		connectReply{body: `[{"channel":"/meta/connect","successful":false,"advice":{"reconnect":"handshake"}}]`},
	)
	var subscribes atomic.Int32
	server.subscribe = func(req request) string {
		if subscribes.Add(1) == 1 {
			return `[{"channel":"/meta/subscribe","successful":true}]`
		}
		return `[{"channel":"/meta/subscribe","successful":false,"error":"403::denied"}]`
	}
	reported := make(chan error, 10)
	client := newClient(server, WithErrorHandler(func(err error) { reported <- err }))
	defer client.Close()

	assert.Equal(t, nil, client.Subscribe("/event/Order__e", make(chan *Message, 1)))

	select {
	case err := <-reported:
		assert.Equal(t, "could not subscribe to /event/Order__e again: 403::denied", err.Error())
	case <-time.After(2 * time.Second):
		t.Fatal("the refused subscribe was not reported")
	}
}

func TestSubscribeRefusedByTheServerReturnsTheErrorAndKeepsNoSubscription(t *testing.T) {
	server := newScriptedServer(t)
	server.subscribe = func(req request) string {
		return `[{"channel":"/meta/subscribe","successful":false,"error":"403:denied_by_security_policy:create_denied"}]`
	}
	client := newClient(server)
	defer client.Close()

	err := client.Subscribe("/event/Missing__e", make(chan *Message, 1))
	assert.Equal(t, "403:denied_by_security_policy:create_denied", err.Error())
	assert.Equal(t, 0, len(client.subscribers("/event/Missing__e")))
}

func TestUnsubscribeStopsDelivery(t *testing.T) {
	server := newScriptedServer(t)
	client := newClient(server)
	defer client.Close()

	assert.Equal(t, nil, client.Subscribe("/event/Order__e", make(chan *Message, 1)))
	assert.Equal(t, nil, client.Subscribe("/event/Invoice__e", make(chan *Message, 1)))
	assert.Equal(t, nil, client.Unsubscribe("/event/Order__e"))

	assert.Equal(t, 0, len(client.subscribers("/event/Order__e")))
	assert.Equal(t, 1, len(client.subscribers("/event/Invoice__e")))
	assert.Equal(t, "/event/Order__e", server.sent("/meta/unsubscribe")[0].Subscription)
}

func TestCloseBeforeConnectingDoesNothing(t *testing.T) {
	server := newScriptedServer(t)
	client := newClient(server)
	assert.Equal(t, nil, client.Close())
	assert.Equal(t, 0, len(server.sent("/meta/disconnect")))
}

func TestMessageReplayId(t *testing.T) {
	withId := &Message{Data: json.RawMessage(`{"event":{"replayId":12}}`)}
	replayId, ok := withId.ReplayId()
	assert.Equal(t, true, ok)
	assert.Equal(t, int64(12), replayId)

	for _, data := range []string{``, `{"sobject":{"Id":"07L"}}`, `{"event":{"type":"created"}}`, `not json`} {
		_, ok := (&Message{Data: json.RawMessage(data)}).ReplayId()
		assert.Equal(t, false, ok)
	}
}

// handshakeDenied is Salesforce's reply to a handshake with an expired
// session. Its HTTP status is 200.
const handshakeDenied = `[{"advice":{"reconnect":"none"},"channel":"/meta/handshake","error":"403::Handshake denied","ext":{"payload.format":true,"replay":true,"sfdc":{"failureReason":"401::Authentication invalid"}},"successful":false}]`

func TestHandshakeDeniedForAnInvalidSessionRefreshesTheSessionAndHandshakesAgain(t *testing.T) {
	server := newScriptedServer(t)
	server.handshake = func(attempt int) string {
		if attempt == 1 {
			return handshakeDenied
		}
		return ""
	}
	client := newClient(server)
	defer client.Close()

	err := client.SubscribeReplay("/event/Order__e", ReplayNewEvents, make(chan *Message, 1))

	assert.Equal(t, nil, err)
	assert.Equal(t, 1, server.refreshCount())
	assert.Equal(t, 2, len(server.sent("/meta/handshake")))
	subscribes := server.sent("/meta/subscribe")
	assert.Equal(t, 1, len(subscribes))
	assert.Equal(t, "client-2", subscribes[0].ClientId)
}

func TestHandshakeStillDeniedAfterARefreshReturnsTheErrorWithItsReason(t *testing.T) {
	server := newScriptedServer(t)
	server.handshake = func(int) string { return handshakeDenied }
	client := newClient(server)

	err := client.SubscribeReplay("/event/Order__e", ReplayNewEvents, make(chan *Message, 1))

	assert.NotEqual(t, nil, err)
	assert.Equal(t, "403::Handshake denied (401::Authentication invalid)", err.Error())
	assert.Equal(t, 1, server.refreshCount())
	assert.Equal(t, 2, len(server.sent("/meta/handshake")))
	assert.Equal(t, 0, len(server.sent("/meta/subscribe")))
}

func TestHandshakeDeniedReportsASessionThatCannotBeRefreshed(t *testing.T) {
	server := newScriptedServer(t)
	server.handshake = func(int) string { return handshakeDenied }
	server.refreshErr = errors.New("no refresh token")
	client := newClient(server)

	err := client.SubscribeReplay("/event/Order__e", ReplayNewEvents, make(chan *Message, 1))

	assert.NotEqual(t, nil, err)
	assert.Equal(t, "403::Handshake denied (401::Authentication invalid); could not refresh the session: no refresh token", err.Error())
	assert.Equal(t, true, errors.Is(err, server.refreshErr))
	assert.Equal(t, 1, len(server.sent("/meta/handshake")))
}

func TestHandshakeDeniedForAnotherReasonDoesNotRefreshTheSession(t *testing.T) {
	server := newScriptedServer(t)
	server.handshake = func(int) string {
		return `[{"channel":"/meta/handshake","error":"403::Handshake denied","ext":{"sfdc":{"failureReason":"403::API is not enabled"}},"successful":false}]`
	}
	client := newClient(server)

	err := client.SubscribeReplay("/event/Order__e", ReplayNewEvents, make(chan *Message, 1))

	assert.NotEqual(t, nil, err)
	assert.Equal(t, 0, server.refreshCount())
	assert.Equal(t, 1, len(server.sent("/meta/handshake")))
}

func TestSessionExpiringWhileConnectedIsRefreshedAndTheSubscriptionResumes(t *testing.T) {
	server := newScriptedServer(t,
		connectReply{body: `[` + event("/event/Order__e", 7) + `,{"channel":"/meta/connect","successful":true}]`},
		connectReply{body: `[{"channel":"/meta/connect","error":"401::Authentication invalid","advice":{"reconnect":"none"},"successful":false}]`},
		connectReply{body: `[{"channel":"/meta/connect","error":"403::Unknown client","advice":{"reconnect":"handshake"},"successful":false}]`},
		connectReply{body: `[` + event("/event/Order__e", 8) + `,{"channel":"/meta/connect","successful":true}]`},
	)
	var reported atomic.Int32
	client := newClient(server, WithErrorHandler(func(error) { reported.Add(1) }))
	defer client.Close()
	messages := make(chan *Message, 2)

	assert.Equal(t, nil, client.SubscribeReplay("/event/Order__e", ReplayNewEvents, messages))
	receive(t, messages)
	second := receive(t, messages)

	replayId, _ := second.ReplayId()
	assert.Equal(t, int64(8), replayId)
	assert.Equal(t, 1, server.refreshCount())
	subscribes := server.sent("/meta/subscribe")
	assert.Equal(t, 2, len(subscribes))
	assert.Equal(t, float64(7), replayIdSent(t, subscribes[1], "/event/Order__e"))
	assert.Equal(t, int32(0), reported.Load())
}
