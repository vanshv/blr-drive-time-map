# 4. Queries and the browser: from fitted model to map

[← 3. Validation](../validation/README.md) · [How it works](../README.md) · [Terms](../README.md#terms)

A query is a reachability calculation on the road graph, using the fitted all-day cost table. The same Go query package runs natively for checks and is compiled to WebAssembly for the site.

## One Dijkstra per start point, then an intersection

- **Snap each start point to the nearest graph node.** This is a node snap, unlike the edge-candidate snaps used by map matching. Up to five start points are allowed.
- **Run Dijkstra from each snapped node** with a cutoff of `minutes × 60` seconds. Every edge costs `length_m × sec_per_m[class] + junction_s`, where `sec_per_m[class]` is the class's group mean rate and `junction_s` is 7.4909 s. The result is that start point's reachable node set.
- **Intersect the reachable sets.** A node is shared only if every start point can reach it within the limit. With one start point this is just that point's set.
- **Draw a road edge** only when both of its endpoints are in the shared set and the edge is at least 15 m long for limits up to 20 minutes, 25 m for limits up to 30 minutes, or 45 m above 30 minutes. The length filter hides tiny boundary stubs. Each road is coloured by its worst-case reach time across the start points, so the colour shows how close the road is to the limit.
- **List a venue** when its snapped node is in the shared set. The 3,807 named restaurants, bars, pubs and beer gardens were pre-snapped to graph nodes at build time.

![A group query takes the intersection of each start point's reachable set](../diagrams/shared-reach.svg)

*Figure 4. Schematic of a two-point query. Each start point has its own reachable set within the time limit. The page shows roads and venues in the intersection. Roads reachable from only one point are omitted, even if they sit next to the shared region.*

## Same engine in the browser

The reachability package `core/query` is compiled to WebAssembly. The shipped module `docs/core.wasm` is 2,919,286 bytes. The graph is shipped gzipped as `docs/data/graph.bin.gz`, 9,599,718 bytes, with 313,458 nodes and 771,623 edges. There is no backend, database or API key.

In the browser, a Web Worker fetches `data/model.json` first to read the graph version `2a0692622bb4` (the first 12 hex characters of the graph file's SHA-256). It then fetches the gzipped graph as raw bytes, decompresses it with `DecompressionStream('gzip')`, and caches the uncompressed bytes in Cache Storage under `blr-graph-2a0692622bb4`. The graph work stays off the main thread. MapLibre GL JS 4.7.1 draws the basemap, reachable roads and venues. The basemap tiles come from OpenFreeMap and fonts from Google Fonts; if those fail to load, the map page still draws the reachable roads and venue list on a plain fallback background with a note.

Native `cmd/parity` and the browser run agree exactly on three fixed scenarios. The browser run uses the real worker, WebAssembly module and Cache Storage path.

| Scenario | Start points | Count | Limit | Road edges | Venues | Worst reach time |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| S1 | MG Road | 1 | 20 min | 20,615 | 1,168 | 20.00 min |
| S2 | MG Road + Whitefield | 2 | 30 min | 395 | 10 | 30.00 min |
| S3 | MG Road, Whitefield, Electronic City, Airport, Jayanagar | 5 | 60 min | 0 | 0 | 0.00 min |

S3 returning nothing is correct, not an error. Those five points are spread across Bengaluru and share no road or venue that all five can reach within 60 minutes, so the intersection is empty.

## Limits and what this does not claim

- **Bus probes are not cars.** The speeds come from BMTC buses, which stop, follow bus routes and drive differently from cars. The best evidence against treating them as car speeds is the failed car check: LOOCV MAPE 42.356%, worst error 30.947 min, and worse than the old table on 3 of 5 trips. There are only five external car trips. See [Honest failures](../validation/README.md#honest-failures).
- **Thin time coverage.** Seven daily files cover 11 to 18 December 2026, but almost all pings fall in five busy days, with weekday daytime dominating. The model has no live traffic, incidents, road closures or turn-by-turn navigation.
- **Hour buckets are mostly empty or thin.** Only 15 of 48 weekday/weekend × hour buckets are non-empty, and 34 have fewer than 500 transitions and are shrunk to all-day. The site does not claim hour-specific accuracy; it ships the all-day model.
- **The local speed estimate fails its sanity band.** Local median free-flow speed is 39.601 km/h against an 8–30 km/h band. It was not clamped or tuned.
- **Sparse pings leave real ambiguity.** Pings are about 90 seconds apart. The HMM and the multi-candidate EM are built around that, but they cannot recover a path that the data does not distinguish. The literal fixes-only diagnostic, which keeps bus-stop dwell, scores MAPE 45.747% and bias −51.424% on 615 test chains; see [diagnostics](../validation/README.md#why-matched-path-is-primary-and-what-the-diagnostics-say).
- **An empty intersection is a valid answer.** S3 returns 0 roads and 0 venues within 60 minutes. That means the five points have no shared reach under the model, not that the query failed.
- **Browser requirements.** The site needs WebAssembly and `DecompressionStream`; Safari older than 16.4 shows an update message. The WASM build uses a small hand-written JSON parser to stay under the 3 MB limit; native commands still parse and validate through the full Go model package. MapLibre, OpenFreeMap and Google Fonts are external requests on the main map page; these README files load nothing external.

In one sentence: this is a static, all-day, bus-probe-fitted reachability map with a validated held-out score on its own chains, not a live car ETA or navigation service.

---

Previous: [3. Validation](../validation/README.md) · Back to [How it works](../README.md)
