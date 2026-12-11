# Common System Design Patterns

Start with the bottleneck or product requirement. Use the simplest design that meets it, then explain what would make you change the design as traffic grows or failures become more common. For estimating load and defining APIs, see the [companion notes](../estimation_and_interfaces/README.md).

## Quick reference

| Pattern | When to reach for it | Typical approaches | Detailed guide |
| --- | --- | --- | --- |
| [Scaling reads](#scaling-reads) | Read latency or database load rises with traffic | Indexes, caches, read replicas | [Guide](scaling_reads/README.md) |
| [Scaling writes](#scaling-writes) | Ingestion exceeds the write path's capacity | Batching, queues, sharding | [Guide](scaling_writes/README.md) |
| [Dealing with contention](#dealing-with-contention) | Concurrent requests compete for the same resource | Conditional writes, locks, per-key serialization | [Guide](dealing_with_contention/README.md) |
| [Handling large blobs](#handling-large-blobs) | File transfers dominate bandwidth or request duration | Object storage, presigned URLs, multipart uploads | [Guide](handling_large_blobs/README.md) |
| [Long-running tasks](#long-running-tasks) | A task takes longer than the request should stay open | Durable job queue, workers, status endpoint | [Guide](long_running_tasks/README.md) |
| [Realtime updates](#realtime-updates) | Clients need to see changes within a latency budget | Polling, server-sent events, WebSockets | [Guide](realtime_updates/README.md) |
| [Multi-step processes](#multi-step-processes) | A process must recover after some steps have succeeded | Transactions, durable workflows, sagas | [Guide](multi_step_processes/README.md) |
| [Proximity search](#proximity-search) | Results depend on distance, radius, or map bounds | Spatial indexes, grid cells, distance filtering | [Guide](proximity_search/README.md) |

## Recommended videos

Hello Interview’s overview covers the eight patterns in the same order as this guide. Use the chapter links for a quick refresher. The creator links to an audio-corrected version in the video description. [8 Patterns to Pass Your System Design Interview](https://www.youtube.com/watch?v=Rd_2oviGqnA)

The guides pair widely watched explanations with worked examples and focused demos. View counts are approximate and come from public listings checked on 9 December 2026.

| Pattern and more videos | Overview chapter | Popular pick |
| --- | --- | --- |
| [Scaling reads](scaling_reads/README.md#recommended-videos) | [01:09](https://www.youtube.com/watch?v=Rd_2oviGqnA&t=69s) | [What are Distributed CACHES and how do they manage DATA CONSISTENCY?](https://www.youtube.com/watch?v=U3RkDLtS7uY) |
| [Scaling writes](scaling_writes/README.md#recommended-videos) | [02:40](https://www.youtube.com/watch?v=Rd_2oviGqnA&t=160s) | [What is DATABASE SHARDING?](https://www.youtube.com/watch?v=5faMjKuB9bc) |
| [Dealing with contention](dealing_with_contention/README.md#recommended-videos) | [03:57](https://www.youtube.com/watch?v=Rd_2oviGqnA&t=237s) | [Design Ticketmaster](https://www.youtube.com/watch?v=fhdPyoO6aXI&t=2118s) |
| [Handling large blobs](handling_large_blobs/README.md#recommended-videos) | [05:12](https://www.youtube.com/watch?v=Rd_2oviGqnA&t=312s) | [Design Dropbox or Google Drive](https://www.youtube.com/watch?v=_UZ1ngy-kOI&t=1653s) |
| [Long-running tasks](long_running_tasks/README.md#recommended-videos) | [06:17](https://www.youtube.com/watch?v=Rd_2oviGqnA&t=377s) | [What is a MESSAGE QUEUE and Where is it used?](https://www.youtube.com/watch?v=oUJbuFMyBDk) |
| [Realtime updates](realtime_updates/README.md#recommended-videos) | [07:51](https://www.youtube.com/watch?v=Rd_2oviGqnA&t=471s) | [WebSockets in 100 Seconds & Beyond with Socket.io](https://www.youtube.com/watch?v=1BfCnjr_Vjg) |
| [Multi-step processes](multi_step_processes/README.md#recommended-videos) | [09:05](https://www.youtube.com/watch?v=Rd_2oviGqnA&t=545s) | [Distributed Transactions Explained: 2 Phase Commit vs Saga Pattern](https://www.youtube.com/watch?v=DOFflggE_0Q) |
| [Proximity search](proximity_search/README.md#recommended-videos) | [10:14](https://www.youtube.com/watch?v=Rd_2oviGqnA&t=614s) | [FAANG System Design Interview: Design A Location Based Service (Yelp, Google Places)](https://www.youtube.com/watch?v=M4lR_Va97cQ) |

## Scaling reads

- **Reduce work per query.** Check query plans, index common filters and sorts, and fetch only the fields or rows you need. Indexes consume space and add work to writes.
- **Reuse results or spread read load.** With cache-aside, the application checks the cache first, then reads from the database and fills the cache on a miss. A CDN serves cacheable content near clients. Read replicas spread queries that still hit the database.
- **Set a freshness requirement.** Asynchronous replicas can lag, and cached results can go stale. Define cache invalidation or expiry, coalesce concurrent misses for popular keys, and route reads that must see a recent write to the primary when needed.

**Example.** Cache popular product descriptions while sending checkout inventory checks to the database that owns stock.

## Scaling writes

- **Batch small writes** to amortize network and commit overhead. Bound the batch size and wait time to protect latency.
- **Use a durable queue for bursts.** A queue absorbs a temporary gap between arrival and processing rates. If arrivals keep outpacing consumers, queue age grows until you add capacity, apply backpressure, or shed work the product can afford to drop.
- **Shard for sustained load.** Choose a partition key that distributes writes under realistic traffic and keeps frequent operations local. Measure load per shard. A high-volume key can dominate a shard, and cross-shard queries or transactions add coordination.

**Example.** Buffer analytics events in a durable log and have consumers batch writes across partitions. Evaluate partition skew and the age of the oldest unprocessed event.

## Dealing with contention

- **Put the invariant at the data owner.** Use a unique constraint, atomic conditional write, or a transaction with the isolation or locking the invariant requires. A separate read and write can race.
- **Match the coordination to the conflict rate.** With rare conflicts, use optimistic concurrency and check a version on write. With frequent conflicts, keep row locks short or serialize requests for the affected key if that fits the workload. Retries, lock waits, and per-key queues all increase latency under load.

**Example.** Reserve stock with an atomic `UPDATE` that decrements the quantity only where `available >= requested`. Zero affected rows means no reservation was made. If a client may retry after losing the response, use an idempotency key to prevent double reservation.

## Handling large blobs

- **Keep metadata in the database and bytes in object storage.** Authorize the request in the API and issue a short-lived presigned URL scoped to the object and operation. The client transfers the bytes directly. Use multipart or resumable uploads for large files and a CDN for frequently downloaded content.
- **Track the file lifecycle.** Create a pending record, verify successful upload before marking it ready, and expire abandoned uploads. Clean up orphaned objects when storage and metadata updates fail independently.

**Example.** A video API returns an upload URL and a video ID. After verifying the stored object, it marks the upload complete and schedules transcoding.

## Long-running tasks

- **Acknowledge durable acceptance.** Record or enqueue the job durably before returning `202 Accepted` and a job ID. Expose a status endpoint for queued, running, succeeded, and failed states. If accepting the job also updates application data, a transactional outbox can keep that update and the intent to enqueue atomic.
- **Run workers with bounded retries.** Assume a retry or redelivery can run the job again. Make side effects idempotent, back off between transient failures, and surface terminal failures for diagnosis. Track queue age and time to completion.

**Example.** A report request returns a job ID immediately. A worker builds the report and records the download location for the status endpoint.

## Realtime updates

- **Choose a transport from the latency budget and message direction.** Start with periodic polling when a delay is acceptable. Use server-sent events (SSE) for a one-way server-to-client stream, or WebSockets when both sides need to send frequent messages over one connection.
- **Plan for fan-out and disconnects.** Pub/sub can route events to gateways that hold client connections. Bound buffers for slow clients. If clients need missed events, resume from a cursor within a defined replay window and fall back to a fresh snapshot when the cursor is too old.

**Example.** A live score page loads a snapshot with an event ID and subscribes to subsequent score changes over SSE. On reconnect it resumes from its last event ID or reloads the snapshot.

## Multi-step processes

- **Use a local transaction when one database can commit the required changes together.** Across services, persist workflow progress so processing can resume after a crash. An orchestrator can schedule the next step, or services can react to one another's events when the dependencies are simple.
- **Define recovery for partial completion.** Make steps idempotent and specify timeouts and retry rules. A saga uses compensating actions to address completed steps when a later step fails. Intermediate states may be visible, and compensation itself needs a retry or escalation path.

**Example.** Checkout reserves inventory, charges the customer, then starts fulfillment. If payment fails permanently after the reservation succeeds, the workflow releases the stock.

## Proximity search

- **Define what “nearby” means.** Choose a radius, the nearest `k` results, or a map bounding box. A scan can work for small datasets. At scale, use a spatial index through a database extension such as PostGIS, or bucket locations into cells with geohash or H3.
- **Filter and rank candidates.** For a radius query with grid cells, include every cell that intersects the search area so you catch results near boundaries. Filter candidates by actual geographic distance. Finer cells reduce candidates per cell and may require more cell lookups. If users care about arrival time, rank a shortlist by road travel time.

**Example.** A ride service searches for available drivers near the pickup point, filters out stale locations, then ranks the shortlisted drivers by estimated pickup time.

The patterns often combine. A video service uses direct uploads for file transfer, background workers for transcoding, a durable workflow for processing and publishing, and realtime updates for progress.

Further reading is available in the [Hello Interview pattern guide](https://www.hellointerview.com/learn/system-design/in-a-hurry/patterns).
