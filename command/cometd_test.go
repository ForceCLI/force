package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ForceCLI/force/lib"
	"github.com/ForceCLI/force/lib/bayeux"
)

// fakeCometdSubscriber delivers its messages to the subscriber and then
// closes the channel, which ends subscribeCometd.
type fakeCometdSubscriber struct {
	messages []*bayeux.Message
	err      error

	channel  string
	replayId int64
}

func (f *fakeCometdSubscriber) SubscribeReplay(channel string, replayId int64, out chan<- *bayeux.Message) error {
	f.channel = channel
	f.replayId = replayId
	if f.err != nil {
		return f.err
	}
	go func() {
		for _, msg := range f.messages {
			out <- msg
		}
		close(out)
	}()
	return nil
}

// recordingLogger collects the status messages a command writes to stderr.
type recordingLogger struct {
	lines []string
}

func (l *recordingLogger) Info(args ...interface{}) {
	parts := make([]string, 0, len(args))
	for _, arg := range args {
		if s, ok := arg.(string); ok {
			parts = append(parts, s)
		}
	}
	l.lines = append(l.lines, strings.Join(parts, " "))
}

func recordLog(t *testing.T) *recordingLogger {
	t.Helper()
	original := lib.Log
	logger := &recordingLogger{}
	lib.Log = logger
	t.Cleanup(func() { lib.Log = original })
	return logger
}

func cometdMessage(channel, data string) *bayeux.Message {
	return &bayeux.Message{Channel: channel, Data: json.RawMessage(data)}
}

const platformEventData = `{
	"schema": "dffQ2QLzDNHqwB8_sHMxdA",
	"payload": {"CreatedById": "005xx0000012345AAA", "CreatedDate": "2026-12-15T18:00:00Z", "Message__c": "hello"},
	"event": {"EventUuid": "232fd30e-0a31-4c50-8b85-0b7c8d2f1d11", "replayId": 42}
}`

func TestCometdReplayStart_defaults_to_new_events(t *testing.T) {
	if got := cometdReplayStart(0, false, false); got != bayeux.ReplayNewEvents {
		t.Errorf("replay id = %d, want %d", got, bayeux.ReplayNewEvents)
	}
}

func TestCometdReplayStart_uses_all_retained_events_for_earliest(t *testing.T) {
	if got := cometdReplayStart(0, false, true); got != bayeux.ReplayAllEvents {
		t.Errorf("replay id = %d, want %d", got, bayeux.ReplayAllEvents)
	}
}

func TestCometdReplayStart_uses_the_replay_id_given_even_when_it_is_zero(t *testing.T) {
	if got := cometdReplayStart(1234, true, false); got != 1234 {
		t.Errorf("replay id = %d, want 1234", got)
	}
	if got := cometdReplayStart(0, true, false); got != 0 {
		t.Errorf("replay id = %d, want 0", got)
	}
}

func TestSubscribeCometd_prints_the_payload_of_each_platform_event_on_one_line(t *testing.T) {
	logger := recordLog(t)
	client := &fakeCometdSubscriber{messages: []*bayeux.Message{
		cometdMessage("/event/My_Event__e", platformEventData),
		cometdMessage("/event/My_Event__e", `{"payload":{"Message__c":"again"},"event":{"replayId":43}}`),
	}}
	var out bytes.Buffer

	if err := subscribeCometd(client, "/event/My_Event__e", bayeux.ReplayNewEvents, false, &out); err != nil {
		t.Fatal(err)
	}

	want := `{"CreatedById":"005xx0000012345AAA","CreatedDate":"2026-12-15T18:00:00Z","Message__c":"hello"}` + "\n" +
		`{"Message__c":"again"}` + "\n"
	if out.String() != want {
		t.Errorf("output =\n%s\nwant\n%s", out.String(), want)
	}
	if client.channel != "/event/My_Event__e" || client.replayId != bayeux.ReplayNewEvents {
		t.Errorf("subscribed to %s from %d", client.channel, client.replayId)
	}
	log := strings.Join(logger.lines, "\n")
	for _, wantLine := range []string{"ReplayId (/event/My_Event__e): 42", "ReplayId (/event/My_Event__e): 43"} {
		if !strings.Contains(log, wantLine) {
			t.Errorf("status messages lack %q:\n%s", wantLine, log)
		}
	}
}

func TestSubscribeCometd_prints_the_whole_data_when_asked(t *testing.T) {
	recordLog(t)
	client := &fakeCometdSubscriber{messages: []*bayeux.Message{cometdMessage("/event/My_Event__e", platformEventData)}}
	var out bytes.Buffer

	if err := subscribeCometd(client, "/event/My_Event__e", 41, true, &out); err != nil {
		t.Fatal(err)
	}

	if strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("the event should be printed on one line:\n%s", out.String())
	}
	var data map[string]any
	if err := json.Unmarshal(out.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if data["schema"] != "dffQ2QLzDNHqwB8_sHMxdA" {
		t.Errorf("schema = %v", data["schema"])
	}
	if event, _ := data["event"].(map[string]any); event["EventUuid"] != "232fd30e-0a31-4c50-8b85-0b7c8d2f1d11" {
		t.Errorf("event = %v", data["event"])
	}
	if client.replayId != 41 {
		t.Errorf("subscribed from %d, want 41", client.replayId)
	}
}

func TestSubscribeCometd_prints_the_whole_data_of_a_push_topic_event(t *testing.T) {
	recordLog(t)
	client := &fakeCometdSubscriber{messages: []*bayeux.Message{
		cometdMessage("/topic/Accounts", `{"event":{"createdDate":"2026-12-15T18:00:00.000Z","replayId":7,"type":"created"},"sobject":{"Id":"001xx000003DGb2AAG","Name":"Acme"}}`),
	}}
	var out bytes.Buffer

	if err := subscribeCometd(client, "/topic/Accounts", bayeux.ReplayNewEvents, false, &out); err != nil {
		t.Fatal(err)
	}

	want := `{"event":{"createdDate":"2026-12-15T18:00:00.000Z","replayId":7,"type":"created"},"sobject":{"Id":"001xx000003DGb2AAG","Name":"Acme"}}` + "\n"
	if out.String() != want {
		t.Errorf("output =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestSubscribeCometd_prints_the_whole_data_of_a_generic_event_whose_payload_is_a_string(t *testing.T) {
	recordLog(t)
	client := &fakeCometdSubscriber{messages: []*bayeux.Message{
		cometdMessage("/u/Notifications", `{"event":{"createdDate":"2026-12-15T18:00:00.000Z","replayId":3},"payload":"low ink"}`),
	}}
	var out bytes.Buffer

	if err := subscribeCometd(client, "/u/Notifications", bayeux.ReplayNewEvents, false, &out); err != nil {
		t.Fatal(err)
	}

	want := `{"event":{"createdDate":"2026-12-15T18:00:00.000Z","replayId":3},"payload":"low ink"}` + "\n"
	if out.String() != want {
		t.Errorf("output =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestSubscribeCometd_returns_the_reason_a_subscription_is_refused(t *testing.T) {
	recordLog(t)
	client := &fakeCometdSubscriber{err: errors.New("403:denied_by_security_policy:create_denied")}
	var out bytes.Buffer

	err := subscribeCometd(client, "/event/Missing__e", bayeux.ReplayNewEvents, false, &out)

	if err == nil {
		t.Fatal("a refused subscription should be an error")
	}
	for _, want := range []string{"/event/Missing__e", "403:denied_by_security_policy:create_denied"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
	if out.Len() != 0 {
		t.Errorf("nothing should be printed: %s", out.String())
	}
}

func TestSubscribeCometd_fails_on_data_that_is_not_json(t *testing.T) {
	recordLog(t)
	client := &fakeCometdSubscriber{messages: []*bayeux.Message{cometdMessage("/event/My_Event__e", `{"payload":`)}}
	var out bytes.Buffer

	if err := subscribeCometd(client, "/event/My_Event__e", bayeux.ReplayNewEvents, false, &out); err == nil {
		t.Error("malformed data should be an error")
	}
}

func TestCometdSubscribeCommand_requires_exactly_one_channel(t *testing.T) {
	if err := cometdSubscribeCmd.Args(cometdSubscribeCmd, nil); err == nil {
		t.Error("a channel is required")
	}
	if err := cometdSubscribeCmd.Args(cometdSubscribeCmd, []string{"/event/My_Event__e"}); err != nil {
		t.Errorf("one channel should be accepted: %v", err)
	}
	if err := cometdSubscribeCmd.Args(cometdSubscribeCmd, []string{"/event/A__e", "/event/B__e"}); err == nil {
		t.Error("two channels should be refused")
	}
}

func TestCometdSubscribeCommand_refuses_replayid_with_earliest(t *testing.T) {
	flags := cometdSubscribeCmd.Flags()
	t.Cleanup(func() {
		for name, value := range map[string]string{"replayid": "0", "earliest": "false"} {
			flags.Set(name, value)
			flags.Lookup(name).Changed = false
		}
	})

	if err := flags.Set("replayid", "5"); err != nil {
		t.Fatal(err)
	}
	if err := cometdSubscribeCmd.ValidateFlagGroups(); err != nil {
		t.Errorf("--replayid alone should be accepted: %v", err)
	}
	if err := flags.Set("earliest", "true"); err != nil {
		t.Fatal(err)
	}
	if err := cometdSubscribeCmd.ValidateFlagGroups(); err == nil {
		t.Error("--replayid with --earliest should be refused")
	}
}
