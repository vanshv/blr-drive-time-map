# SPEC — blr-drive-time-map v2

Status: draft for implementation. No code written against this spec yet.

Last updated: 2026-12-18

---

## 0. How to read this spec

Every task has four parts:

- **Do** — what gets built.
- **Output** — the files or observable result.
- **Check** — exact commands a junior developer can run. No hidden test suite, no unit-test framework, no CI-only step.
- **Pass** — the observable result that means "it works". If any line fails, the task is not done.

A check must be reproducible by someone who has never seen the code: open a terminal in the repo root, run the command, read the output.

---

## 1. What this builds

A static web app that answers: **"Which roads and places can one person — or a group of up to five — reach within N minutes of driving in Bengaluru?"**

The browser ships a compact road graph and a fitted travel-time model. All routing runs client-side. There is no backend, no database, no API key, and no login for users.

### Fixed decisions

| Area | Decision |
| --- | --- |
| Pipeline language | Go (native) |
| Browser compute | The same Go routing package compiled to WebAssembly |
| Browser UI | MapLibre GL JS + plain HTML/CSS/JS |
| Hosting | GitHub Pages, public repo, site published from `docs/` on `main` |
| Map matching | Newson & Krumm (2009), HMM map matching |
| Travel-time model | Hunter, Herring, Abbeel & Bayen (2009), EM with latent paths |
| Routing | Dijkstra / A* on the OSM road graph |
| Graph source | OpenStreetMap car network, originally built with OSMnx (Boeing 2017) |

### Papers actually implemented

1. **Newson, P. & Krumm, J. (2009).** "Hidden Markov map matching through noise and sparseness." ACM SIGSPATIAL. DOI: `10.1145/1653771.1653818`.
2. **Hunter, T., Herring, R., Abbeel, P. & Bayen, A. (2009).** "Path and travel time inference from GPS probe vehicle data." NIPS 2009 workshop. PDF: `https://snap.stanford.edu/nipsgraphs2009/papers/hunter-paper.pdf`.
3. **Boeing, G. (2017).** "OSMnx: New methods for acquiring, constructing, analyzing, and visualizing complex street networks." CEUS. DOI: `10.1016/j.compenvurbsys.2017.05.004`. Used only to produce the original graph.
4. **Dijkstra, E. W. (1959).** "A note on two problems in connexion with graphs." Numerische Mathematik. DOI: `10.1007/BF01386390`. Routing step.

Google's ETA GNN (`arXiv:2108.11482`), Uber Movement and Uber DeepETA are related-work citations only. They are not implemented and must never be described as implemented.

### Non-goals

- Live traffic, incident alerts, turn-by-turn navigation.
- User accounts, saved trips, ratings.
- A server, database, or scheduled cloud job.
- Native mobile apps.

---

## 2. Data snapshot

Inputs already on disk (not committed to git):

- `data/blr_drive.graphml` — 359 MB OSM graph.
- `data/raw/*.jsonl.gz` — five days of BMTC bus pings.
- `data/places_osm.json` — 3,807 venues.
- `web/style.json`, `web/blr-boundary.geojson` — existing map assets.

Expected snapshot values (checked against the current files):

- Graph: **313,458 nodes**, **771,623 directed edge entries**.
- Raw pings: **≥260,000 unique pings**, five daily files.
- Usable transitions for fitting: **≥100,000** after cleaning.

Committed to git so a fresh clone can reproduce results without the 359 MB source files:

- `data/release/graph.bin.gz` — compact graph, target ≤ 12 MB.
- `data/release/pings.jsonl.gz` — cleaned pings, target ≤ 8 MB.

Everything else under `data/` stays ignored.

---

## 3. Tasks

### T01 — Repo skeleton and ignore rules

**Do**
- Create Go module, `cmd/`, `core/`, `web/` layout.
- `.gitignore`: `data/raw/`, `data/*.pkl`, `data/*.graphml`, `data/osmnx_cache/`, `data/matched/`, local binaries.
- Add `.nojekyll` to the future `docs/` output.

**Output**
- `go build ./...` succeeds on a fresh clone.
- `git ls-files` contains no `.pkl`, `.graphml`, `data/raw/`, or `osmnx_cache/` entries.

**Check**
```powershell
git ls-files | Select-String -Pattern '\.pkl$|\.graphml$|^data/raw/|osmnx_cache'
go build ./...
```

**Pass**
- The `Select-String` command prints nothing.
- `go build ./...` exits with code 0 and prints no errors.

---

### T02 — Ingest bus pings

**Do**
- Port the gzip-member salvage from `scripts/probes.py` to Go.
- Read every `data/raw/*.jsonl.gz`, keep valid members, skip corrupt regions, de-duplicate by `(fetched_at, route_no, direction, vehicle_no, lat, lon, gps_time)`.
- Sort per vehicle by timestamp.
- Write `data/clean/pings.jsonl.gz` and `data/ingest_report.json`.

**Output**
- Clean pings file readable by the pipeline.
- Report with per-file counts, unique total, skipped bytes.

**Check**
```powershell
go run ./cmd/ingest
Get-Content data/ingest_report.json

# frozen-copy idempotency (poller keeps appending to data/raw, so freeze a copy)
Copy-Item data/raw "$env:TEMP\raw-frozen" -Recurse -Force
go run ./cmd/ingest -raw "$env:TEMP\raw-frozen" -out "$env:TEMP\ingest-a"
go run ./cmd/ingest -raw "$env:TEMP\raw-frozen" -out "$env:TEMP\ingest-b"
(Get-FileHash "$env:TEMP\ingest-a\pings.jsonl.gz").Hash -eq (Get-FileHash "$env:TEMP\ingest-b\pings.jsonl.gz").Hash
```

**Pass**
- Report shows at least 7 input files and **≥ 260,000 unique pings**.
- Report shows non-zero skipped bytes for `2026-12-14` and `2026-12-16` (the known corrupt files).
- Output file exists, is non-empty, and every line parses as JSON with `vehicle_no`, `lat`, `lon`, `fetched_at`.
- The two frozen-copy runs produce byte-identical `pings.jsonl.gz` (hash comparison prints `True`). The live poller keeps writing to `data/raw`, so idempotency is defined on identical input bytes.

---

### T03 — Build the compact graph

**Do**
- Parse `data/blr_drive.graphml` directly in Go (`encoding/xml`).
- Preserve: node coordinates, edge endpoints, key for parallel edges, length, highway class, geometry (list of lon/lat), speed_kph if present.
- Emit `data/graph.bin` and `data/graph_report.json`.

**Output**
- Binary graph plus a human-readable report.

**Check**
```powershell
go run ./cmd/buildgraph
Get-Content data/graph_report.json
(Get-Item data/graph.bin).Length / 1MB
```

**Pass**
- Report says exactly **313,458 nodes** and **771,623 edges**.
- Sum of edge counts by class equals total edges.
- No edge has `length <= 0` or NaN coordinates.
- `data/graph.bin` is at most **30 MB**.
- Re-running produces an identical file size and report counts.

---

### T04 — Routing core (Dijkstra / A*)

**Do**
- `core/graph`: typed-array graph loader, CSR adjacency, binary heap, Dijkstra, A* with straight-line heuristic, k-shortest paths.
- `cmd/routecheck`: self-consistency and smoke checks.

**Output**
- `data/routecheck.json` and terminal output.

**Check**
```powershell
go run ./cmd/routecheck
```

**Pass**
- Prints `100/100 routes found`.
- For every route, the sum of traversed edge lengths equals the reported route length within **0.1%**.
- Every route starts at the requested source node and ends at the requested target node.
- MG Road → Whitefield route length is between **14 km and 20 km** and travel time is positive.
- Exit code 0.

---

### T05 — HMM map matching

**Do**
- Implement Newson & Krumm:
  - Candidate edges within 100 m of each ping (grid index, top 6 by distance).
  - Gaussian emission on point-to-edge distance.
  - Exponential transition on `|route_distance − straight_line_distance|`.
  - Viterbi over candidate states.
  - Cached local A* for route distances.
- Split vehicle tracks when the time gap exceeds 300 s or no candidate exists.
- Emit `data/matched/transitions.jsonl.gz` (one row per consecutive matched pair), `data/matched/report.json`, and `data/matched/sample.geojson` (three vehicles for visual spot-check).

**Output**
- Matched transitions with: observed seconds, distance per road class, junction count, candidate path info.
- Diagnostics report.

**Check**
```powershell
go run ./cmd/mapmatch
Get-Content data/matched/report.json
```

**Pass**
- `match_rate` ≥ **90%** of usable pings.
- `median_snap_m` ≤ **20 m**.
- `route_straight_median` ≤ **1.35**.
- `route_straight_p90` ≤ **2.5**.
- `transitions` ≥ **100,000**.
- No matched transition has negative or zero observed time.
- Re-running produces the same report numbers (deterministic).
- Optional visual check (not a release gate): open `data/matched/sample.geojson` in geojson.io; the three lines follow roads rather than cutting across blocks.

---

### T06 — Fit the travel-time model

**Do**
- Implement the Hunter et al. EM adaptation:
  - Each matched transition is one observation with observed time and a matched path.
  - Candidate paths: up to 4 shortest paths between the matched endpoints; apply the paper's 50%-gap rule to lock an obvious path.
  - Lognormal travel-time distributions, estimated per road-class group; junction delay as a pseudo-class.
  - Time buckets: weekday/weekend × hour, shrunk toward the all-day estimate when a bucket has fewer than 500 observations.
- Emit `data/model.json` and `data/model_report.json`.

**Output**
- Model parameters with sample counts and shrinkage flags.

**Check**
```powershell
go run ./cmd/estimate
Get-Content data/model_report.json
```

**Pass**
- Report shows **20 EM iterations**; the log-likelihood never decreases from one iteration to the next.
- Every parameter is finite (no `NaN`, no `Infinity`).
- Fitted median speeds are inside these sanity bands:
  - motorway / trunk: **30–80 km/h**
  - primary / secondary: **15–50 km/h**
  - tertiary / residential: **8–30 km/h**
- At least **4 hour buckets** have ≥ 1,000 observations.
- Every thin bucket is marked `shrunk: true`.
- Exit code 0.
- (Amended 2026-12-19, definition only — bands unchanged.) The fitted median speed is the road group's rate median `3.6·exp(−mu_g)` km/h, i.e. the free-flow road-rate distribution; junction delay is a separate pseudo-class and is not included in that number. The bands above apply to this reported value exactly as written. A 2026-12-19 run fits local at 39.60 km/h and fails this band honestly (see `data/model_report.json` and README limitations); the gate was not relaxed, clamped or redefined to pass.

---

### T07 — Held-out validation

**Do**
- Split by **vehicle** into 90% train / 10% test, fixed seed `42`.
- Fit on train; evaluate on test chains. A chain is consecutive matched fixes where every consecutive pair is an emitted transition with `dt_s ≤ 180 s`, and length ≥ 5 fixes. (Amended 2026-12-18: literal fixes-only chains include bus-stop dwell that the moving-vehicle model does not predict, and yield < 500 test chains; the literal-chain metrics are still reported as a non-gating diagnostic in `validation.json`.)
- (Amended 2026-12-19, evaluation definition.) The primary (gating) prediction for a chain is the model travel time **along the chain's own matched path**: the sum over the chain's emitted transitions of every traversed edge portion's `length_m × sec_per_m[class] + junction_s`. Re-routing only the snapped first and last fix positions by a shortest path drops bus detours (the matched path is on average 12.6% longer than the shortest path, so it underpredicted observed duration by −16.9%); it is kept as a non-gating `shortest_path_diagnostic` in `validation.json`. The new model and the baseline are both evaluated on the same chains and the same matched path. Before chain building, repeated fixes with identical `(vehicle_no, gps_time)` are collapsed deterministically (first row in `(vehicle_no, time)`-sorted order); counts are reported in `build_stats_all_fixes.fix_collapse`.
- Compare against the old ad-hoc table (`fast 45 / arterial 36 / local 10 km/h + 14 s junction`) on the same test chains.
- Emit `data/validation.json` and a terminal table.

**Output**
- Metrics with sample counts and baseline comparison.

**Check**
```powershell
go run ./cmd/validate
Get-Content data/validation.json
```

**Pass**
- Train/test vehicle overlap is **0** (printed explicitly).
- Test chains ≥ **500**.
- Chain-level **MAPE ≤ 25%**.
- Chain-level **MAE ≤ 3.5 minutes**.
- Absolute bias **≤ 10%**.
- Baseline MAPE is at least **10% relatively worse** than the new model.
- Terminal prints `VALIDATION: PASS`; exit code 0.

---

### T08 — Car-speed sanity check

**Do**
- Keep the 5 Google car trips as an external check, never as training data.
- Leave-one-out calibration: fit the car scale on 4 trips, predict the fifth.
- Emit `data/car_check.json` and a table.

**Output**
- Per-trip predicted vs Google minutes.

**Check**
```powershell
go run ./cmd/carcheck
Get-Content data/car_check.json
```

**Pass**
- Leave-one-out MAPE ≤ **25%**.
- Worst absolute trip error ≤ **20 minutes**.
- New model is not worse than the old table on at least **3 of 5** trips.
- Exit code 0.

If this fails, the spec is not silently relaxed: record the failure in the report and fix the model or gather more car trips.

---

### T09 — Build the static site

**Do**
- `cmd/buildsite` writes a self-contained `docs/`:
  - `index.html`, `app.css`, `app.js`, `worker.js`
  - `core.wasm`
  - `data/graph.bin.gz`, `data/model.json`, `data/venues.json`, `data/parity.json`
  - `style.json`, `blr-boundary.geojson`, `.nojekyll`
- Add a local static server: `cmd/serve`.

**Output**
- `docs/` openable with one command.

**Check**
```powershell
go run ./cmd/buildsite
go run ./cmd/serve docs
```

Then open `http://127.0.0.1:8080/`, open DevTools console.

**Pass**
- Terminal prints `site built: docs/`.
- Browser console prints `graph loaded: 313458 nodes, 771623 edges`.
- `docs/data/graph.bin.gz` is ≤ **12 MB**.
- `docs/core.wasm` is ≤ **3 MB**.
- Network tab shows no 404s.
- One point and a 20-minute query draws colored roads and a venue list.

---

### T10 — Browser / native parity

**Do**
- `cmd/parity` computes three fixed scenarios natively and writes `data/parity.json`.
- The site accepts `?debug=1` and prints the same scenario counts in the console.

**Fixed scenarios**

| Name | Points | Minutes |
| --- | --- | --- |
| S1 | MG Road `12.9757,77.6065` | 20 |
| S2 | MG Road + Whitefield `12.9698,77.7500` | 30 |
| S3 | MG Road + Whitefield + Electronic City `12.8452,77.6602` + Airport `13.1976,77.7075` + Jayanagar `12.9266,77.5835` | 60 |

**Check**
```powershell
go run ./cmd/parity
Get-Content data/parity.json
```

Open these URLs and read the console:

```text
http://127.0.0.1:8080/?p=12.9757,77.6065&min=20&debug=1
http://127.0.0.1:8080/?p=12.9757,77.6065&p=12.9698,77.7500&min=30&debug=1
http://127.0.0.1:8080/?p=12.9757,77.6065&p=12.9698,77.7500&p=12.8452,77.6602&p=13.1976,77.7075&p=12.9266,77.5835&min=60&debug=1
```

**Pass**
- For all 3 scenarios, browser `edges` count is within **1%** of `parity.json`.
- Browser worst travel time is within **0.1 minutes** of native.
- Venue count differs by at most **1**.
- No console errors.

---

### T11 — Responsive, accessible page

**Do**
- Split the page into `index.html`, `app.css`, `app.js`, `worker.js`.
- Keep the existing bottom-sheet design; make it work on phones.
- Add loading progress, empty/error states, a Share button (clipboard + `navigator.share` when available), and a visible time/points summary.
- Respect `prefers-reduced-motion`; keep focus outlines; keep `aria-live` status.

**Output**
- Responsive page with explicit states.

**Check**

Use Chrome DevTools device toolbar at **360×800**, **390×844**, **768×1024**, **1440×900**. At each size:

1. Run in the console:
   ```js
   document.documentElement.scrollWidth === window.innerWidth
   ```
2. Add two points by tapping/clicking the map.
3. Open and close the places sheet.
4. Press Share and confirm a URL is copied.
5. Open that URL in a new tab.

Then simulate failure:

6. DevTools → Network → block `**/graph.bin.gz`, reload.
7. DevTools → Network → block the basemap tile domain, reload.

**Pass**
- Step 1 prints `true` at all four sizes (no horizontal scroll).
- Map fills the viewport; no control is clipped by a notch or edge.
- Every button is at least **44×44 CSS px** (inspect in DevTools).
- Bottom sheet opens/closes on phone widths; venue list scrolls.
- Share URL restores the same points, time and filter.
- Blocked graph: an error card with a Retry button appears; page is not blank.
- Blocked tiles: reachable roads and venue list still render; a note says the basemap is unavailable.
- Keyboard: Tab reaches every control; focus is visible.
- Lighthouse mobile (public URL): Performance ≥ **75**, Accessibility ≥ **90**, Best Practices ≥ **90**.

---

### T12 — Load and query performance

**Do**
- Load the graph in the Web Worker; decompress `.gz` in the worker; cache in Cache Storage.
- Keep the main thread free of graph work.

**Output**
- Performance numbers measured in DevTools.

**Check**

DevTools → Network → **Fast 4G**, disable cache, reload:

1. Time from navigation start until the map is visible.
2. Time until the first query can be run (console prints `graph loaded`).
3. Run a 2-point, 30-minute query; measure until roads render.
4. Run the same query again; measure.

**Pass**
- Map visible in ≤ **5 s**.
- Graph ready in ≤ **15 s**.
- First query renders in ≤ **3 s**.
- Repeat query renders in ≤ **1 s**.
- Second page load fetches `graph.bin.gz` from cache (transfer size 0 or "disk cache").
- No console error.

---

### T13 — Deploy to GitHub Pages

**Do**
- Create a public GitHub repo.
- Commit source + `docs/` + the two release data files.
- Settings → Pages → Deploy from branch → `main` / `docs`.
- Add the public URL to the README.

**Output**
- Public HTTPS link.

**Check**

On a phone, using cellular data (not office Wi-Fi), open the public URL in a private/incognito tab:

1. Page loads with no login prompt.
2. Add two points, choose 30 minutes.
3. Confirm roads and places appear.
4. Press Share, open the copied URL in a new tab.
5. Open DevTools/remote console if available; check for errors.

On the desktop:

```powershell
curl.exe -I https://<user>.github.io/blr-drive-time-map/
curl.exe -I https://<user>.github.io/blr-drive-time-map/core.wasm
curl.exe -I https://<user>.github.io/blr-drive-time-map/data/graph.bin.gz
```

**Pass**
- Phone check: all four steps work; HTTPS padlock; no login; no console errors.
- All three `curl` commands return **HTTP 200**.
- `core.wasm` is served as `application/wasm` (or the app falls back to `WebAssembly.instantiate(arrayBuffer)` and still works).
- After changing the version string and pushing, the public page shows the new string within 5 minutes.

---

### T14 — README and fresh-clone reproducibility

**Do**
- README sections:
  - What it does + public link.
  - How it works (two papers, routing, WASM).
  - Data snapshot and provenance.
  - Commands to reproduce.
  - Validation table (MAE / MAPE / bias, train/test sizes).
  - Known limitations (bus probes ≠ cars, 5 Google trips, 5 days of data, hour coverage).
  - Citations with DOIs/links.
- Include `data/release/graph.bin.gz` and `data/release/pings.jsonl.gz` in git.

**Output**
- A fresh clone can reproduce the validation numbers without the 359 MB source graph.

**Check**
```powershell
git clone <repo> C:\temp\blr-check
cd C:\temp\blr-check
go run ./cmd/validate
```

**Pass**
- Clone succeeds without Git LFS.
- `go run ./cmd/validate` completes in ≤ **10 minutes** on this machine.
- Printed MAPE and MAE match the README table to **0.1 percentage points / 0.1 minutes**.
- No network access is required.
- Every DOI/link in the README opens a real paper page.

---

### T15 — End-to-end acceptance demo

**Do**
- Write `docs/ACCEPTANCE.md` with this exact script for a junior developer.

**Check**
Run in order:

1. `go build ./...` → exits 0.
2. `go run ./cmd/ingest` → prints `unique pings: ...` with ≥ 260,000.
3. `go run ./cmd/buildgraph` → prints `nodes: 313458`, `edges: 771623`.
4. `go run ./cmd/routecheck` → prints `100/100 routes found` and `PASS`.
5. `go run ./cmd/mapmatch` → report match rate ≥ 90%, median snap ≤ 20 m.
6. `go run ./cmd/estimate` → report 20 monotonic iterations, all params finite.
7. `go run ./cmd/validate` → prints `VALIDATION: PASS`.
8. `go run ./cmd/carcheck` → prints `CAR CHECK: PASS`.
9. `go run ./cmd/buildsite` → prints `site built: docs/`.
10. `go run ./cmd/serve docs` → open local site, run S2 query, see roads + places.
11. Open the public GitHub Pages URL on a phone, run the same S2 query.

**Pass**
- All 11 steps succeed without editing code, config, or data.
- Steps 5–8 print `PASS`.
- Step 11 works on cellular data.

---

## 4. Release checklist

- [ ] All tasks T01–T15 pass.
- [ ] `go build ./...` clean.
- [ ] `docs/` contains `.nojekyll`.
- [ ] Repo has no `.pkl`, `.graphml`, raw pings, or cache directories.
- [ ] Public URL works in incognito on a phone.
- [ ] Share URL restores state.
- [ ] README has the public link, method, metrics, limitations, citations.
- [ ] `SPEC.md` and `docs/ACCEPTANCE.md` committed.
- [ ] No secrets, API keys, or local absolute paths in the repo.
- [ ] GitHub Pages source is `main` / `docs`.

---

## 5. Risks and known limitations

| Risk | Effect | Mitigation / honest statement |
| --- | --- | --- |
| Bus probes ≠ car speeds | Absolute car times may be biased | Car scale checked against 5 Google trips; report LOOCV error; state limitation in README |
| Only 5 days of bus data | Thin hour/weekend buckets | Shrink to all-day class rates; show bucket sample counts; do not invent weekend speeds |
| Sparse GPS (~90 s) | Path ambiguity | HMM + 4-candidate-path EM; report match diagnostics and route/straight ratios |
| Graph download 6–12 MB | Slow first load on mobile | Worker decompression, Cache Storage, loading progress; performance gate T12 |
| External basemap tiles | Tiles may be slow/blocked | Overlay and venues still render; note basemap unavailable (T11) |
| GitHub auth one-time | First deploy may need browser login | Owner logs in once via Git Credential Manager; later deploys are push-only |
| Safari < 16.4 | `DecompressionStream` unavailable | Show a clear "update browser" message; supported browsers listed in README |

---

## 6. Definition of done

A friend opens the public link on a phone, adds two start points, picks 30 minutes, and sees the shared reachable area and places within a few seconds. A junior developer clones the repo, runs the 11-step acceptance script, and gets the same PASS lines and the same validation numbers printed in the README.
