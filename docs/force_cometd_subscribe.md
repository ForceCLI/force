## force cometd subscribe

Subscribe to a streaming channel using CometD

### Synopsis

Subscribe to a Streaming API channel using CometD (the Bayeux protocol over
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
force pubsub publish or the REST API to publish.

```
force cometd subscribe [channel] [flags]
```

### Examples

```

	force cometd subscribe /event/My_Event__e | jq .
	force cometd subscribe /event/My_Event__e --earliest
	force cometd subscribe /event/My_Event__e --replayid 1234
	force cometd subscribe /event/My_Event__e --data

	force cometd subscribe /data/ChangeEvents
	force cometd subscribe /data/AccountChangeEvent
	force cometd subscribe /topic/My_Push_Topic
	force cometd subscribe /u/My_Generic_Channel
	
```

### Options

```
  -d, --data           print the whole data of each message, including the schema id and event metadata
  -e, --earliest       start at earliest events (default is latest)
  -h, --help           help for subscribe
  -q, --quiet          disable status messages to stderr
  -r, --replayid int   replay id to start after
```

### Options inherited from parent commands

```
  -a, --account username    account username to use
  -V, --apiversion string   API version to use
      --config string       config directory to use (default: .force)
```

### SEE ALSO

* [force cometd](force_cometd.md)	 - Subscribe to a streaming channel using CometD

