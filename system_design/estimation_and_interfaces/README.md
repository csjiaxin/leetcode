# System Design Interview: Estimate and Define Interfaces

Prepare for the **5–10 minute segment** after requirements clarification: estimate peak traffic, storage and bandwidth where relevant, then define the APIs and main entities that shape your design.

This is a focused resource collection, not an exhaustive catalog. Start with the essentials; use the deeper references when a practice problem needs them. Public resources can change, and some commercial material may require an account or payment.

## 1. What you should be able to do

- Turn product assumptions into average and peak read/write QPS.
- Estimate retained data, network traffic, and a useful cache working set.
- Explain which estimate changes an architectural decision.
- Define a small API contract: inputs, outputs, authentication, pagination and errors.
- Identify entities, relationships, keys and access patterns before choosing a database.
- State assumptions clearly instead of presenting guesses as measured facts.

**Suggested interview pacing:** 2–3 minutes estimating, 2–3 minutes defining APIs and entities. Adjust with the interviewer; do not calculate numbers that do not affect the design.

## 2. Estimation cheat sheet

Use decimal units for rough estimates: `1 KB = 10^3 bytes`, `1 MB = 10^6 bytes`, `1 GB = 10^9 bytes`, `1 TB = 10^12 bytes`. Binary units such as GiB are different. A day has `86,400 seconds` (approximately `10^5` for quick mental math).

| Quantity | Formula / approach | Watch out for |
| --- | --- | --- |
| Daily operations | `DAU × operations per active user per day` | DAU is not registered users or concurrent users |
| Average QPS | `daily operations / 86,400` | Estimate reads and writes separately |
| Peak QPS | `average QPS × assumed peak factor` | Ask about bursts, geography and events; there is no universal factor |
| Logical data growth/day | `writes/day × average stored bytes/write` | Account for metadata, updates, deletes and TTL where relevant |
| Retained logical storage | `growth/day × retention days` | Constant growth is an assumption; state any growth model |
| Physical storage | `retained data × replication factor + indexes + overhead` | Compression and backup policies matter; avoid double counting |
| Peak application bandwidth | `peak requests/s × average payload bytes` | Compute ingress/egress separately; bytes/s × 8 = bits/s |
| Cache payload capacity | `hot objects × average cached object size` | Add key/allocator overhead and replication separately |
| Mean in-flight requests | `average requests/s × mean response time in seconds` | Little's Law requires a stable system and compatible averages |

QPS at the public API is not necessarily database QPS: caching, fan-out, batching and retries change downstream load. Media delivery through a CDN is not the same as origin traffic.

### Worked example: URL shortener

Assumptions for practice, **not industry defaults**:

- 10 million new links/day; 100 million redirects/day.
- Separate peak factor of 5 for both workloads; 500 stored bytes/link including basic metadata.
- Retain links for 365 days; 3 database replicas; ignore growth, compression and indexes initially.
- Redirect response averages 1 KB at the application layer, excluding transport overhead.

| Estimate | Calculation | Result |
| --- | --- | --- |
| Average create QPS | `10,000,000 / 86,400` | ~116/s |
| Peak create QPS | `116 × 5` | ~580/s |
| Average redirect QPS | `100,000,000 / 86,400` | ~1,157/s |
| Peak redirect QPS | `1,157 × 5` | ~5,800/s |
| Logical growth | `10,000,000 × 500 bytes` | 5 GB/day |
| Logical retained storage | `5 GB × 365` | 1.825 TB |
| Replicated data only | `1.825 TB × 3` | 5.475 TB, before indexes/backups/overhead |
| Peak redirect egress | `5,800 × 1 KB` | ~5.8 MB/s, or ~46.4 Mb/s |

**Translate numbers into decisions:** redirects dominate, so consider caching popular mappings. These numbers alone do not prove sharding is necessary; check database capacity, latency requirements and headroom. The redirect estimate does not include downloading the destination website. Click analytics, if required, are a separate write workload.

## 3. Define interfaces without overdesigning

Start with 2–4 core operations. For each, state:

1. Method and resource, or RPC/event name.
2. Required inputs and the caller identity derived from authentication.
3. Response fields and success/error semantics.
4. Retry behavior and whether an idempotency key is needed.
5. Pagination/order for lists; maximum payload and page sizes.
6. Authorization, rate limits and synchronous vs. asynchronous behavior where relevant.

### Example API sketch

```http
POST /v1/links
Authorization: Bearer <token>
Idempotency-Key: <client-generated-key>
Content-Type: application/json

{"destination_url":"https://example.com/article","expires_at":null}

201 Created
{"id":"link_123","short_code":"aB3x9Q","short_url":"https://sho.rt/aB3x9Q"}
```

```http
GET /aB3x9Q

302 Found
Location: https://example.com/article
```

```http
GET /v1/links?limit=20&cursor=<opaque-cursor>
Authorization: Bearer <token>

200 OK
{"items":[{"id":"link_123","short_code":"aB3x9Q"}],"next_cursor":null}
```

- Treat idempotency as an implemented contract, not magic supplied by a header: scope keys to the caller, retain a request fingerprint/result for a defined window, and reject mismatched reuse.
- Choose `301` vs. `302` deliberately: permanent redirects can be cached aggressively; temporary redirects allow more control. Specify cache headers as needed.
- State validation and error behavior, for example `400` invalid input, `401` unauthenticated, `404` unknown link, and `429` rate limited. Decide whether expired links return `404` or `410`.
- A list endpoint should define a stable order, such as `(created_at, id)` descending, and scope results to the authenticated owner. Cursor pagination is not automatically a consistent snapshot.
- For uploads, consider direct object-storage upload URLs; for long-running work, consider `202 Accepted` plus a job-status resource instead of blocking.

## 4. Define main entities from access patterns

A complete schema is not required yet. Name the entities and the keys needed for the important reads/writes.

| Entity | Important fields / keys | Access pattern |
| --- | --- | --- |
| User (if accounts are in scope) | `id`, account attributes | Authenticate/authorize ownership; may belong to an existing identity service |
| Link | `id`, unique `short_code`, `owner_id`, `destination_url`, `created_at`, nullable `expires_at` | Lookup by code; create; list by owner ordered by creation time |
| Idempotency record | `(owner_id, key)`, request fingerprint, saved result, expiry | Retry-safe creation within a defined retention window |
| Click event (optional) | `event_id`, `short_code`, timestamp, minimal analytics dimensions | Append asynchronously; aggregate by link/time |

Discuss these constraints explicitly:

- Unique short codes must be enforced; generating a random code alone does not ensure uniqueness.
- Candidate indexes: unique `short_code`; `(owner_id, created_at, id)` for owner listing.
- A partition key is not simply another name for a primary key; choose it based on distribution and access patterns if partitioning becomes necessary.
- State consistency needs: when must a newly created link become readable? What is acceptable after expiry or deletion?
- Avoid collecting unnecessary personal information in analytics; define retention if analytics is in scope.

## 5. Essential reading and websites

Suggested order: **A → B → C → D → E**. The remaining links are targeted references.

| Priority | Resource | What to study |
| --- | --- | --- |
| A | [System Design Primer](https://github.com/donnemartin/system-design-primer) — free | Estimation, scaling patterns and sample interview designs; connect numbers to architecture |
| B | [ByteByteGo: Back-of-the-envelope estimation](https://bytebytego.com/courses/system-design-interview/back-of-the-envelope-estimation) — commercial course; access may be restricted | Powers of two, approximate capacity and interview-oriented estimation |
| C | [Google API Design Guide](https://cloud.google.com/apis/design) — free | Resource-oriented design, standard methods and naming |
| D | [Microsoft: API design best practices](https://learn.microsoft.com/en-us/azure/architecture/best-practices/api-design) — free | Resources, HTTP semantics, pagination, filtering and versioning |
| E | [DynamoDB: Data modeling building blocks](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/data-modeling-blocks.html) — free | Access-pattern-driven modeling, composite keys, sparse indexes and TTL; concepts are useful beyond DynamoDB |
| Reference | [Google SRE: Handling Overload](https://sre.google/sre-book/handling-overload/) — free | Why peak load, limits and overload behavior matter |
| Reference | [Google SRE: Monitoring Distributed Systems](https://sre.google/sre-book/monitoring-distributed-systems/) — free | Distinguish traffic, latency, errors and saturation |
| Reference | [AWS Builders' Library: Making retries safe with idempotent APIs](https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/) — free | Retry semantics and duplicate side effects |
| Reference | [Stripe: Idempotent requests](https://docs.stripe.com/api/idempotent_requests) — free | A concrete production API contract for retry-safe writes |
| Reference | [Google AIP-158: Pagination](https://google.aip.dev/158) — free | Page tokens, limits and pagination contracts |
| Reference | [HTTP semantics: RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) — free | Methods, idempotency, redirects and status codes; consult relevant sections rather than reading end to end |
| Reference | [OpenAPI Specification](https://spec.openapis.org/oas/latest.html) — free | How to describe an API precisely; do not spend interview time writing a full specification |
| Reference | [PostgreSQL: Multicolumn indexes](https://www.postgresql.org/docs/current/indexes-multicolumn.html) — free | Why index column order should follow query patterns |
| Reference | [DDIA, second edition](https://www.oreilly.com/library/view/designing-data-intensive-applications/9781098119058/) — paid book | Data models, storage/indexing, replication and partitioning; deeper study rather than a quick prerequisite |

Link check (2026-12-09): 17 of the 18 resource URLs returned HTTP 200. O'Reilly returned HTTP 403 to the automated checker, so its availability was not verified. A successful response checks reachability, not the completeness or current availability of every lesson.

## 6. Videos and courses

These are **course/channel entry points**, not claims that each link opens one specific estimation lesson. Search within the channel for the suggested topics; availability and pricing can change.

| Resource | Suggested topics | How to use it |
| --- | --- | --- |
| [ByteByteGo YouTube](https://www.youtube.com/@ByteByteGo/videos) | Back-of-the-envelope estimation, REST API, pagination, database indexes | Short visual introductions; redo each example with different assumptions |
| [Hello Interview YouTube](https://www.youtube.com/@hello_interview/videos) | Capacity estimation, API design, data model, URL shortener | Watch the opening of a design walkthrough; pause before the presenter defines the API |
| [Gaurav Sen YouTube](https://www.youtube.com/@gkcs/videos) | System design basics, load balancing, databases, URL shortener | Practice explaining why an estimate motivates a component |
| [MIT 6.5840 Distributed Systems](https://pdos.csail.mit.edu/6.824/) | Lecture schedule/materials and available recordings on distributed systems | Optional deeper foundation for consistency and failures; not a focused estimation course |

**Active watching:** write your assumptions and API/entity sketch first, watch the relevant segment, then record one trade-off you missed. Avoid passively watching whole playlists.

## 7. A five-session practice plan

Each session takes about 30–45 minutes.

1. **Traffic:** Read A and the estimation portion of B if accessible. Estimate read/write average and peak QPS for a URL shortener and a chat service.
2. **Capacity:** Calculate a photo service's daily upload storage, retention, replication and delivery bandwidth. Separate metadata from media and origin from CDN traffic.
3. **APIs:** Read C and D. Define create/read/list operations for a notification service, including pagination, errors and retries.
4. **Entities:** Read E and the index reference. Model links and notifications; list the access patterns and justify each key/index.
5. **Timed drill:** Spend 6 minutes estimating and defining APIs/entities for a news feed. Explain assumptions aloud, then review with the checklist below.

### Interview self-check

- [ ] I clarified which features and workloads are in scope.
- [ ] I separated reads/writes, averages/peaks, and bytes/bits.
- [ ] I stated retention, payload-size and peak-factor assumptions.
- [ ] I distinguished logical data from replicas, indexes and backups.
- [ ] I connected at least one estimate to a design decision.
- [ ] My APIs cover the core use cases and specify retry/error/list behavior where relevant.
- [ ] My entities, keys and indexes support the stated access patterns.
- [ ] I identified correctness needs and did not pick storage purely by data size.
- [ ] I left time for the architecture and deep dive instead of pursuing false precision.

### Reusable whiteboard template

```text
Scope / assumptions:
DAU; reads/user/day; writes/user/day; peak factors:
Average and peak read/write QPS:
Stored bytes/write; retention; replicas; index/backup allowance:
Ingress/egress payload sizes and peak bandwidth:
Decision driven by these estimates:
Core APIs: method/path, request, response, errors, retry semantics:
Main entities: IDs, relationships, constraints:
Access patterns and candidate indexes:
Open questions / trade-offs:
```
