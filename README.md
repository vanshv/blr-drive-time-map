# blr-drive-time-map

Which roads and places can one person — or a group of up to five — reach within N minutes of driving in Bengaluru?

**Live site:** <https://vanshv.github.io/blr-drive-time-map/>

**How it works:** [Overview](docs/README.md) · [Map matching](docs/map-matching/README.md) · [Travel-time model](docs/travel-time-model/README.md) · [Validation](docs/validation/README.md) · [Queries and the browser](docs/browser/README.md) · [Acceptance script](docs/ACCEPTANCE.md)

> **Transparency note:** This is mostly an AI-driven project, built mainly to test specific skills and workflows and try out ideas from Anthropic developer blogs. Treat it as an experiment, not a production transit service. Results, including the two failed gates, are reported as run.

> **Status:** Held-out validation passes (`VALIDATION: PASS`). Two gates fail honestly and are left failing: the model-fit speed band (`ESTIMATE: FAIL`, local group 39.601 km/h against an 8–30 km/h band) and the car-speed check (`CAR CHECK: FAIL`, LOOCV MAPE 42.356%). Gates were not relaxed, clamped or tuned. See [Honest failures](docs/validation/README.md#honest-failures).

The site is published from this repository by GitHub Pages (`main` → `/docs`): <https://vanshv.github.io/blr-drive-time-map/>. `docs/` is the built static site; `scripts/deploy-site.ps1` rebuilds it, commits any changes on `main` and pushes.

This is a static Go + WebAssembly site built from bus GPS probes and OpenStreetMap. Map matching follows Newson & Krumm (2009); the travel-time model is an adaptation of Hunter, Herring, Abbeel & Bayen (2009). The docs explain the big ideas without assuming you have read either paper. Start with [How it works](docs/README.md).

![The five stages: road graph, map matching, chains and split, travel-time fit, and browser query](docs/diagrams/pipeline.svg)

## Results

Held-out test on 1,180 primary chains from 89 of the 98 test vehicles (never used for fitting; matched-path prediction):

| Metric | New model | Old table | Gate | Result |
| --- | ---: | ---: | --- | --- |
| Chain MAPE | **24.728%** | 59.204% | ≤ 25% | PASS |
| Chain MAE | **2.9357 min** | 6.9296 min | ≤ 3.5 min | PASS |
| Bias | **+3.963%** | +44.676% | abs ≤ 10% | PASS |
| Median absolute error | 2.0042 min | 4.2835 min | — | — |
| Total observed vs predicted | 15,592.38 vs 16,210.30 min | 15,592.38 vs 22,558.43 min | — | — |

`VALIDATION: PASS` (exit 0). The old table is fast 45 / arterial 36 / local 10 km/h + 14 s per traversed edge portion; it is 139.42% relatively worse on MAPE. All seven validation gates pass. Full definition, diagnostics and split details are in [docs/validation/README.md](docs/validation/README.md).

## Honest failures

- **`ESTIMATE: FAIL`** (exit 1): fast 30.737 km/h PASS, arterial 29.079 PASS, **local 39.601 km/h FAIL** against the 8–30 band. `kmh = 3.6·exp(-mu)` is the free-flow road-group rate and excludes junction delay (7.4909 s, sigmaJ 1.4931). The EM fit itself is monotone: log-likelihood −1,484,274.14 → −758,022.29 over 20 iterations, max decrease 0, all finite.
- **`CAR CHECK: FAIL`** (exit 1): five Google Maps car trips, external only. LOOCV MAPE **42.356%** (gate ≤ 25%), worst absolute error **30.947 min** (gate ≤ 20), new model no worse than the old table on **2 of 5** trips (gate ≥ 3). Old table MAPE 30.302%, worst 31.047 min; full-fit car scale 1.0692 (informational).
- Details and per-trip numbers: [docs/validation/README.md#honest-failures](docs/validation/README.md#honest-failures).

## How it works, in five lines

1. **Road graph.** OpenStreetMap car network built with OSMnx, normalised to 15 road classes: **313,458 nodes**, **771,623 directed edges**.
2. **Map matching.** Newson–Krumm HMM over candidate edges: 298,588 pings → **293,017 fixes** (98.13%) and **142,220 transitions**. See [docs/map-matching/README.md](docs/map-matching/README.md).
3. **Chains and split.** Duplicate fixes collapsed to 222,423; **10,139 chains** from 883 vehicles. Vehicles split 90/10 with seed 42: 881 train / 98 test, overlap 0, **1,180 test chains**.
4. **Travel-time model.** Hunter et al. EM adapted to 8 grouped lognormal parameters (fast/arterial/local rate distributions plus junction delay), up to 4 candidate paths with the 50% lock rule, Fenton–Wilkinson path likelihood, 20 monotone iterations; 48 weekday/weekend hour buckets with shrinkage to all-day. The site ships the all-day model. See [docs/travel-time-model/README.md](docs/travel-time-model/README.md).
5. **Query.** Dijkstra from each snapped start point with cutoff `minutes × 60`; draw roads and venues in the intersection of every start point's reachable set. Same Go query package runs natively and compiled to WebAssembly in a Web Worker. See [docs/browser/README.md](docs/browser/README.md).

## Reproduce

Requirements: **Go 1.26.12** (standard library only; no third-party Go modules). Node 22 is needed only for `scripts/wasm-smoke.cjs`; PowerShell for `scripts/deploy-site.ps1`. No Python is needed. Run from the repository root.

```powershell
go run ./cmd/ingest       # data/raw/*.jsonl.gz -> data/clean/pings.jsonl.gz + data/ingest_report.json
go run ./cmd/buildgraph   # data/blr_drive.graphml -> data/graph.bin + data/graph_report.json (needs the 359 MB source graph)
go run ./cmd/routecheck   # routing self-checks -> data/routecheck.json, prints 100/100 routes found + PASS
go run ./cmd/mapmatch     # HMM map matching -> data/matched/{transitions,fixes}.jsonl.gz, report.json, sample.geojson
go run ./cmd/estimate     # EM fit -> data/model.json + data/model_report.json (exits 1: ESTIMATE: FAIL on the local speed band)
go run ./cmd/validate     # held-out validation -> data/validation.json (VALIDATION: PASS)
go run ./cmd/carcheck     # 5-trip car check -> data/car_check.json (exits 1: CAR CHECK: FAIL)
go run ./cmd/buildsite    # builds docs/ (core.wasm, gz graph, model, venues, parity), prints site built: docs/
go run ./cmd/parity       # native S1-S3 parity -> data/parity.json, prints PARITY: NATIVE OK
node scripts/wasm-smoke.cjs   # Node smoke test of docs/core.wasm, prints WASM SMOKE PASS
go run ./cmd/serve -addr 127.0.0.1:8080 docs   # local static server
.\scripts\deploy-site.ps1 # rebuilds docs/, commits any changes on main, pushes origin main (Pages serves docs/)
```

Notes:

- **Ingest and the live poller.** `go run ./cmd/ingest` reads everything currently in `data/raw/`. On the frozen 7-file snapshot it prints `files=7 rows=312228 unique=298588 vehicles=981`. The live poller has since appended more data (see [docs/ACCEPTANCE.md](docs/ACCEPTANCE.md)); for a frozen-copy check use `go run ./cmd/ingest -raw <frozen-dir> -out <temp-dir>`.
- **Validate flags.** Defaults are `-matched data/matched -graph data/release/graph.bin.gz -pings data/release/pings.jsonl.gz -out data/validation.json`. When `data/matched/` is absent (fresh clone), it falls back automatically: it gunzips `data/release/graph.bin.gz`, runs the matcher in memory on `data/release/pings.jsonl.gz`, and writes nothing under `data/matched/`. Takes about 5 minutes.
- `go run ./cmd/estimate` and `go run ./cmd/carcheck` exit with code 1 because two gates fail honestly. `data/model.json`, `data/model_report.json` and `data/car_check.json` are still written before the exit.
- `go run ./cmd/buildsite` does not wipe `docs/`; the READMEs, diagrams, `docs/ACCEPTANCE.md` and the `explainer.html` redirect are preserved.
- `scripts/deploy-site.ps1` runs on a clean `main` checkout, rebuilds `docs/`, commits any changed site files, and pushes `origin main`; it needs git credentials. GitHub Pages then publishes `docs/`.

**Fresh-clone check:** clone the repo, `cd` into it, and run `go run ./cmd/validate` with no flags. A fresh clone has `data/release/graph.bin.gz` and `data/release/pings.jsonl.gz` but no `data/matched/`, so validation uses the in-memory fallback. It needs no network and finishes in about 4–5 minutes (fresh-clone run on 2026-12-19: 4m3s internal, 4m6s wall; earlier fallback run: 5m0.8s). It prints `VALIDATION: PASS` with MAPE 24.728%, MAE 2.9357 min and bias +3.963%, matching the table above within 0.1.

The full 11-step acceptance script for this machine is in **[docs/ACCEPTANCE.md](docs/ACCEPTANCE.md)**.

## Data snapshot and provenance

**Snapshot frozen 2026-12-18.** The poller keeps running; it was not touched.

- **Bus pings.** `scripts/poller.py` polled Namma BMTC live bus positions about every 90 s into `data/raw/`. Seven daily files (2026-12-11 to 2026-12-18) were snapshotted at ingest time: **298,588 unique pings** from **981 vehicles** (312,228 rows before de-duplication). Two corrupt files were salvaged member by member: skipped bytes **84** (2026-12-14) and **13,495** (2026-12-16). The clean snapshot is committed at `data/release/pings.jsonl.gz` (**4,755,486 bytes**, SHA-256 `44DC065EB33702BCC43A2BA03E833A6D3DA38AC8BE302D7468DE7E4F503C7481`).
- **Road graph.** The 359 MB `data/blr_drive.graphml` was originally built with OSMnx (Boeing, 2017) from OpenStreetMap's car network and is not committed. `cmd/buildgraph` parses it into a 21,327,211-byte compact binary graph: **313,458 nodes**, **771,623 directed edges**, 33 raw highway classes normalised to 15, zero bad lengths or NaN coordinates, 2,847 parallel-edge groups. `cmd/buildsite` gzips it to `data/release/graph.bin.gz` (identical to `docs/data/graph.bin.gz`): **9,599,718 bytes**, SHA-256 `2A0692622BB4610300B26AF9A8DC5E56ACC2C8AA48534D7CF5DD567A956C8FC0`, `graphVersion 2a0692622bb4`.
- **Venues.** **3,807** named restaurants, bars, pubs and beer gardens in the Bengaluru bounding box, fetched from OpenStreetMap via the Overpass API by `scripts/fetch_places.ts`; snapped copy in `docs/data/venues.json` (483,799 bytes). OpenStreetMap data is © OpenStreetMap contributors, available under the Open Database License ([ODbL](https://opendatacommons.org/licenses/odbl/)); see [openstreetmap.org/copyright](https://www.openstreetmap.org/copyright).
- **Committed release files:** `data/release/graph.bin.gz` and `data/release/pings.jsonl.gz`. Everything else under `data/` is ignored. A fresh clone needs only these two files to reproduce validation.

## Limits

- **Bus probes are not cars.** They include dwell at stops, slower driver behaviour and route detours; a single car scale does not fix that. The five-trip car check fails and the new model is worse than the old table on 3 of them.
- **Sparse time coverage.** Seven daily files cover 11–18 December 2026, with almost all pings on five busy days. Weekday daytime dominates. The model is static (all-day) and has no live traffic, incidents or turn-by-turn navigation.
- **Hour buckets are mostly thin.** Only 15 of 48 weekday/weekend × IST-hour buckets are non-empty; 13 have n ≥ 1,000 and 34 thin buckets are shrunk to all-day. The site uses the all-day model only.
- **Local speed estimate above band.** The local group's free-flow median is 39.601 km/h against an 8–30 km/h band; `cmd/estimate` exits 1.
- **S3 returns nothing by design.** The 5-point, 60-minute scenario shows 0 edges and 0 places: those points share no reach within 60 minutes.
- **Browser dependencies.** MapLibre (unpkg), Google Fonts and OpenFreeMap tiles are external on the map page; if tiles/style are blocked, roads and the venue list still render on a paper fallback. Safari < 16.4 lacks `DecompressionStream`. `cmd/wasm` uses a hand-written JSON parser to stay under the 3 MB limit; host commands validate through `core/model`.
- More detail: [docs/browser/README.md#limits-and-what-this-does-not-claim](docs/browser/README.md#limits-and-what-this-does-not-claim).

## Repository layout

```text
cmd/          Go commands: ingest, buildgraph, routecheck, mapmatch, estimate, validate,
              carcheck, buildsite, parity, serve, wasm
core/         Go packages: ingest, graph, matcher, model, query, venues
web/          Site source: index.html, app.css, app.js, worker.js, style.json, GeoJSON
docs/         Built static site (committed) and docs:
              README.md, map-matching/README.md, travel-time-model/README.md,
              validation/README.md, browser/README.md, diagrams/*.svg, ACCEPTANCE.md,
              explainer.html (redirect to the hosted READMEs), plus generated site files
data/         Local inputs and outputs (gitignored); data/release/ holds the two
              committed snapshot files: graph.bin.gz and pings.jsonl.gz
scripts/      poller.py (live BMTC poller, untouched), fetch_places.ts (OSM Overpass),
              wasm-smoke.cjs (Node wasm smoke test), deploy-site.ps1 (build + publish docs/ from main)
```

## Citations

1. **Newson, P. & Krumm, J. (2009).** "Hidden Markov map matching through noise and sparseness." *Proceedings of the 17th ACM SIGSPATIAL International Conference on Advances in Geographic Information Systems*, 336–343. [doi:10.1145/1653771.1653818](https://doi.org/10.1145/1653771.1653818).
2. **Hunter, T., Herring, R., Abbeel, P. & Bayen, A. (2009).** "Path and travel time inference from GPS probe vehicle data." *NIPS 2009 Workshop on Analyzing Networks and Learning with Graphs*. [PDF](https://snap.stanford.edu/nipsgraphs2009/papers/hunter-paper.pdf).
3. **Fenton, L. F. (1960).** "The sum of log-normal probability distributions in scatter transmission systems." *IRE Transactions on Communications Systems*, 8(1), 57–67. [doi:10.1109/TCOM.1960.1097606](https://doi.org/10.1109/TCOM.1960.1097606).
4. **Dijkstra, E. W. (1959).** "A note on two problems in connexion with graphs." *Numerische Mathematik*, 1(1), 269–271. [doi:10.1007/BF01386390](https://doi.org/10.1007/BF01386390).
5. **Boeing, G. (2017).** "OSMnx: New methods for acquiring, constructing, analyzing, and visualizing complex street networks." *Computers, Environment and Urban Systems*, 65, 126–139. [doi:10.1016/j.compenvurbsys.2017.05.004](https://doi.org/10.1016/j.compenvurbsys.2017.05.004). Used only to build the original graph.

Related work not implemented here (for example graph-neural-network ETA models or commercial routing services) is not used for any number. Full references and data/software credits are in [docs/README.md#references](docs/README.md#references).

## License

GNU Affero General Public License v3.0 (AGPL-3.0). Use, modify and share freely; if you distribute a modified version, or run one as a network service, you must release your source under the same license. See [LICENSE](LICENSE). OpenStreetMap-derived data keeps its own ODbL terms. AGPL does not prohibit AI training.

## What was checked

The end-to-end 11-step acceptance script is [docs/ACCEPTANCE.md](docs/ACCEPTANCE.md). It lists the exact commands, expected output on this snapshot, the two honest failing steps, and the fresh-clone shortcut. Numbers in the READMEs are checked against `data/validation.json`, `data/model_report.json`, `data/car_check.json`, `data/parity.json` and `data/matched/report.json`.
