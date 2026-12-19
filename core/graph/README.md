# `core/graph`

Compact Bengaluru road graph loader and routing core. Standard library only;
no filesystem or OS dependency in `LoadBytes`, so the same package compiles to
WebAssembly (`GOOS=js GOARCH=wasm`).

## `data/graph.bin` format (version 1)

All integers and floats are **little-endian**. There is no padding between
sections and no trailing data.

### Header (64 bytes)

| Offset | Size | Type | Field |
| --- | --- | --- | --- |
| 0 | 8 | ASCII | magic `BLRGRPH1` |
| 8 | 4 | uint32 | version = 1 |
| 12 | 4 | uint32 | header size = 64 |
| 16 | 4 | uint32 | `N` nodes |
| 20 | 4 | uint32 | `M` directed edge entries |
| 24 | 4 | uint32 | `C` normalized highway classes |
| 28 | 4 | uint32 | `P` stored interior geometry points |
| 32 | 8 | float64 | Douglas–Peucker epsilon in meters (2.0) |
| 40 | 4 | uint32 | flags (0) |
| 44 | 4 | uint32 | reserved (0) |
| 48 | 8 | uint64 | reserved (0) |
| 56 | 8 | uint64 | reserved (0) |

### Sections, in order

1. **Class table** — `C` entries: `uint16` byte length followed by UTF-8 bytes.
   Names are non-empty, sorted, normalized highway classes (`highway` list
   values reduced to their first class; empty/unknown becomes `road`).
2. **Node OSM IDs** — `N` × `uint64`.
3. **Node latitudes** — `N` × `int32`, degrees × 1e7 (E7 fixed point).
4. **Node longitudes** — `N` × `int32`, degrees × 1e7.
5. **CSR offsets** — `N+1` × `uint32`; `offsets[0] = 0`, `offsets[N] = M`.
6. **Edge targets** — `M` × `uint32` node index.
7. **Edge lengths** — `M` × `float32` meters.
8. **Edge speeds** — `M` × `float32` km/h; `0` means absent/unknown.
9. **Edge class indices** — `M` × `uint8`, indexing the class table.
10. **Edge keys** — `M` × `uint8`, the OSMnx parallel-edge key (GraphML edge
    `id`: 0 for the first edge between an ordered node pair, 1 for the second…).
11. **Geometry interior counts** — `M` × `uint16`; number of stored interior
    points for each edge (0 means a straight edge).
12. **Geometry interior points** — `2P` × `int32`, pairs `[latE7, lonE7]`.

The payload after the class table is exactly `20N + 4 + 16M + 8P` bytes.

### Semantics

- Nodes are numbered `0..N-1` in GraphML file order. Node coordinates are
  stored losslessly to 1e-7 degrees (`round(deg * 1e7)`).
- Edge IDs are `0..M-1` in **CSR order**, grouped by source node. Edge `e`
  leaves the unique node `u` with `offsets[u] <= e < offsets[u+1]` and arrives
  at `edgeTargets[e]`. Parallel edges and self-loops are preserved as distinct
  edge IDs.
- Full edge geometry is reconstructed as:
  `node(source) + stored interior points[geomOffsets[e]:geomOffsets[e+1]] + node(target)`.
  Endpoints are never duplicated in the geometry table. Interior points were
  simplified with Douglas–Peucker at 2.0 m with endpoints pinned, in original
  order. Edges with no GraphML `geometry` have zero interior points and
  reconstruct as the two endpoint nodes. Endpoint coordinates in `Point` are
  `(Lat, Lon)` degrees, even though GraphML WKT geometry is written `lon lat`.
- `data/graph_report.json` keeps both raw `edges_by_class` (exact GraphML
  strings) and normalized `edges_by_class_normalized`. Only normalized classes
  are stored in `graph.bin`.

Current snapshot: 313,458 nodes, 771,623 edges, 15 normalized classes,
338,980 interior points, 21,327,211 bytes.

## Exported API

```go
import "blr-drive-time-map/core/graph"
```

### Loading and metadata

- `Load(path string) (*Graph, error)` — read and validate `graph.bin`.
- `LoadBytes(data []byte) (*Graph, error)` — validate/parse an in-memory image
  (use this in the Web Worker after gunzip). The returned `*Graph` does not
  retain `data`.
- `(*Graph) NumNodes() int`, `NumEdges() int`, `NumClasses() int`,
  `NumInteriorPoints() int`, `SimplifyEpsilonMeters() float64`.
- `(*Graph) Classes() []string` (copy), `Class(idx int) string`.
- `(*Graph) NodeOSMID(node int) int64`, `NodeLatLon(node int) (lat, lon float64)`.
- `(*Graph) FindNodeByOSMID(osmID int64) (int, bool)` — linear scan for
  occasional lookups.
- `(*Graph) NearestNode(lat, lon float64) (node int, distMeters float64)` —
  exhaustive great-circle scan (~313k nodes), deterministic, ties to the lower
  index.
- `HaversineMeters(lat1, lon1, lat2, lon2 float64) float64` — great-circle
  meters with `EarthRadiusMeters = 6371000` (the OSMnx radius).

### Edges and geometry

- `(*Graph) OutRange(node int) (start, end int)` — outgoing edge IDs are
  contiguous in `[start, end)`.
- `(*Graph) EdgeSource(edgeID int) int` — `O(log N)` binary search over CSR
  offsets.
- `(*Graph) EdgeTarget(edgeID int) int`,
  `EdgeEndpoints(edgeID int) (source, target int)`.
- `(*Graph) EdgeLength(edgeID int) float64` — meters.
- `(*Graph) EdgeSpeedKPH(edgeID int) float64`,
  `EdgeHasSpeed(edgeID int) bool` (`0` = absent).
- `(*Graph) EdgeClassIndex(edgeID int) int`,
  `EdgeClass(edgeID int) string` (normalized class).
- `(*Graph) EdgeKey(edgeID int) int` — OSMnx parallel-edge key.
- `(*Graph) EdgeGeometryLen(edgeID int) int`.
- `(*Graph) EdgeGeometry(edgeID int) []Point` — reconstructed `(Lat, Lon)`
  polyline including both endpoints; for straight edges it has two points.
- `(*Graph) AppendEdgeGeometry(dst []Point, edgeID int) []Point` — allocation-
  free variant for hot loops.

Invalid edge/node indices panic (programmer error); unreachable routes do not.

### Routing

```go
type CostFunc func(edgeID int) float64       // non-negative; +Inf forbids an edge
type HeuristicFunc func(node int) float64    // admissible lower bound; nil = zero
type Path struct {
    Nodes []int    // len(Edges)+1
    Edges []int    // edge IDs traversed in order
    Cost  float64  // sum of cost(edgeID) along Edges
}
```

- `(*Graph) Dijkstra(source, target int, cost CostFunc) (Path, bool)` — binary
  heap; `nil` cost defaults to length. Returns `(Path{}, false)` for invalid
  nodes or an unreachable target. `source == target` returns a one-node,
  zero-edge path with cost 0.
- `(*Graph) AStar(source, target int, cost CostFunc, h HeuristicFunc) (Path, bool)`
  — `nil` cost defaults to length; `nil` heuristic is zero (Dijkstra). Returns
  the same optimal cost as Dijkstra for an admissible heuristic.
- `(*Graph) StraightLineHeuristic(target int, scale float64) HeuristicFunc` —
  great-circle distance to `target` × `scale`, shrunk by `HeuristicSlack`
  (1e-6) so float32 edge lengths cannot break admissibility. Use `scale = 1`
  for length cost, or `scale = 1/maxSpeedMps` as an admissible bound for a
  travel-time cost. Example:
  ```go
  h := g.StraightLineHeuristic(target, 1.0)
  p, ok := g.AStar(source, target, g.LengthCost, h)
  ```
- `(*Graph) LengthCost(edgeID int) float64` — meters, directly usable as a
  `CostFunc` method value.
- `(*Graph) SpeedTimeCost(edgeID int) float64` — seconds using stored
  `speed_kph`; unknown speed yields `+Inf`.
- `(*Graph) KShortestPaths(source, target, k int, cost CostFunc) []Path` — Yen's
  algorithm, up to `k` loopless paths in non-decreasing cost order. `nil` cost
  defaults to length. Distinct parallel edges count as distinct paths. Returns
  `nil` if unreachable / invalid / `k <= 0`; for `source == target` returns the
  single trivial path.

For the travel-time model (T06), pass a closure directly:

```go
cost := func(edgeID int) float64 {
    return g.EdgeLength(edgeID) / speedMps(edgeID) // any additive, non-negative cost
}
p, ok := g.Dijkstra(source, target, cost)
```

Determinism: for a fixed graph and cost function, Dijkstra, A*, and
`KShortestPaths` are deterministic. The routing search is single-goroutine per
call; `Graph` is immutable after loading and can be shared for concurrent reads
(workspaces are allocated per call).
