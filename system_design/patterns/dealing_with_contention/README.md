# Dealing with contention

[Back to common patterns](../README.md)

Contention occurs when concurrent operations conflict on shared state. Start by stating the invariant and identifying which records and service own it. A ticketing system might guarantee one successful reservation per assigned seat, while a stock system might guarantee that available quantity stays nonnegative. Measure conflict rates and wait time for individual keys as well as across the system.

## Key solutions

1. **Enforce simple invariants in a single write.** Use a unique constraint for one active claim per resource, an atomic increment for a counter, or a conditional update that checks current state and changes it together. A read followed by an unconditional write can lose concurrent updates. An insert or conditional update can return a conflict as a normal product outcome. [PostgreSQL transaction isolation and concurrent updates](https://www.postgresql.org/docs/current/transaction-iso.html)
2. **Use optimistic concurrency when conflicts are uncommon.** Read the current version and include it in the update condition. If another writer advanced it, reload and recompute or return a conflict to the client. Bound automatic retries and use jitter under load. A version check on one row protects that row. Rules across several rows need coordination that covers the full invariant, such as locking a shared guard row or running an appropriate serializable transaction.
3. **Lock and transact when a decision spans related changes.** For a transaction that depends on several rows, use locks that cover the invariant or a database isolation level that provides the required guarantees. For example, `SELECT … FOR UPDATE` protects selected existing rows during a PostgreSQL transaction. Acquire locks in a consistent order, keep transactions short, and retry whole transactions on retriable serialization failures or deadlocks. A check for the absence of a row needs a separate mechanism such as a unique constraint or serializable isolation. [PostgreSQL explicit locking](https://www.postgresql.org/docs/current/explicit-locking.html)
4. **Serialize commands by resource when it fits the product.** Route requests for one resource to one ordered stream or logical owner, and let independent resources proceed in parallel. Preserve correctness across retries and ownership changes with a durable sequence or an atomic check in the storage layer. A distributed lease may expire while a paused writer still has a request in flight. With fencing, the resource rejects writes carrying a lease token older than the highest one it has observed. [Martin Kleppmann on lease expiry and fencing](https://martin.kleppmann.com/2016/02/08/how-to-do-distributed-locking.html)

## Key trade-offs

| Choice | Benefit | Cost or failure mode |
| --- | --- | --- |
| Constraint or conditional write | Small coordination scope at the data owner | A single hot item still has finite throughput |
| Optimistic version check | Writers avoid waiting on a lock across the read and write | Conflicts waste work and can cause retry storms |
| Locks or serializable transactions | Can preserve invariants across related changes | Lock waits, deadlocks, or serialization failures require bounded recovery |
| Per-resource serialization | A clear execution order and independent parallelism across resources | One hot resource queues up, and failover needs durable ownership and replay semantics |

## Worked example

Two customers concurrently request two tickets each when three general-admission tickets remain. The inventory table has one row per show, keyed by `show_id`. Inside the reservation transaction, issue this PostgreSQL update with the show ID and a strictly positive requested quantity.

```sql
UPDATE inventory
SET available = available - $2
WHERE show_id = $1 AND available >= $2
RETURNING available;
```

In PostgreSQL's default Read Committed isolation, the second update waits if the first is still modifying the row. After the first commits, PostgreSQL rechecks the predicate against the new value. Only one reservation succeeds because the remaining quantity is one. For assigned seating, a table of active claims can use a unique constraint on `(show_id, seat_id)`. [PostgreSQL Read Committed behavior](https://www.postgresql.org/docs/current/transaction-iso.html#XACT-READ-COMMITTED)

A timeout may occur after the successful transaction commits. Scope a client-supplied idempotency key to the caller and store the reservation, request fingerprint, and recorded outcome atomically with the decrement. A replay with the same key and input returns the recorded result. A replay with altered input fails validation. If the product supports expiring holds, expire each hold with a conditional state transition and restore stock in the same transaction, so checkout and expiry cannot both win. [AWS idempotent API guidance](https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/)

## Key discussion questions

- What rule must hold, and which rows or services can change the facts it depends on?
- Are conflicts mostly rare retries or sustained pressure on one resource? What do lock wait, abort rate, and per-key queue depth show?
- What happens if the caller times out after commit or the same event arrives twice? Where does the original outcome live?
- Can scarce stock be split into disjoint quotas with a safe rebalancing protocol? What utilization or fairness changes would that introduce?

## Recommended videos

Approximate views from public listings checked on 9 December 2026.

- **Ticket booking case.** Watch the deep dive from 35:18 for seat holds and how reservations prevent double booking. Hello Interview, about 1.1M views. [Design Ticketmaster](https://www.youtube.com/watch?v=fhdPyoO6aXI&t=2118s)
- **Race-condition strategies.** Compare version checks, database row locks, and per-key queues using interview examples. ShowOffer, about 49K views. [How to Handle Race Conditions in System Design](https://www.youtube.com/watch?v=O-jExVEQB1U)
- **Production inventory reservations.** Watch from 6:32 to see how Shopify addressed hot rows in MySQL using finer-grained reservations and `SKIP LOCKED`. Hello Interview, about 51K views. [Why Shopify Moved Inventory Reservations from Redis to MySQL](https://www.youtube.com/watch?v=CheTuMvFXwc&t=392s)

## Further reading

- Review which concurrent behaviors an isolation level permits in [PostgreSQL transaction isolation](https://www.postgresql.org/docs/current/transaction-iso.html).
- Compare row locks and deadlock handling in [PostgreSQL explicit locking](https://www.postgresql.org/docs/current/explicit-locking.html).
