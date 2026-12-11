# Scaling reads

[Back to common patterns](../README.md)

Scale reads when query latency or storage load grows with read traffic. Identify the expensive access patterns, estimate peak reads per downstream dependency, and define how stale each response can be. Warm-cache averages can hide tail latency when a cache miss triggers an expensive query.

## Key solutions

1. **Reduce the cost of a read.** Use query plans to find expensive scans, sort operations, or large joins. Add indexes for frequent filters and sort orders, fetch only the fields needed, and batch lookups behind list endpoints. For queries with stable ordering, cursor pagination can avoid scanning and discarding progressively larger offsets. [PostgreSQL guide to query plans](https://www.postgresql.org/docs/current/using-explain.html)
2. **Cache repeated results.** Use [cache-aside](#common-cache-patterns) to serve repeated reads from a cache and fetch from the database on a miss. Choose where to cache, how to identify equivalent requests, and how long to reuse each result.
3. **Distribute reads across replicas.** Offload eligible reads to replicas when database queries are efficient but aggregate load exceeds primary capacity. Asynchronous replicas can lag. Use the primary for paths that must observe a confirmed write, or route to a replica only after it has replayed the required commit. Include the cache in that decision so it cannot reintroduce stale data. [PostgreSQL hot standby](https://www.postgresql.org/docs/current/hot-standby.html)
4. **Build a read model for costly queries.** Precompute aggregates or maintain a purpose-built projection for queries that repeatedly join or group large datasets. If updates flow through change events, define the allowed delay, keep the projection replayable, and reconcile it against the source of truth. Rebuilds need a catch-up strategy for changes arriving during the rebuild.

## Common cache patterns

### Cache-aside read path

With **cache-aside**, the application manages the lookup and fill. For a product-description request, the API first checks a shared cache such as Redis. On a hit it returns the cached description. On a miss it reads PostgreSQL, stores the result with a TTL (time to live), and returns it. A later request can hit that entry even if it lands on a different API instance. [Microsoft cache-aside pattern](https://learn.microsoft.com/en-us/azure/architecture/patterns/cache-aside)

```mermaid
sequenceDiagram
    participant C as Client
    participant A as API instance
    participant R as Shared cache
    participant D as PostgreSQL
    C->>A: GET product description
    A->>R: Look up product key
    alt Cache hit
        R-->>A: Cached description
    else Cache miss or expired entry
        R-->>A: Miss
        A->>D: Query product description
        D-->>A: Description
        A->>R: Store description with TTL
    end
    A-->>C: Return description
```

When a product description changes, commit the database update and then invalidate the cached entry. A later miss can reload the committed value. The [stale-fill race](#key-trade-offs) matters when a reader has already fetched the old version and is about to cache it.

### Where to put the cache

| Layer | What it serves | Example |
| --- | --- | --- |
| CDN edge | Cacheable HTTP responses before the request reaches the API | Public product images or descriptions |
| In-process cache (L1) | Repeated lookups within one API instance | The hottest product descriptions, with a small size limit |
| Shared cache (L2) | Entries that any API instance can reuse | Product descriptions in Redis |

For an eligible request, the lookup order can be **CDN → API's L1 → shared L2 → database**. Each miss continues to the next layer. Each hit skips the remaining lookups. L1 entries are separate on each API instance, so account for them when designing invalidation or expiration.

- **Cache key.** If a description depends on tenant, product, and language, use a key such as `product-description:v1:tenant-42:sku-123:en-AU`. Include other inputs, such as normalized query parameters, when they change the result. Check access before reusing cached protected data. User-specific results need a key that captures who may see them.
- **Freshness budget.** If a description can be 30 seconds old and L1 receives an L2 value that is already 25 seconds old, L1 has 5 seconds left to serve that value. Preserve the source age across layers or divide the freshness budget between them. [Microsoft cache-aside guidance](https://learn.microsoft.com/en-us/azure/architecture/patterns/cache-aside#problems-and-considerations)
- **HTTP cache policy.** For a public response, `Cache-Control: public, max-age=10, s-maxage=20` gives browsers a 10-second freshness lifetime and shared caches 20 seconds. If the API builds the response from cached data, budget for that data's existing age too. Use `Vary: Accept-Language` if that request header selects the language. Use `Cache-Control: private` to restrict personalized responses to private caches, or `no-store` to prevent HTTP caches from storing the response. [RFC 9111 on HTTP caching](https://www.rfc-editor.org/rfc/rfc9111.html)

### Other common cache policies

These policies govern different parts of the data path. For example, you can combine cache-aside reads with write-through updates.

| Pattern | What happens | Benefit or trade-off |
| --- | --- | --- |
| Read-through | A cache layer or library loads from the database on a miss and returns the value to the application. | Centralizes the miss and fill logic. |
| Write-through | The write path updates the backing store and the cache synchronously before confirming success. | The new value is ready for reads. The write path must handle partial failures. |
| [Write-around](#write-around) | Commit the database write, then invalidate any cached copy. A later read can fill the cache. | Avoids filling the cache with unread updates. The first read after invalidation pays for a database lookup. |
| Write-behind (write-back) | The write path buffers changes and persists them to the backing store asynchronously. | Can batch writes. Durability and ordering depend on how pending writes are stored and replayed. |
| Refresh-ahead | Refresh frequently used entries in the background before expiration. | Avoids some request-time misses at the cost of extra background reads. |

[Oracle Coherence caching strategies](https://docs.oracle.com/en/middleware/standalone/coherence/26.1.0/develop-applications/caching-data-sources.html) · [AWS caching best practices](https://aws.amazon.com/caching/best-practices/)

### Write-around

Write-around controls what happens **on a write**. The application saves the new value to PostgreSQL and removes the old cache entry after the commit. With **cache-aside reads**, the next request that misses fetches the committed value and caches it. Consider a product description updated from v1 to v2. Assume the cache deletion succeeds and the requests below run in order. [Microsoft cache-aside write flow](https://learn.microsoft.com/en-us/azure/architecture/patterns/cache-aside#solution)

| Step | PostgreSQL | Redis | What happens |
| --- | --- | --- | --- |
| Before the update | v1 | v1 | Reads hit Redis. |
| Update commits, then the API deletes the key | v2 | Empty | The write leaves the key unfilled. |
| First read after deletion | v2 | Empty → v2 | The API misses, reads v2 from PostgreSQL, and caches it with a TTL. |
| Later read before expiry | v2 | v2 | The API serves v2 from Redis. |

```mermaid
sequenceDiagram
    participant C as Client
    participant A as API instance
    participant R as Redis
    participant D as PostgreSQL

    Note over R,D: Both stores hold v1
    Note over C,D: Write
    C->>A: Update description to v2
    A->>D: Save v2
    D-->>A: Commit confirmed
    A->>R: Delete cached description
    R-->>A: Deletion acknowledged
    A-->>C: Update succeeded

    Note over C,D: First read after invalidation
    C->>A: GET description
    A->>R: Look up product key
    R-->>A: Cache miss
    A->>D: Read description
    D-->>A: Return v2
    A->>R: Store v2 with TTL
    A-->>C: Return v2

    Note over C,D: Later read before expiry
    C->>A: GET description
    A->>R: Look up product key
    R-->>A: Cache hit with v2
    A-->>C: Return v2
```

This fits a catalog import that updates thousands of products while customers view only a few. The cache fills for the products people request, keeping the other updates from displacing frequently read entries. For a hot product that gets read immediately after every update, the repeated first-read misses can make write-through a better fit.

**Commit before invalidating.** If the API deletes the key first, a reader can miss, read the still-committed v1, and put it back in Redis before v2 commits. Committing first avoids that ordering problem. Failed invalidations and [in-flight stale fills](#key-trade-offs) can still leave old values in the cache. Use a retry policy for invalidations when the freshness requirement calls for it. [Microsoft cache-aside consistency guidance](https://learn.microsoft.com/en-us/azure/architecture/patterns/cache-aside#problems-and-considerations)

## Key trade-offs

| Choice | Benefit | Cost or failure mode |
| --- | --- | --- |
| More indexes | Less work for covered queries | Extra storage and index maintenance on writes |
| Shared cache | Lower latency and fewer database queries on hits | Cache invalidation, network calls, and dependence on the hit rate |
| Read replicas | More database read capacity and isolation for selected queries | Replication lag, replay contention, and possible capacity loss during failover |
| Derived read model | Predictable queries tailored to an access pattern | Extra writes, lag, and operational work when rebuilding |

When updating a value, commit the database write before invalidating its cache entry. A reader with an older snapshot can still fill an empty cache after invalidation. A version-aware fill protocol can reject values older than a recorded revision, including while the cache entry is empty. Budget for the age of the value at fill time as well as the time it spends in cache. Route requests that need current committed state to the authoritative store.

When many popular keys expire together, coalesce concurrent misses for the same key, stagger expirations within the freshness budget, and cap origin concurrency. Test cold starts and cache outages with the cap in place.

## Worked example

A product API serves 20,000 reads per second at peak. Product descriptions account for 18,000 per second and tolerate 30 seconds of staleness. The other 2,000 are inventory reads that must reflect committed changes. Assume each request that reaches the database issues one query and the database has capacity for 5,000 read queries per second at the target latency under the expected write load.

At a 96% description-cache hit rate, the database sees `18,000 × 0.04 + 2,000 = 2,720` reads per second. The minimum hit rate under the assumed capacity is about 83.3%, since at most 3,000 description reads per second can reach the database. A cache outage can push demand to 20,000 per second. Give inventory reads their own concurrency budget and throttle description-cache misses during recovery. Keep the stock reservation itself atomic as described in [Dealing with contention](../dealing_with_contention/README.md).

## Key discussion questions

- Which endpoints cause the most downstream work after joins, fan-out, and retries? What do query plans and p95/p99 latency show?
- Which reads may be stale, which must see the caller's own write, and which require the current committed state?
- How will the system handle a cold cache, a hot key, and one replica falling behind? What is the fallback capacity?
- What makes the next layer worthwhile? Track cache hit rate by endpoint, origin QPS, query latency, replica lag, and projection lag where applicable.

## Recommended videos

Approximate views from public listings checked on 9 December 2026.

- **Distributed caches.** Explains local and distributed caches, eviction, and the consistency cost of write-through and write-back policies. Gaurav Sen, about 1.1M views. [What are Distributed CACHES and how do they manage DATA CONSISTENCY?](https://www.youtube.com/watch?v=U3RkDLtS7uY)
- **Cache design in interviews.** Compares cache placement and cache architectures, then walks through eviction and common failure modes. Hello Interview, about 290K views. [Caching in System Design Interviews w/ Meta Staff Engineer](https://www.youtube.com/watch?v=1NngTUYPdpI)
- **Database read capacity.** Use the indexing, materialized views, and replication sections to see where read capacity can come from. ByteByteGo, about 300K views. [7 Must-know Strategies to Scale Your Database](https://www.youtube.com/watch?v=_1IKwnbscQU)

## Further reading

- Read about expiry and invalidation in the [Microsoft cache-aside pattern](https://learn.microsoft.com/en-us/azure/architecture/patterns/cache-aside).
- Explore plans and the cost of different scans in [Using EXPLAIN in PostgreSQL](https://www.postgresql.org/docs/current/using-explain.html).
