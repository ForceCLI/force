// Adapted from https://github.com/andreas/go-bayeux-client
package bayeux

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	. "github.com/ForceCLI/force/lib"
	"github.com/obeattie/ohmyglob"
	"gopkg.in/tomb.v2"
)

const (
	VERSION         = "1.0"
	MINIMUM_VERSION = "1.0"

	// DefaultApiVersion is the Streaming API version used unless
	// WithApiVersion is given.
	DefaultApiVersion = "36.0"

	// ReplayNewEvents subscribes to events published after the subscription
	// starts.
	ReplayNewEvents int64 = -1
	// ReplayAllEvents subscribes to every event Salesforce still retains, then
	// to new events.
	ReplayAllEvents int64 = -2

	defaultRetryDelay = 5 * time.Second
)

// poster is the part of *Force the client uses.
type poster interface {
	PostAbsolute(url string, content string) (string, error)
	RefreshSession() error
}

// Client allows connecting to a Bayeux server and subscribing to channels.
type Client struct {
	force poster
	url   string

	// mtx guards connected and tomb.
	mtx       sync.RWMutex
	tomb      *tomb.Tomb
	connected bool

	// stateMtx guards clientId, interval and dying, which the caller's
	// goroutine and the polling goroutine both use.
	stateMtx sync.Mutex
	clientId string
	interval time.Duration
	// dying is closed when the client is closed. It is nil until the first
	// handshake succeeds.
	dying <-chan struct{}

	// subMtx guards subscriptions and the replay IDs in them.
	subMtx        sync.RWMutex
	subscriptions []*subscription

	messages   chan *Message
	retryDelay time.Duration
	onError    func(error)

	// refreshMtx keeps the caller's goroutine and the polling goroutine from
	// refreshing the session at the same time.
	refreshMtx sync.Mutex
}

// Option configures a Client.
type Option func(*Client)

// WithApiVersion sets the Streaming API version, such as "68.0". The version
// decides the fields Salesforce puts in event messages.
func WithApiVersion(version string) Option {
	return func(c *Client) {
		c.url = "/cometd/" + version
	}
}

// WithErrorHandler sets the function called when the polling connection
// fails twice or more in a row, a handshake fails, or the server refuses to
// restore a subscription. The client keeps retrying after each error. A
// single failed poll is not reported: the client starts a new session and
// subscribes again. Without a handler, errors are logged.
func WithErrorHandler(handler func(error)) Option {
	return func(c *Client) {
		c.onError = handler
	}
}

// Message is the type delivered to subscribers.
type Message struct {
	Channel   string          `json:"channel"`
	Data      json.RawMessage `json:"data,omitempty"`
	Id        string          `json:"id,omitempty"`
	ClientId  string          `json:"clientId,omitempty"`
	Extension interface{}     `json:"ext,omitempty"`
}

// ReplayId returns the replay ID Salesforce assigned to the event in the
// message, and false if the message has none.
func (m *Message) ReplayId() (int64, bool) {
	var data struct {
		Event struct {
			ReplayId *int64 `json:"replayId"`
		} `json:"event"`
	}
	if len(m.Data) == 0 || json.Unmarshal(m.Data, &data) != nil || data.Event.ReplayId == nil {
		return 0, false
	}
	return *data.Event.ReplayId, true
}

type subscription struct {
	pattern string
	glob    ohmyglob.Glob
	out     chan<- *Message
	ext     interface{}
	// replay is set for subscriptions made with SubscribeReplay. replayId is
	// then the ID to resume after: the one requested, or the ID of the last
	// event received.
	replay   bool
	replayId int64
}

func (s *subscription) extension() interface{} {
	if s.replay {
		return map[string]interface{}{
			"replay": map[string]int64{s.pattern: s.replayId},
		}
	}
	return s.ext
}

type request struct {
	Channel                  string          `json:"channel"`
	Data                     json.RawMessage `json:"data,omitempty"`
	Id                       string          `json:"id,omitempty"`
	ClientId                 string          `json:"clientId,omitempty"`
	Extension                interface{}     `json:"ext,omitempty"`
	Version                  string          `json:"version,omitempty"`
	MinimumVersion           string          `json:"minimumVersion,omitempty"`
	SupportedConnectionTypes []string        `json:"supportedConnectionTypes,omitempty"`
	ConnectionType           string          `json:"connectionType,omitempty"`
	Subscription             string          `json:"subscription,omitempty"`
}

type advice struct {
	Reconnect string `json:"reconnect,omitempty"`
	Timeout   int64  `json:"timeout,omitempty"`
	Interval  int    `json:"interval,omitempty"`
}

type metaMessage struct {
	Message
	Version                  string   `json:"version,omitempty"`
	MinimumVersion           string   `json:"minimumVersion,omitempty"`
	SupportedConnectionTypes []string `json:"supportedConnectionTypes,omitempty"`
	ConnectionType           string   `json:"connectionType,omitempty"`
	Timestamp                string   `json:"timestamp,omitempty"`
	Successful               bool     `json:"successful"`
	Subscription             string   `json:"subscription,omitempty"`
	Error                    string   `json:"error,omitempty"`
	Advice                   *advice  `json:"advice,omitempty"`
}

// failureReason returns ext.sfdc.failureReason, where Salesforce gives the
// cause of a refused request, such as "401::Authentication invalid" on a
// handshake whose error is "403::Handshake denied".
func (m *metaMessage) failureReason() string {
	ext, _ := m.Extension.(map[string]interface{})
	sfdc, _ := ext["sfdc"].(map[string]interface{})
	reason, _ := sfdc["failureReason"].(string)
	return reason
}

// authenticationFailed reports whether the server refused the request because
// the session is expired or invalid. Salesforce answers such a request with
// HTTP status 200, so Force does not refresh the session on its own.
func (m *metaMessage) authenticationFailed() bool {
	return !m.Successful &&
		(strings.HasPrefix(m.Error, "401:") || strings.HasPrefix(m.failureReason(), "401:"))
}

// refusal returns the server's error for a refused request, with the failure
// reason when Salesforce gave one.
func (m *metaMessage) refusal() error {
	if reason := m.failureReason(); reason != "" && reason != m.Error {
		return fmt.Errorf("%s (%s)", m.Error, reason)
	}
	return errors.New(m.Error)
}

// NewClient initialises a new Bayeux client that sends its requests through
// force.
func NewClient(force *Force, options ...Option) *Client {
	return newClient(force, options...)
}

func newClient(force poster, options ...Option) *Client {
	c := &Client{
		force:      force,
		url:        "/cometd/" + DefaultApiVersion,
		messages:   make(chan *Message, 100),
		retryDelay: defaultRetryDelay,
	}
	for _, option := range options {
		option(c)
	}
	return c
}

// Connect performs a handshake with the server and will repeatedly initiate a
// long-polling connection until `Close` is called on the client.
func (c *Client) Connect() error {
	return c.ensureConnected()
}

// Close notifies the Bayeux server of the intent to disconnect and terminates
// the background polling loop.
func (c *Client) Close() error {
	c.mtx.Lock()
	if c.tomb == nil {
		c.mtx.Unlock()
		return nil
	}
	c.tomb.Killf("Close")
	c.connected = false
	c.mtx.Unlock()
	return c.disconnect()
}

// Unsubscribe ends the subscriptions made with pattern. Their channels
// receive no more messages.
func (c *Client) Unsubscribe(pattern string) error {
	rsp, err := c.send(&request{
		Channel:      "/meta/unsubscribe",
		ClientId:     c.currentClientId(),
		Subscription: pattern,
	})
	if err != nil {
		return err
	}
	if rsp == nil {
		return errors.New("no reply to unsubscribe")
	}
	if !rsp.Successful {
		return rsp.refusal()
	}
	c.subMtx.Lock()
	defer c.subMtx.Unlock()
	var kept []*subscription
	for _, s := range c.subscriptions {
		if s.pattern != pattern {
			kept = append(kept, s)
		}
	}
	c.subscriptions = kept
	return nil
}

// Subscribe is like `SubscribeExt` with a blank `ext` part.
func (c *Client) Subscribe(pattern string, out chan<- *Message) error {
	return c.SubscribeExt(pattern, out, nil)
}

// SubscribeExt creates a new subscription on the Bayeux server. Messages for
// the subscription will be delivered on the given channel `out`. If the client
// has not performed a handshake already, it will do so first.
//
// If the server drops the client, the client subscribes again with the same
// `ext`. Use SubscribeReplay to resume after the last event received instead.
func (c *Client) SubscribeExt(pattern string, out chan<- *Message, ext interface{}) error {
	if err := c.ensureConnected(); err != nil {
		return err
	}
	return c.subscribe(&subscription{pattern: pattern, out: out, ext: ext})
}

// SubscribeReplay subscribes to channel starting after the event with
// replayId, or from ReplayNewEvents or ReplayAllEvents. If the server drops
// the client, the client subscribes again starting after the last event it
// received, so events Salesforce still retains are neither missed nor
// delivered twice.
func (c *Client) SubscribeReplay(channel string, replayId int64, out chan<- *Message) error {
	if err := c.ensureConnected(); err != nil {
		return err
	}
	return c.subscribe(&subscription{pattern: channel, out: out, replay: true, replayId: replayId})
}

func (c *Client) ensureConnected() error {
	c.mtx.RLock()
	connected := c.connected
	c.mtx.RUnlock()

	if connected {
		return nil
	}

	c.mtx.Lock()
	defer c.mtx.Unlock()
	if c.connected {
		return nil
	}
	err := c.handshake()
	if err == nil {
		c.connected = true
		c.tomb = &tomb.Tomb{}
		c.stateMtx.Lock()
		c.dying = c.tomb.Dying()
		c.stateMtx.Unlock()
		c.tomb.Go(c.worker)
	}
	return err
}

func (c *Client) worker() error {
	// Start the long-polling loop in a separate goroutine
	go c.longPollLoop()

	for {
		select {
		case msg := <-c.messages:
			for _, out := range c.subscribers(msg.Channel) {
				select {
				case out <- msg:
				case <-c.tomb.Dying():
					return nil
				}
			}
		case <-c.tomb.Dying():
			return nil
		}
	}
}

// subscribers returns the output channels of the subscriptions that match
// channel.
func (c *Client) subscribers(channel string) []chan<- *Message {
	c.subMtx.RLock()
	defer c.subMtx.RUnlock()
	var outs []chan<- *Message
	for _, s := range c.subscriptions {
		if s.glob.MatchString(channel) {
			outs = append(outs, s.out)
		}
	}
	return outs
}

func (c *Client) longPollLoop() {
	// restore is set when the server no longer has this client's session, or
	// may have sent events in a reply that never arrived.
	restore := false
	connectFailures := 0
	for {
		if restore {
			restored := c.restoreSession()
			select {
			case <-c.tomb.Dying():
				return
			default:
			}
			if !restored {
				continue
			}
			restore = false
		}

		rsp, err := c.connect()
		select {
		case <-c.tomb.Dying():
			return
		default:
		}

		if err != nil {
			// The request or its reply was lost. A server or a proxy that
			// closes the connection holding the long poll causes this, so
			// one failure is expected and is not reported. The server may
			// have put events in the lost reply, and it does not send them
			// again to the same session, so start a new session and
			// subscribe again after the last event received.
			connectFailures++
			restore = true
			if connectFailures > 1 {
				c.report(fmt.Errorf("connect failed: %w", err))
				if !c.wait(c.retryDelay) {
					return
				}
			}
			continue
		}
		connectFailures = 0

		switch {
		case rsp == nil:
			// The reply held only events.
		case rsp.Advice != nil && rsp.Advice.Reconnect == "none":
			c.report(fmt.Errorf("server refused the connection: %w", rsp.refusal()))
			if !c.wait(c.retryDelay) {
				return
			}
			restore = true
		case !rsp.Successful || (rsp.Advice != nil && rsp.Advice.Reconnect == "handshake"):
			// The server no longer knows this client, for example
			// "403::Unknown client" after a network interruption longer than
			// the server's timeout.
			restore = true
		}

		if interval := c.currentInterval(); interval > 0 {
			if !c.wait(interval) {
				return
			}
		}
	}
}

// restoreSession starts a new session with the server and subscribes again to
// every channel, and reports whether the handshake succeeded. It reports a
// failed handshake and waits before returning, so the polling loop does not
// retry immediately.
func (c *Client) restoreSession() bool {
	if err := c.handshake(); err != nil {
		c.report(fmt.Errorf("handshake failed: %w", err))
		c.wait(c.retryDelay)
		return false
	}
	c.subMtx.RLock()
	subscriptions := append([]*subscription(nil), c.subscriptions...)
	c.subMtx.RUnlock()
	for _, s := range subscriptions {
		c.subMtx.RLock()
		ext := s.extension()
		c.subMtx.RUnlock()
		if err := c.sendSubscribe(s.pattern, ext); err != nil {
			c.report(fmt.Errorf("could not subscribe to %s again: %w", s.pattern, err))
		}
	}
	return true
}

// wait sleeps for d and reports whether the client is still open.
func (c *Client) wait(d time.Duration) bool {
	select {
	case <-c.tomb.Dying():
		return false
	case <-time.After(d):
		return true
	}
}

func (c *Client) report(err error) {
	if c.onError != nil {
		c.onError(err)
		return
	}
	log.Printf("[WRN] Bayeux %s", err)
}

func (c *Client) currentClientId() string {
	c.stateMtx.Lock()
	defer c.stateMtx.Unlock()
	return c.clientId
}

func (c *Client) currentInterval() time.Duration {
	c.stateMtx.Lock()
	defer c.stateMtx.Unlock()
	return c.interval
}

func (c *Client) handshake() error {
	rsp, err := c.send(&request{
		Channel:                  "/meta/handshake",
		Version:                  VERSION,
		MinimumVersion:           MINIMUM_VERSION,
		SupportedConnectionTypes: []string{"long-polling"},
		Extension:                map[string]bool{"replay": true},
	})
	if err != nil {
		return err
	}
	if rsp == nil {
		return errors.New("no reply to handshake")
	}
	if !rsp.Successful {
		return rsp.refusal()
	}
	c.stateMtx.Lock()
	defer c.stateMtx.Unlock()
	c.clientId = rsp.ClientId
	// Set default interval if advice is provided
	if rsp.Advice != nil && rsp.Advice.Interval > 0 {
		c.interval = time.Duration(rsp.Advice.Interval) * time.Millisecond
	} else {
		c.interval = 0 // Default to no delay between polls
	}
	return nil
}

func (c *Client) connect() (*metaMessage, error) {
	rsp, err := c.send(&request{
		Channel:        "/meta/connect",
		ClientId:       c.currentClientId(),
		ConnectionType: "long-polling",
	})
	return rsp, err
}

func (c *Client) disconnect() error {
	rsp, err := c.send(&request{
		Channel:  "/meta/disconnect",
		ClientId: c.currentClientId(),
	})
	if err != nil {
		return err
	}
	if rsp == nil {
		return errors.New("no reply to disconnect")
	}
	if !rsp.Successful {
		return rsp.refusal()
	}
	return nil
}

func (c *Client) subscribe(s *subscription) error {
	glob, err := ohmyglob.Compile(s.pattern, nil)
	if err != nil {
		return fmt.Errorf("Invalid pattern: %s", err)
	}
	s.glob = glob
	// Register the subscription before asking the server for it, so events
	// that arrive with the reply are delivered.
	c.subMtx.Lock()
	c.subscriptions = append(c.subscriptions, s)
	ext := s.extension()
	c.subMtx.Unlock()

	if err := c.sendSubscribe(s.pattern, ext); err != nil {
		c.subMtx.Lock()
		var kept []*subscription
		for _, existing := range c.subscriptions {
			if existing != s {
				kept = append(kept, existing)
			}
		}
		c.subscriptions = kept
		c.subMtx.Unlock()
		return err
	}
	return nil
}

func (c *Client) sendSubscribe(pattern string, ext interface{}) error {
	rsp, err := c.send(&request{
		Channel:      "/meta/subscribe",
		ClientId:     c.currentClientId(),
		Subscription: pattern,
		Extension:    ext,
	})
	if err != nil {
		return err
	}
	if rsp == nil {
		return errors.New("no reply to subscribe")
	}
	if !rsp.Successful {
		return rsp.refusal()
	}
	return nil
}

// noteReplayId records the replay ID of an event on the replay subscriptions
// that receive it, so a later subscribe resumes after it.
func (c *Client) noteReplayId(msg *Message) {
	replayId, ok := msg.ReplayId()
	if !ok {
		return
	}
	c.subMtx.Lock()
	defer c.subMtx.Unlock()
	for _, s := range c.subscriptions {
		if s.replay && s.glob.MatchString(msg.Channel) {
			s.replayId = replayId
		}
	}
}

// send posts req and returns the server's reply to it. When the server
// refuses the request because the session is expired or invalid, send
// refreshes the session and posts the request once more.
func (c *Client) send(req *request) (*metaMessage, error) {
	rsp, err := c.sendOnce(req)
	if err != nil || rsp == nil || !rsp.authenticationFailed() || req.Channel == "/meta/disconnect" {
		return rsp, err
	}
	c.refreshMtx.Lock()
	err = c.force.RefreshSession()
	c.refreshMtx.Unlock()
	if err != nil {
		return rsp, fmt.Errorf("%w; could not refresh the session: %w", rsp.refusal(), err)
	}
	return c.sendOnce(req)
}

func (c *Client) sendOnce(req *request) (*metaMessage, error) {
	data, err := json.Marshal([]*request{req})
	if err != nil {
		return nil, err
	}
	result, err := c.force.PostAbsolute(c.url, string(data))
	if err != nil {
		return nil, err
	}

	var messages []metaMessage
	var reply *metaMessage
	if err = json.Unmarshal([]byte(result), &messages); err != nil {
		return nil, err
	}

	for _, msg := range messages {
		msg := msg
		if req.Channel == msg.Channel {
			reply = &msg
			// Handle advice for interval updates
			if msg.Advice != nil && msg.Advice.Interval > 0 {
				c.stateMtx.Lock()
				c.interval = time.Duration(msg.Advice.Interval) * time.Millisecond
				c.stateMtx.Unlock()
			}
		} else if msg.Channel != "" && msg.Data != nil {
			// Only queue messages with actual data
			c.noteReplayId(&msg.Message)
			c.enqueue(&msg.Message)
		}
	}

	return reply, err
}

// enqueue hands msg to the worker. It gives up when the client is closed, so
// a full queue does not block the polling goroutine forever.
func (c *Client) enqueue(msg *Message) {
	c.stateMtx.Lock()
	dying := c.dying
	c.stateMtx.Unlock()
	select {
	case c.messages <- msg:
	case <-dying:
	}
}
