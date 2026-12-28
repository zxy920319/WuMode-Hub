# Activity v1

Hub authenticates the device, project, provider and collaboration session.
Clients send one observation at a time. Never include conversation text,
paths, tool arguments, native identifiers or credentials.

```json
{"version":1,"event_id":"0d73e9c9-e66a-4a14-9de7-e74f1b1abb15","generation":2,"sequence":5,"observed_at":"2026-12-25T10:00:00Z","ttl_seconds":60,"kind":"wait_approval"}
```

The sender persists each UUID and positive sequence before delivery. Replay
the same event on an uncertain receipt. Deduplicate within the authenticated
scope. A restart of the observed session uses a higher positive generation.
Reconnecting the transport alone does not start a generation. Order by
generation then sequence, never by arrival. Store receive time separately.
Optional turn, child and call fields are opaque lowercase UUID aliases.
Group child events separately. A launch acknowledgement cannot finish a child.

| Signals | Session projection |
| --- | --- |
| session_start | Reachable, work unknown |
| turn_start, tool_start, tool_end, resumed, child_start | Observed working |
| wait_user, wait_approval | Waiting on input or approval |
| stop, interrupt | Round stopped, session still open |
| failure | Observed error |
| session_end, child_end | Ended for this generation |
| disconnect | Explicitly offline until expiry or a new generation |
| heartbeat | Contact only, cannot extend activity |

TTL is 1–3600 seconds from observation. Expiry preserves timestamps and
returns unknown for transient state. A terminal observation stays historical.
Neither an idle signal nor an ended session changes ticket status or releases
an execution. Availability is an observation, never permission to resume.
Link ticket and execution only from verified Hub records. Permit no-ticket
sessions. A session linked to multiple tickets counts once per agent within
the authorized selection. One running and one waiting session count as both.

For devices and services, use independent Messenger v1 status samples
(state, observed_at, ttl_seconds) from the authorized topic. Do not infer
service health from a reachable device. For example, a device can be up
while its service is failed. Keep the existing five-field MQTT status
payload unchanged. Projected activity is not a new field in that payload.

See the executable multi-session, delayed replay, expiry and health examples
in [activity_test.go](../internal/core/activity/activity_test.go).
