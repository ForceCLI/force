package command

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"

	. "github.com/ForceCLI/force/error"
	"github.com/ForceCLI/force/lib"
	"github.com/ForceCLI/force/lib/bayeux"

	"github.com/spf13/cobra"
)

func init() {
	cometdSubscribeCmd.Flags().Int64P("replayid", "r", 0, "replay id to start after")
	cometdSubscribeCmd.Flags().BoolP("earliest", "e", false, "start at earliest events (default is latest)")
	cometdSubscribeCmd.Flags().BoolP("data", "d", false, "print the whole data of each message, including the schema id and event metadata")
	cometdSubscribeCmd.Flags().BoolP("quiet", "q", false, "disable status messages to stderr")
	cometdSubscribeCmd.MarkFlagsMutuallyExclusive("replayid", "earliest")

	cometdCmd.AddCommand(cometdSubscribeCmd)
	RootCmd.AddCommand(cometdCmd)
}

var cometdCmd = &cobra.Command{
	Use:                   "cometd subscribe [channel]",
	Short:                 "Subscribe to a streaming channel using CometD",
	Long:                  "Subscribe to a Streaming API channel using CometD to stream Platform Events, Change Data Capture events, PushTopic events, or generic events",
	DisableFlagsInUseLine: true,
}

var cometdSubscribeCmd = &cobra.Command{
	Use:   "subscribe [channel]",
	Short: "Subscribe to a streaming channel using CometD",
	Long: `Subscribe to a Streaming API channel using CometD (the Bayeux protocol over
long polling) to stream Platform Events, Change Data Capture events, PushTopic
events, or generic events.

Each event is printed to stdout as one line of JSON. For a Platform Event or a
Change Data Capture event that is the event's payload, as force pubsub subscribe
prints it. For other channels, and with --data, it is the whole data of the
message, which holds the replay id and other event metadata.

The replay id of each event is written to stderr. If the server drops the
connection, the subscription resumes after the last event received.

The CometD endpoint of the API version in use is called; choose another with
--apiversion. Salesforce does not accept published events over CometD; use
force pubsub publish or the REST API to publish.`,
	Example: `
	force cometd subscribe /event/My_Event__e | jq .
	force cometd subscribe /event/My_Event__e --earliest
	force cometd subscribe /event/My_Event__e --replayid 1234
	force cometd subscribe /event/My_Event__e --data

	force cometd subscribe /data/ChangeEvents
	force cometd subscribe /data/AccountChangeEvent
	force cometd subscribe /topic/My_Push_Topic
	force cometd subscribe /u/My_Generic_Channel
	`,
	Run: func(cmd *cobra.Command, args []string) {
		quiet, _ := cmd.Flags().GetBool("quiet")
		if quiet {
			var l quietLogger
			lib.Log = l
		}
		replayId, _ := cmd.Flags().GetInt64("replayid")
		earliest, _ := cmd.Flags().GetBool("earliest")
		wholeData, _ := cmd.Flags().GetBool("data")

		client := bayeux.NewClient(force,
			bayeux.WithApiVersion(lib.ApiVersionNumber()),
			bayeux.WithErrorHandler(func(err error) {
				fmt.Fprintln(os.Stderr, "ERROR:", err)
			}))
		defer client.Close()

		start := cometdReplayStart(replayId, cmd.Flags().Changed("replayid"), earliest)
		if err := subscribeCometd(client, args[0], start, wholeData, os.Stdout); err != nil {
			ErrorAndExit(err.Error())
		}
	},
	Args: cobra.ExactArgs(1),
}

// cometdSubscriber is the part of bayeux.Client the subscribe command uses.
type cometdSubscriber interface {
	SubscribeReplay(channel string, replayId int64, out chan<- *bayeux.Message) error
}

// cometdReplayStart picks the replay id to subscribe with: the one given, the
// earliest retained event, or only events published from now on.
func cometdReplayStart(replayId int64, replayIdGiven bool, earliest bool) int64 {
	switch {
	case replayIdGiven:
		return replayId
	case earliest:
		return bayeux.ReplayAllEvents
	}
	return bayeux.ReplayNewEvents
}

// subscribeCometd subscribes to channel and writes each event to out as one
// line of JSON until the client stops delivering messages.
func subscribeCometd(client cometdSubscriber, channel string, replayId int64, wholeData bool, out io.Writer) error {
	lib.Log.Info("Subscribing to channel...")
	msgs := make(chan *bayeux.Message)
	if err := client.SubscribeReplay(channel, replayId, msgs); err != nil {
		return fmt.Errorf("could not subscribe to %s: %w", channel, err)
	}
	lib.Log.Info("Waiting for events...")
	for msg := range msgs {
		line, err := formatCometdEvent(msg, wholeData)
		if err != nil {
			return fmt.Errorf("could not read event on %s: %w", msg.Channel, err)
		}
		if _, err := fmt.Fprintln(out, string(line)); err != nil {
			return err
		}
		if id, ok := msg.ReplayId(); ok {
			lib.Log.Info(fmt.Sprintf("ReplayId (%s): %d", msg.Channel, id))
		}
	}
	return nil
}

// formatCometdEvent returns the JSON printed for a message, on one line. A
// Platform Event or Change Data Capture message holds the event's fields in
// data.payload. A PushTopic message has no payload, and a generic event's
// payload is a string, so their whole data is returned.
func formatCometdEvent(msg *bayeux.Message, wholeData bool) ([]byte, error) {
	event := msg.Data
	if !wholeData {
		var data struct {
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(msg.Data, &data); err == nil {
			if payload := bytes.TrimSpace(data.Payload); len(payload) > 0 && payload[0] == '{' {
				event = payload
			}
		}
	}
	var line bytes.Buffer
	if err := json.Compact(&line, event); err != nil {
		return nil, err
	}
	return line.Bytes(), nil
}
