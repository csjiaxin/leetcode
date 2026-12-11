# Proximity search

[Back to common patterns](../README.md)

Use this pattern when a query starts from a location or a map area. Specify the shape of the result first. “All shops within 2 km,” “the nearest five shops,” and “shops in this map viewport” require different search and stopping rules. Define the distance metric and how recently the location and eligibility of a result must have been updated.

## Key solutions

1. **Scan a small or already-filtered set.** If a category or service-area filter leaves few candidates, compute distance for those candidates directly. Use the scan as a correctness baseline when evaluating an index.
2. **Use a database spatial index for radius and viewport queries.** In PostGIS, use a GiST index on the location column and an index-aware predicate such as `ST_DWithin` for a radius. A `geography` column takes the radius in metres. A `geometry` column uses the units of its coordinate reference system. Check the query plan with realistic data and filters. [PostGIS `ST_DWithin`](https://postgis.net/docs/ST_DWithin.html)
3. **Use index-assisted ordering for nearest-neighbour queries.** PostGIS supports `ORDER BY position <-> query_point LIMIT k`. For `geography`, this operator orders by spherical distance. If the requirement is spheroidal distance, use a candidate selection strategy that preserves the required recall and compute that distance for the final ordering. [PostGIS nearest-neighbour guide](https://postgis.net/workshops/en/postgis-intro/knn.html)
4. **Partition candidates by cell when the serving layer needs geographic routing.** Store each point under its geohash or H3 cell. Query a conservative cover of the search area, then apply the radius filter to the coordinates. With H3, a fill based only on cell centres can omit points near the edge. Use overlap coverage for a shape that contains the full search area, and test boundaries explicitly. [H3 region functions](https://h3geo.org/docs/api/regions/)
5. **Rerank with the product's distance metric.** For pickup or delivery, shortlist candidates geographically, then ask a routing engine for travel times. A river or one-way road can change the order. Tune the shortlist against recall and the routing latency budget.

## Key trade-offs

| Decision | Benefit | Cost or failure mode |
| --- | --- | --- |
| Keep the spatial index beside business data | Filter by availability or category in the same query | Location updates also update the index. Dense searches can still inspect many candidates. |
| Maintain a separate search index | Scale search and ingestion independently | Index lag can expose stale results. Carry versions so delayed events cannot overwrite newer state. |
| Use coarse or fine spatial cells | Coarse cells reduce lookups. Fine cells reduce the number of extra candidates near boundaries. | Coarse cells can become hot in dense areas. Fine cells increase fan-out for wide searches. |
| Rerank more results by travel time | Improves the chance of finding the quickest route | Costs routing time and compute. Geographic truncation makes the overall result approximate for travel time. |

## Worked example

Find up to 20 available driver candidates within 3 km of a pickup point. Assume 50,000 active drivers each report a position every five seconds. The ingest path receives about `50,000 / 5 = 10,000` location updates per second before retries. Measure peak update rate and query latency in dense areas. Store one current position per driver in the serving index and reject out-of-order updates using a per-driver version that accounts for reconnects.

The query below uses a `geography(Point, 4326)` column and a GiST index on `position`. Bind the pickup point as a geography value in longitude, latitude order. It filters by eligibility and freshness, then sorts the matching rows by geographic distance, with a stable tie-breaker.

```sql
SELECT driver_id, ST_Distance(position, $1::geography) AS distance_m
FROM driver_locations
WHERE available
  AND last_seen_at >= now() - interval '30 seconds'
  AND ST_DWithin(position, $1::geography, 3000)
ORDER BY distance_m, driver_id
LIMIT 20;
```

Send the 20 candidates to the routing engine and offer the ride by estimated pickup time. Recheck and reserve the driver at dispatch time with an atomic conditional update. Two riders can receive the same candidate in concurrent searches. See [Dealing with contention](../dealing_with_contention/README.md).

## Compare three implementations

Use the same search contract for all three. Find up to 20 available drivers within 3 km of an example pickup at longitude `144.9631` and latitude `-37.8136`. Ignore locations older than 30 seconds. These queries rank by geographic distance. The dispatch service can then rank the shortlist by road travel time.

### PostgreSQL with PostGIS

Use PostGIS when driver state and locations already live in PostgreSQL and the search benefits from SQL filters or joins. For the query above, add a GiST index and bind the pickup as a `geography` point.

```sql
CREATE INDEX driver_locations_position_gix
ON driver_locations USING GIST (position);

SELECT ST_SetSRID(ST_MakePoint(144.9631, -37.8136), 4326)::geography;
```

`ST_DWithin` can use the spatial index to narrow candidates. The query applies availability and freshness filters before sorting the matches by `ST_Distance` and taking 20. Use `EXPLAIN (ANALYZE, BUFFERS)` on representative data to see whether the planner uses the index and how many rows it sorts. Frequent position updates also maintain the index, so test reads alongside realistic write traffic. [PostGIS radius filtering and indexes](https://postgis.net/docs/ST_DWithin.html)

### Redis geo commands

Use Redis GEO for a point shortlist from a set of recent locations. `GEOADD` stores or updates a driver's position in a geospatial sorted set. `GEOSEARCH` can order candidates by distance within a radius or a box. Both commands take longitude before latitude.

```text
GEOADD geo:drivers:melbourne 144.9700 -37.8120 driver:42
GEOSEARCH geo:drivers:melbourne FROMLONLAT 144.9631 -37.8136 BYRADIUS 3 km ASC COUNT 60 WITHDIST
```

Fetch availability and last-seen metadata for up to 60 nearby candidates, then keep up to 20 qualifying drivers in distance order. If too few qualify, increase the candidate limit within the query budget. A fixed limit can leave out eligible drivers beyond the shortlist. `COUNT ANY` can stop before finding the nearest candidates, so use the ordered query above for nearest-first results. Expiration applies to the entire Redis key. Track freshness per driver and make cleanup check the current version and remove the stale member with `ZREM` atomically. [Redis GEOADD](https://redis.io/docs/latest/commands/geoadd/) · [GEOSEARCH](https://redis.io/docs/latest/commands/geosearch/) · [EXPIRE](https://redis.io/docs/latest/commands/expire/) · [ZREM](https://redis.io/docs/latest/commands/zrem/)

One `GEOSEARCH` targets one key. If the index is partitioned by city or cell, query every partition that intersects the radius, then deduplicate drivers and merge candidates by distance. Size for the busiest partition and for queries that cross a boundary.

### Elasticsearch geo queries

Use Elasticsearch when location is one filter in a broader search experience, such as finding nearby venues by name, category, or opening status. For the driver example, explicitly map the position as `geo_point` and index availability and last-seen time in the same document.

```http
PUT /drivers
{
  "mappings": {
    "properties": {
      "driver_id": { "type": "keyword" },
      "position": { "type": "geo_point" },
      "available": { "type": "boolean" },
      "last_seen_at": { "type": "date" }
    }
  }
}
```

```http
POST /drivers/_search
{
  "size": 20,
  "query": {
    "bool": {
      "filter": [
        { "term": { "available": true } },
        { "range": { "last_seen_at": { "gte": "now-30s" } } },
        { "geo_distance": {
          "distance": "3km",
          "position": { "lat": -37.8136, "lon": 144.9631 }
        } }
      ]
    }
  },
  "sort": [
    { "_geo_distance": {
      "position": { "lat": -37.8136, "lon": 144.9631 },
      "order": "asc",
      "unit": "m"
    } },
    { "driver_id": "asc" }
  ]
}
```

Use `geo_bounding_box` for a map viewport and `geo_shape` queries for relationships with service-area polygons. Search sees updates after an index refresh. Measure the time from a location update to when it becomes searchable, including any ingestion backlog. Recheck eligibility with the owning service before assignment. [Elastic geo queries](https://www.elastic.co/docs/reference/query-languages/query-dsl/geo-queries) · [Distance sorting](https://www.elastic.co/docs/reference/elasticsearch/rest-apis/sort-search-results#geo-distance-sorting) · [Index refreshes](https://www.elastic.co/docs/manage-data/data-store/near-real-time-search)

### Design and practice

| Start with | When it fits | Cost to account for |
| --- | --- | --- |
| PostGIS | The business data is in PostgreSQL and SQL filters or spatial operations matter | Spatial index maintenance and query cost in dense areas |
| Redis GEO | The hot path needs a simple, in-memory shortlist of current points | Memory, separate metadata checks, and cross-partition searches |
| Elasticsearch | Proximity is combined with text search, filters, or search ranking | Indexing and refresh lag, plus a separate search projection |

Try the same fixture in each engine. Set the timestamps relative to the query time.

| Driver | Longitude | Latitude | Available | Last seen |
| --- | ---: | ---: | --- | --- |
| `driver:42` | 144.9700 | -37.8120 | Yes | 5 seconds ago |
| `driver:43` | 144.9640 | -37.8137 | Yes | 45 seconds ago |
| `driver:44` | 144.9645 | -37.8140 | No | 5 seconds ago |
| `driver:45` | 145.0500 | -37.8136 | Yes | 5 seconds ago |

Only `driver:42` should pass the full search. Redis returns nearby positions first, so check that application filtering excludes `driver:43` and `driver:44`. Then move a candidate close to the 3 km edge. PostGIS `geography` uses a spheroid by default, while Redis and Elasticsearch's default arc distance use spherical models. If the radius is a hard business boundary, define a single distance model. Allow enough margin in the candidate radius and count to preserve qualifying results before the final distance check.

## Key discussion questions

- **What if the radius returns too few results?** Expand in stages up to a product-defined radius or latency limit, then return the candidates found. Large viewports may need clustering or pagination.
- **What happens along a shard or cell boundary?** Query all relevant neighbours, merge by ID and version, and filter by exact distance. Include tests for a candidate across a cell boundary and for viewports crossing the antimeridian if the system serves them.
- **What if the location index falls behind?** Track index update lag and candidate age. Exclude records beyond the freshness limit, and recheck availability with the owning service before assignment.
- **How do you decide when to shard?** Compare p95 and p99 latency, candidates scanned per query, index update throughput, and load per region. Test downtown and sparse regions separately because similar radii can produce very different workloads.

## Recommended videos

Approximate views from public listings checked on 9 December 2026.

- **Nearby search case.** Builds a Yelp-style proximity service around radius queries, location indexes, and read scaling. ByteByteGo, about 600K views. [FAANG System Design Interview: Design A Location Based Service (Yelp, Google Places)](https://www.youtube.com/watch?v=M4lR_Va97cQ)
- **Spatial index deep dive.** Compares R-trees and cell-based indexes such as geohash, S2, and H3. Pay attention to the boundary cases. Hello Interview, about 56K views. [Proximity Search & Geospatial Indexes Explained](https://www.youtube.com/watch?v=dQXdSxn7d1g)

## Further reading

- For a simpler geospatial serving layer, see how Redis searches one sorted set by radius or box and how early stopping affects results. [Redis `GEOSEARCH`](https://redis.io/docs/latest/commands/geosearch/)
