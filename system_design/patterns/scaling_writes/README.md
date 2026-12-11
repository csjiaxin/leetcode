# Scaling writes

[Back to common patterns](../README.md)

Scale writes when the system cannot durably accept or apply changes at the required rate. Establish peak and sustained writes per second, payload size, acceptable ingestion lag, and required ordering. Separate the rate at which the API acknowledges a write from the rate at which it becomes visible in the final store.

## Key solutions

1. **Reduce work per write.** Measure index maintenance, transaction duration, replication bandwidth, and downstream fan-out. Remove redundant work when the read contract allows it. Batch small operations to amortize round trips and commit overhead. Bound batch size and flush time, and define how to retry partial failures. When writes can be combined without losing information the product needs, aggregate them before updating the destination.
2. **Buffer temporary bursts.** A durable queue or log lets producers and consumers operate independently. Acknowledge after the required durable append. Consumers can acknowledge after persisting effects and use stable event IDs to deduplicate redelivery. Size the queue for the expected backlog and define a maximum age. Apply backpressure, reject excess traffic, or shed explicitly optional work if arrivals exceed capacity for long periods. [AWS guide to queue backlogs](https://aws.amazon.com/builders-library/avoiding-insurmountable-queue-backlogs/)
3. **Shard sustained workloads.** Choose a partition key with enough active values to spread writes and with locality for the operations that must be atomic or ordered together. Hash distribution can spread activity well across many distinct keys. Range distribution supports range scans and can concentrate monotonically increasing writes on one range. A deterministic hash suffix can split a popular logical key across multiple buckets when the application can merge the results. [DynamoDB write sharding](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/bp-partition-key-sharding.html)
4. **Preserve ordering where the product needs it.** Order changes per entity or stream when possible. Put an entity's updates in one log partition and have consumers preserve its write order if downstream behavior depends on it. Protect the sink with sequence checks if retries can replay older updates. Applying one order across independent entities limits the parallelism available to process them.

## Key trade-offs

| Choice | Benefit | Cost or failure mode |
| --- | --- | --- |
| Batching | More writes per round trip or commit | Time spent waiting for a batch, plus more work to retry a failed batch |
| Durable queue or log | Burst absorption and recovery from consumer outages | Delayed visibility, duplicate delivery, retention costs, and growing backlog under sustained overload |
| Sharding | Parallel throughput across independent partitions | Skew, resharding, fan-out reads, and cross-shard coordination |
| Per-key ordering | Predictable updates for one entity | A hot key can saturate one partition even with spare capacity elsewhere |

Track arrival and completion rates together with oldest message age, per-partition throttling, and end-to-end visibility lag. A stalled shard can violate a latency target while fleet averages look healthy. For resharding, plan how to backfill data, apply concurrent changes, verify coverage, and switch routing without overlapping write ownership. Use [Dealing with contention](../dealing_with_contention/README.md) when the throughput ceiling comes from requests modifying the same state.

## Worked example

An analytics service accepts 12,000 events per second at baseline. A three-minute burst reaches 30,000 per second. Consumers can sustain 18,000 per second end to end. Assuming an initially empty queue and constant rates during the burst, backlog grows to `(30,000 − 18,000) × 180 = 2.16 million` events. At 500 bytes per event, that is 1.08 GB of payload before protocol overhead, retention, and replication. The broker must also accept the full peak ingress of 15 MB/s in payload.

With FIFO processing and no skew, an event arriving at the end of the burst waits about `2,160,000 / 18,000 = 120` seconds behind older events. At baseline, new events still arrive, leaving 6,000 events per second of spare capacity. Clearing the full backlog takes `2,160,000 / 6,000 = 360` seconds after the burst. Compare the event wait with the product's visibility target and check that the queue can absorb a second burst or consumer outage.

If a database shard sustains 3,000 events per second under a representative batch workload, six evenly loaded shards are the theoretical minimum for 18,000 per second. Budget headroom for skew and failures, then load-test the hottest partition. A 30,000-per-second workload that persists needs more processing capacity or lower admitted load.

## Key discussion questions

- What exactly has happened when the client gets success? Is the event durable, applied to the final store, or readable by downstream users?
- How long and how often do bursts occur? Can the system drain the backlog before the next burst within the visibility target?
- Which entities need ordered or atomic updates? What happens when one of those keys dominates the workload?
- After a consumer commits to the sink and crashes before acknowledging, how is its replay made safe? How are permanent failures surfaced and reprocessed?

## Recommended videos

Approximate views from public listings checked on 9 December 2026.

- **Sharding fundamentals.** Walks through how to spread writes and storage across shards and why the shard key affects query locality. Gaurav Sen, about 1.1M views. [What is DATABASE SHARDING?](https://www.youtube.com/watch?v=5faMjKuB9bc)
- **High-volume ingestion case.** Uses ad clicks to connect a durable event stream, partitioning, and aggregation. The architecture starts at 14:12. Hello Interview, about 280K views. [Design an Ad Click Aggregator](https://www.youtube.com/watch?v=Zcv_899yqhI&t=852s)

## Further reading

- Compare backlog growth and overload options in the [AWS guide to queue backlogs](https://aws.amazon.com/builders-library/avoiding-insurmountable-queue-backlogs/).
- Review how spreading writes across multiple keys affects queries in the [DynamoDB write sharding guide](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/bp-partition-key-sharding.html).
- Explore retry contracts in [Making retries safe with idempotent APIs](https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/).
