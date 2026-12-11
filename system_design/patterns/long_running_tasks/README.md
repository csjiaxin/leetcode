# Long-running tasks

[Back to common patterns](../README.md)

Use this pattern when work can outlast a request deadline, needs independent retries, or competes for scarce workers. Give the caller a durable job ID and let a worker process it in the background. Decide how quickly the API must accept work and how quickly the job must finish.

## Key solutions

1. **Make acceptance durable.** Validate the request, persist the job, and return `202 Accepted` with a link to its status. Save a submission idempotency key scoped to the caller and a fingerprint of the request so the client can recover the same job ID after a lost response. For a separate job store and broker, commit the job row and its outbox entry together, then use a relay to publish. A worker may see a duplicate if the relay publishes and crashes before recording success. [RFC 9110 on `202 Accepted`](https://www.rfc-editor.org/rfc/rfc9110.html#name-202-accepted) · [AWS transactional outbox pattern](https://docs.aws.amazon.com/prescriptive-guidance/latest/cloud-design-patterns/transactional-outbox.html)
2. **Track job state and ownership.** Expose `QUEUED`, `RUNNING`, `SUCCEEDED`, `FAILED`, and, when supported, `CANCELLED`. Store timestamps, attempts, and a result pointer or safe error summary. A worker claims a job for a bounded interval and extends the claim while it makes progress. Give each claim a token so a stale worker cannot publish its result after a newer worker takes over. For systems such as SQS, the visibility timeout controls redelivery. Store any required ownership rules in application state. [Amazon SQS visibility timeout](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/sqs-visibility-timeout.html)
3. **Make retries safe at both boundaries.** The API deduplicates submissions and the worker deduplicates effects. Use a stable effect key for a downstream API, or atomically record the local effect and its deduplication record. Commit the durable result before acknowledging the message. If the worker crashes after the effect but before acknowledgement, the next attempt resolves the same effect key. Retry transient errors with bounded exponential backoff and jitter. Record terminal failures and route repeated delivery failures to a dead-letter queue for investigation. [AWS Builders’ Library on idempotent APIs](https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/)
4. **Control how work is scheduled.** Limit worker concurrency by the resource that saturates first, such as CPU, memory, or a downstream API quota. Set queue and tenant limits to prevent one producer from dominating the pool. Use polling as a baseline for status and push updates when the latency requirement warrants a live stream. Cancellation can be cooperative between steps. Define how an in-flight effect is handled if cancellation arrives late.

## Key trade-offs

| Decision | Benefit | Cost or failure mode |
| --- | --- | --- |
| Finish synchronously | Immediate result and fewer components | Work must fit the request timeout and can tie up the serving tier. |
| Accept a background job | Independent worker capacity and completion beyond the client connection | Callers must track completion. Redelivery, queue delay, and result retention need design. |
| Increase the claim interval | Long tasks have more time to finish | Recovery after a dead worker can start later. Heartbeats make the interval adaptive. |
| Checkpoint expensive steps | A retry can resume from the last durable checkpoint | Checkpoint state must remain compatible and correct under concurrent retries. |

## Worked example

A reporting service receives 40 export requests per minute. Each job occupies one slot for 90 seconds on average, so the mean demand is `40 × 1.5 = 60 slots`. Provisioning 90 slots yields a nominal capacity of 60 jobs per minute at that service time. A five-minute spike at 90 jobs per minute adds roughly 150 queued jobs. At the usual arrival rate, the spare 20 jobs per minute drains that backlog in about 7.5 minutes. This estimate assumes full worker utilization during the spike and drain, stable job sizes, and negligible retries and startup delay.

`POST /exports` returns a job ID and `GET /exports/{id}` reports state and, once complete, a private result location. A worker writes to a per-attempt object key and commits one result pointer under its current claim token. If it crashes after committing, the next worker sees the completed job and acknowledges the duplicate. If it crashes after writing the object but before committing, unreferenced output can be cleaned up after a grace period. Alert on oldest queued-job age, end-to-end completion latency, and terminal failures.

## Failure handling

### Persistent job tracking

For export job `8472`, the API returns `202 Accepted` with `Location: /exports/8472` once the job and its outbox entry commit. The client can reconnect and fetch the job by ID. If the submission response is lost, resubmitting with the same idempotency key and input returns `8472`. A delay in publishing the message leaves the job `QUEUED`, and the outbox relay can pick it up after recovery.

The database tracks who owns the job, its state, and any durable checkpoint or result reference. The message can carry just the job ID. To start work, a worker claims the job with a lease and a new claim token. Progress and result updates must match the current token, so an older worker cannot overwrite the result after another worker takes over. Persist meaningful milestones to keep progress reporting useful without adding a write for every unit of work. Choose how long clients can look up the job and how long the result remains available.

### Automatic database retries

Retry transient database failures within a small time budget that fits the worker's lease and the job deadline. Use capped exponential backoff with jitter and release the database connection between attempts. If the outage outlasts that budget, defer the job through broker redelivery or a durable retry schedule. Cap worker concurrency during recovery so retries leave room for ordinary traffic. [AWS guide to timeouts, retries, and backoff with jitter](https://aws.amazon.com/builders-library/timeouts-retries-and-backoff-with-jitter/)

| What happened | What the worker does |
| --- | --- |
| The database confirms a retryable transaction failure | Start a fresh transaction and repeat its reads, decisions, and writes. PostgreSQL serialization failures (`40001`) are one example. [PostgreSQL serialization failure handling](https://www.postgresql.org/docs/current/mvcc-serialization-failure-handling.html) |
| The connection drops while committing the result for job `8472` | Read the job from the authoritative database once it is reachable. If the result committed, acknowledge the message. If another attempt owns the job, stop the old attempt. When retrying, use the same idempotency key and a conditional commit under the current claim. |
| The operation fails a permanent validation or business rule | Persist a terminal failure with a safe reason, then acknowledge the message. Repeating the same inputs would fail again. |

### Dead-letter queue

A dead-letter queue (DLQ) isolates messages that keep failing delivery or processing so workers can continue with other jobs. For example, SQS bases the move on `maxReceiveCount`, which counts receives. Crashes and visibility timeouts can consume that budget even if the worker never recorded a failure. Set it alongside the expected execution time, visibility timeout, and retry policy. [Amazon SQS dead-letter queues](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/sqs-dead-letter-queues.html)

When job `8472` reaches the DLQ, reconcile the message with the job record. If the job already succeeded, keep the recorded result. If the message belongs to the current run and no worker holds a valid claim, record `FAILED` for a confirmed failure or `NEEDS_REVIEW` for an unresolved outcome. Alert on new arrivals and the oldest unresolved message, and retain the job ID, attempt details, and a safe failure summary for diagnosis.

After fixing the cause, redrive selected jobs at a bounded rate. Authorize a new attempt in the job record and retain the original idempotency keys for side effects that may already have succeeded. Check that those keys still cover the replay window before reprocessing.

## Key discussion questions

- Which latency targets apply to submission, queue wait, execution, and completion?
- What if the submitter times out after commit, or the worker crashes immediately after a side effect?
- Which stages can be retried or resumed, and when should retrying stop?
- What limit protects the worker pool and downstream dependencies, and what does the caller see under overload?
- How do cancellation, result expiry, and dead-letter redrive interact with active attempts?

## Recommended videos

Approximate views from public listings checked on 9 December 2026.

- **Queue fundamentals.** Explains why producers hand work off to a queue and how acknowledgements let workers process it asynchronously. Gaurav Sen, about 1.2M views. [What is a MESSAGE QUEUE and Where is it used?](https://www.youtube.com/watch?v=oUJbuFMyBDk)
- **Queue design in interviews.** Covers where a queue fits and which delivery properties, failure modes, and technology choices to discuss. Hello Interview, about 280K views. [Message Queues in System Design Interviews w/ Meta Staff Engineer](https://www.youtube.com/watch?v=1ISRd0bS714)
- **Build a background worker.** Shows jobs and scheduling with a worker and Redis-backed adapter. The worker walkthrough starts at 10:30. Web Dev Simplified, about 70K views. [Every Senior Developer Needs To Know This!](https://www.youtube.com/watch?v=0S48TFrm4UE&t=630s)

## Further reading

- Use a durable workflow when the job has dependencies across services and recoverable intermediate states. See [Multi-step processes](../multi_step_processes/README.md).
- For progress updates and reconnect behavior, see [Realtime updates](../realtime_updates/README.md).
