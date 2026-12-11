# Realtime updates

[Back to common patterns](../README.md)

Start with the time from a committed change to a visible update, the peak number of connected clients, and the delivery guarantee. A score display can recover by fetching the latest score. A play-by-play feed needs a recoverable record of each play.

## Key solutions

### Choose a client transport

| Approach | Fits when | What it costs |
| --- | --- | --- |
| Periodic polling | Changes are infrequent and seconds of delay are acceptable | A steady request rate even when nothing changes. A shorter interval increases load. |
| Long polling | The client needs an update soon after a change and can reopen an HTTP request after each response or timeout | Open requests consume capacity. Timeout and reconnect bursts still need handling. |
| Server-sent events (SSE) | The server pushes text updates and the client can send occasional commands through ordinary HTTP requests | A persistent HTTP response. Proxies must stream without buffering and allow the connection to stay open. |
| WebSocket | Both sides send frequent messages, as in interactive collaboration | A persistent bidirectional connection. Define subscriptions, liveness checks, reconnection, and flow control in the application. |

### Route updates to the right connections

Gateways own client connections and maintain a local mapping from topic to subscribers. A publisher emits one event per change. A router or pub/sub broker fans it out to gateways with interested clients, and each gateway writes it to matching connections. See [Pub/Sub for realtime updates](#pubsub-for-realtime-updates) for a cross-gateway chat example.

Decide whether clients need the latest state, every event, or a bounded replay window. For replay, persist events before broadcasting them. If one database owns both application state and the event to publish, write both in a transaction with an outbox. Scope ordering to a match, room, or other entity. A partitioned log can preserve a consistent log order for events sharing a partition.

### Recover from gaps

Return a snapshot with a cursor for the position it reflects. Subscribe for events after that position, including any that arrived while the client fetched the snapshot. Use the same ordered feed for replay and live updates, or arrange a handoff that preserves events during the switch. Ignore duplicates using a stable event ID or version.

With browser SSE, the server can set `id` fields and receive the latest ID in `Last-Event-ID` on automatic reconnect. That cursor tracks where the browser received the stream. If recovery depends on events the application has durably applied, track that position at the application level. Resume within the retention window. Once the cursor expires, refresh the snapshot for a state display or read from retained history for a feed that must show every event. [WHATWG HTML Standard](https://html.spec.whatwg.org/multipage/server-sent-events.html#the-last-event-id-header)

## Key trade-offs

- **Connection capacity and update volume scale independently.** Measure open connections, memory and file descriptors per gateway, and outbound messages and bytes per second. Estimate load for the most popular topics as well as the entire service.
- **Slow clients create backpressure.** Set a per-connection buffer limit. Coalesce replaceable state such as progress percentages. For a feed that requires every event, disconnect lagging clients and let them replay from a cursor. The browser `WebSocket` API has no built-in receive-side backpressure, so a high-volume feed needs application-level rate or flow controls. [MDN WebSocket API](https://developer.mozilla.org/en-US/docs/Web/API/WebSocket)
- **Reconnects create bursts.** Set heartbeat intervals against the shortest intermediary idle timeout, stagger retries where the client controls them, and spread recovery load across gateways. Check authorization on connection or subscription and define how revoked access affects existing streams.

## Worked example

Design a live score page with 200,000 concurrent viewers and a two-second update target at p95. Five-second polling generates approximately `200,000 / 5 = 40,000 requests/s` even during quiet periods and often exceeds the freshness target. Use SSE because score updates travel from the server to viewers.

For a top match with 50,000 viewers and a burst of two updates per second, gateways deliver `100,000 messages/s`. At 300 bytes per message, that is about `30 MB/s` of payload egress for that match, before protocol overhead and heartbeats. Load-test the per-gateway connection and delivery limits under that skew and allow capacity for gateway failure.

The scoring service records a new score with a match version. The snapshot endpoint returns the score and version together. The event stream replays changes since that version, then delivers new updates. If a viewer’s last version has fallen out of the replay window, the client reloads the snapshot and resubscribes.

## Transport deep dive

### Polling

With periodic polling, a client sends `GET /matches/123/score` at a fixed interval. If backends share access to the score, the load balancer can send each request to any healthy backend. A client that has a cached response can send its `ETag` in `If-None-Match` and reuse the cached score if it receives `304 Not Modified`. This saves response bytes. The edge still handles each request. [RFC 9110 on conditional requests](https://www.rfc-editor.org/rfc/rfc9110.html#section-13.1.2)

For the 200,000 viewers above, shortening the interval from five seconds to two raises traffic from 40,000 to 100,000 requests per second. A score change just after a poll can wait almost the full interval before the next request. Stagger client schedules to smooth bursts and leave time in the freshness budget for network and processing delays.

With **long polling**, the backend holds a request until it has an update or reaches an application timeout. The client then sends another request with the last version it applied. This lets the backend return changes that arrived between requests. Set the application timeout below intermediary limits, leave time for the response to travel, and size for outstanding requests as well as request rate. [RFC 6202 on long polling](https://www.rfc-editor.org/rfc/rfc6202.html#section-2)

### Server-sent events

An SSE client opens an HTTP request and keeps reading a `text/event-stream` response. The gateway sends multiple events over that stream. For the scoreboard, the browser can receive scores over SSE and send an occasional command, such as following a match, with a separate HTTP request.

Flush each event promptly and check whether the proxy or CDN buffers the response. A stream can appear healthy while viewers receive several updates in one delayed batch. Send SSE comment lines as heartbeats to keep idle streams open through intermediaries. For reconnects, see how to [recover from gaps](#recover-from-gaps) with event IDs and a snapshot. [MDN guide to SSE stream format](https://developer.mozilla.org/en-US/docs/Web/API/Server-sent_events/Using_server-sent_events#event_stream_format)

### WebSockets

Use WebSockets when both sides need to send frequent messages on the same connection. In live match chat, a viewer can send a message while the gateway pushes new messages from the room. Either side can initiate a message after the connection opens. [WebSocket protocol](https://www.rfc-editor.org/rfc/rfc6455.html)

```mermaid
sequenceDiagram
    participant C as Client
    participant L as Load balancer
    participant G as Chat gateway
    C->>L: Open WebSocket
    L->>G: Route to a healthy gateway
    G-->>L: Accept connection
    L-->>C: Connection established
    C->>L: Send chat message
    L->>G: Forward message
    G->>L: Push a room update
    L->>C: Forward update
```

The load balancer selects a backend when a new WebSocket connection or SSE stream opens. The active connection or stream stays on that gateway until it ends. Clients in the same room can land on different gateways, so a pub/sub route delivers room events to each gateway with subscribers. A reconnect may reach a new gateway. Authenticate again, rebuild subscriptions, and resume from a cursor if the client needs missed events. For rolling deployments, stop routing new connections to the draining gateway and allow existing streams time to finish or reconnect. [AWS Application Load Balancer WebSocket routing](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/edit-target-group-attributes.html)

## Pub/Sub for realtime updates

The sender has a WebSocket to Server B, and the recipient has a WebSocket to Server A. Server B publishes to the room's channel. The broker forwards the event to subscribed gateways, and Server A pushes it to the recipient over the existing socket. Server B only needs the channel name to route the event.

### Follow a chat message

After authorizing a room join, each gateway maps the room to its local sockets. It subscribes to `room:123` when its first local member joins and releases that subscription when its last local member leaves. One room channel serves group chat. A per-user channel can deliver a private notification to all of the user's connected devices.

```mermaid
sequenceDiagram
    participant S as Sender
    participant B as Server B
    participant D as Message store and outbox
    participant P as Pub/Sub broker
    participant A as Server A
    participant R as Recipient
    R->>A: Join room 123
    A->>P: Subscribe to room 123
    P-->>A: Confirm subscription
    S->>B: Send message
    B->>D: Commit message and outbox event
    D-->>B: Confirm commit
    B-->>S: Acknowledge saved message
    B->>P: Publish room event via outbox relay
    P->>A: Deliver event to subscribed gateway
    A->>R: Push message over WebSocket
```

The sender's acknowledgement means the message is saved. A recipient delivery or read receipt is a separate application event. If the acknowledgement is lost, the sender can retry with the same client-generated ID to retrieve the saved message. The outbox relay can run separately from Server B. It may publish again after a crash, so subscribers use the stable server-assigned `message_id` to deduplicate events. [AWS transactional outbox pattern](https://docs.aws.amazon.com/prescriptive-guidance/latest/cloud-design-patterns/transactional-outbox.html)

### Choose the right fan-out

Figure out which gateways need a copy. With a channel per room, the broker sends only to gateways subscribed to that room. Reusing the live score example, two events per second across 100 subscribed gateways generate 200 broker-to-gateway deliveries per second. The 50,000 viewers still require 100,000 gateway-to-client sends per second. Size both hops, and check how a popular room's viewers are distributed across gateways.

A Kafka consumer group divides partitions among its workers. If Server A and Server B are in one group, the partition may be assigned to B even though A holds the recipient's socket. Use a consumer group for a dispatcher fleet that routes each event to every interested gateway, or give each independent subscriber its own subscription when the resulting fan-out is acceptable. [Apache Kafka consumer group behavior](https://kafka.apache.org/44/javadoc/org/apache/kafka/clients/consumer/KafkaConsumer.html)

### Recover missed events

Redis Pub/Sub delivers a live event at most once and offers no replay. That fits a transient typing indicator. For chat history, keep a durable message store and let recipients resume from their last applied room sequence. On a gateway's broker reconnect, run catch-up even for clients whose WebSockets stayed open. [Redis Pub/Sub delivery semantics](https://redis.io/docs/latest/develop/pubsub/#delivery-semantics)

To close the gap between history and live delivery, start buffering live events and confirm the broker subscription before reading history. Read the history and its highest committed sequence from the same snapshot. Then forward buffered events beyond that sequence in order and serialize the switch to live delivery with incoming events. In a room with consecutive message numbers, a recipient that has applied `42` and receives `44` can fetch the missing `43` before applying `44`. Bound the catch-up buffer and restart from the last applied cursor if it fills.

## Key discussion questions

- What latency target matters, and where does its clock start and stop?
- Does the client need every event or the latest valid state? Within what scope must updates arrive in order?
- How do you prevent gaps between fetching a snapshot and subscribing?
- Which gateways need each event, and how do their clients catch up after a broker disconnect?
- How do proxy buffering, idle timeouts, and gateway draining affect update delivery?
- What happens when a gateway fails, the most popular topic spikes, or a client reads too slowly?
- Which metrics show a broken delivery path? Consider publish-to-client lag, dropped or coalesced events, and reconnect rates.

## Recommended videos

Approximate views from public listings checked on 9 December 2026.

- **Transport comparison.** A short comparison of periodic polling, long polling, server-sent events, and WebSockets. Hello Interview, about 72K views. [4 ways to push real-time updates to clients. Most engineers only know 1.](https://www.youtube.com/watch?v=38IqoJd7j5E)
- **Build a small group chat.** Introduces bidirectional WebSockets and shows a small Socket.IO app. Fireship, about 1.3M views. [WebSockets in 100 Seconds & Beyond with Socket.io](https://www.youtube.com/watch?v=1BfCnjr_Vjg)
- **Scale to multiple gateways.** Demonstrates message fan-out across load-balanced WebSocket servers with Redis and HAProxy. Hussein Nasser, about 116K views. [Scaling Websockets with Redis, HAProxy and Node JS](https://www.youtube.com/watch?v=gzIcGhJC8hA)

## Further reading

- Browser event streams, event fields, and connection handling. [MDN guide to server-sent events](https://developer.mozilla.org/en-US/docs/Web/API/Server-sent_events/Using_server-sent_events)
- Partition offsets and how consumers recover their read position. [Apache Kafka consumer documentation](https://kafka.apache.org/44/javadoc/org/apache/kafka/clients/consumer/KafkaConsumer.html)
