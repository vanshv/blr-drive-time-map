# Acceptance script — 11 steps

This is the SPEC T15 end-to-end acceptance demo, in order, for Windows PowerShell. Run every command from the repository root (your clone or working copy).

It takes about 10–12 minutes; steps 6 and 7 are most of it. You do not need to edit any code, config or data. Steps 1–9 need no network access. Step 10 serves the page locally, but the browser loads MapLibre GL JS/CSS, fonts and basemap tiles from the internet; offline, the page shows a map-start error card. Step 11 uses a phone.

**Snapshot: 2026-12-18.** All expected numbers below are for that frozen snapshot. The expected lines come from actual runs on this snapshot: steps 1, 3–5, 7 and 9 pass as written; step 2 passes on the frozen snapshot or after the restore command in its live-poller note; step 10 passes with internet access; step 11 is the final cellular phone check, left for a human (the same flow passed headless Chrome against the local server).

> **Two steps fail honestly and are expected to fail.**
>
> - Step 6, `go run ./cmd/estimate`: prints its report and exits **1** with `ESTIMATE: FAIL` because the local road group's free-flow median speed is 39.601 km/h against a band of 8–30 km/h. Every other estimate check passes.
> - Step 8, `go run ./cmd/carcheck`: exits **1** with `CAR CHECK: FAIL` (LOOCV MAPE 42.356% against a gate of ≤ 25%, worst trip error 30.947 min against ≤ 20 min, new model not worse than the old table on 2/5 trips against ≥ 3/5).
>
> The gates were not relaxed, clamped or tuned to pass. Both failures are recorded in the README's "Honest failures" section, `data/model_report.json` and `data/car_check.json`. Steps 6 and 8 succeed as acceptance steps when their output shows those recorded failures and the JSON files are written.

| Step | Command | Expected result |
| --- | --- | --- |
| 1 | `go build ./...` | exit 0, no output |
| 2 | `go run ./cmd/ingest` | `unique=298588` (≥ 260,000) — see the live-poller note |
| 3 | `go run ./cmd/buildgraph` | `nodes: 313458`, `edges: 771623` |
| 4 | `go run ./cmd/routecheck` | `100/100 routes found`, `PASS` |
| 5 | `go run ./cmd/mapmatch` | match rate 98.13%, median snap 4.486 m, `PASS` |
| 6 | `go run ./cmd/estimate` | 20 monotone iterations, all finite, 13 buckets; exit 1, `ESTIMATE: FAIL` (honest) |
| 7 | `go run ./cmd/validate` | `VALIDATION: PASS`, MAPE 24.728%, MAE 2.9357 min, bias +3.963% |
| 8 | `go run ./cmd/carcheck` | exit 1, `CAR CHECK: FAIL` (honest): LOOCV MAPE 42.356%, worst 30.947 min, 2/5 |
| 9 | `go run ./cmd/buildsite` | `site built: docs/` |
| 10 | `go run ./cmd/serve -addr 127.0.0.1:8080 docs` + S2 URL | 395 road edges, 10 venues |
| 11 | Public URL on a phone | 395 road edges, 10 venues |

---

## Step 1 — Build everything

```powershell
go build ./...
$LASTEXITCODE
```

Expected: `go build ./...` prints nothing and exits 0. `$LASTEXITCODE` prints `0`.

---

## Step 2 — Ingest bus pings

```powershell
go run ./cmd/ingest
```

Expected on the frozen 2026-12-18 snapshot (this is the run that produced `data/clean/pings.jsonl.gz` and the committed `data/release/pings.jsonl.gz`; `elapsed` varies):

```text
2026-12-11.jsonl.gz    members=120 rows=  36568 unique=  36568 skipped_bytes=     0 2026-12-11T16:31:52+05:30 .. 2026-12-11T21:15:45+05:30
2026-12-13.jsonl.gz    members=  5 rows=    595 unique=    595 skipped_bytes=     0 2026-12-13T22:15:39+05:30 .. 2026-12-13T22:22:25+05:30
2026-12-14.jsonl.gz    members= 88 rows=  17185 unique=  15388 skipped_bytes=    84 2026-12-14T11:59:27+05:30 .. 2026-12-14T12:38:02+05:30
2026-12-15.jsonl.gz    members=755 rows= 202209 unique= 194242 skipped_bytes=     0 2026-12-15T12:38:23+05:30 .. 2026-12-15T22:38:55+05:30
2026-12-16.jsonl.gz    members=147 rows=  26221 unique=  22345 skipped_bytes= 13495 2026-12-16T11:57:38+05:30 .. 2026-12-16T23:59:54+05:30
2026-12-17.jsonl.gz    members= 32 rows=   2069 unique=   2069 skipped_bytes=     0 2026-12-17T23:00:41+05:30 .. 2026-12-17T23:36:07+05:30
2026-12-18.jsonl.gz    members=107 rows=  27381 unique=  27381 skipped_bytes=     0 2026-12-18T10:33:42+05:30 .. 2026-12-18T21:45:37+05:30
files=7 rows=312228 unique=298588 vehicles=981 elapsed=3.4s
wrote data\clean\pings.jsonl.gz
wrote data\ingest_report.json
```

Pass: exit 0; the summary line contains `unique=298588` (298,588 unique pings, ≥ 260,000); the known corrupt files show non-zero skipped bytes: **84** for 2026-12-14 and **13,495** for 2026-12-16. `Get-Content data\ingest_report.json` shows the same counts.

> **Live-poller note — read before running step 2.** `data/raw/` is not frozen: `scripts/poller.py` keeps appending to it and was not stopped. Since the snapshot it has appended rows to `2026-12-18.jsonl.gz` (so the "7 files" line above no longer reproduces from live `data/raw/`) and added `2026-12-19.jsonl.gz`. Running `go run ./cmd/ingest` today reads every file in `data/raw/` and overwrites `data/clean/pings.jsonl.gz`. At 13:08 IST on 2026-12-19 it printed `files=8 rows=336112 unique=322472 vehicles=1013` (still growing), which passes the ≥ 260,000 gate but is **not** the frozen snapshot. If you run it live, steps 5–7 will then work on the new pings and print different counts. To keep the snapshot numbers in this document, either skip step 2 (the clean file is already on disk) or, after running it, restore the snapshot clean file before step 5:
>
> ```powershell
> Copy-Item data\release\pings.jsonl.gz data\clean\pings.jsonl.gz -Force
> (Get-FileHash data\clean\pings.jsonl.gz).Hash   # 44DC065EB33702BCC43A2BA03E833A6D3DA38AC8BE302D7468DE7E4F503C7481
> ```
>
> For a frozen-copy check of ingest's determinism use `go run ./cmd/ingest -raw <frozen-dir> -out <temp-dir>`; it writes both files to `<temp-dir>` and does not touch `data/`.

---

## Step 3 — Build the compact graph

```powershell
go run ./cmd/buildgraph
```

Expected (`in ...s` varies; about 16–33 s):

```text
nodes: 313458
edges: 771623
classes: 33 raw, 15 normalized
parallel edges: 2847 groups, 5706 entries (2859 extra)
geometry: 258407 edges, 860012 -> 338980 interior points (max 195/edge, epsilon 2.00 m)
graph.bin: 21327211 bytes (20.34 MiB) in 32.786s
report: data\graph_report.json
```

Pass: exit 0; `nodes: 313458` and `edges: 771623`; `data/graph.bin` is 21,327,211 bytes (re-running gives the same size). This step needs the 359 MB `data/blr_drive.graphml`, which is on this machine and is not committed.

---

## Step 4 — Routing self-check

```powershell
go run ./cmd/routecheck
```

Expected (`elapsed` varies):

```text
loaded data/graph.bin: 313458 nodes, 771623 edges, 15 classes
unreachable draws while sampling: 0 (in 100 draw attempts)
100/100 routes found
MG Road -> Whitefield: source node 113359 (OSM 11464483505, snap 168.81 m), target node 224811 (OSM 1104250513, snap 2.44 m)
  length: 17442.440 m (Dijkstra) vs 17442.440 m (A*), abs diff 0.000000000 m, agree=true, 17.442 km, in 14-20 km=true
  travel time @ 10 m/s: 1744.244 s (positive=true)
k-shortest (k=3): found 3, costs=[17442.439549446106 17445.782536506653 17446.50484275818] m, hops=[117 117 120], nondecreasing=true, first==dijkstra=true
known unreachable pair: OSM 249088109 -> OSM 11464483505: dijkstra_found=false astar_found=false kshortest=0 clean_no_path=true
wrote data\routecheck.json
elapsed: 10.907s
PASS
```

Pass: exit 0; prints `100/100 routes found` and `PASS`.

---

## Step 5 — HMM map matching

```powershell
go run ./cmd/mapmatch
```

Expected (`wrote data\matched in ...s` varies; about 8–17 s):

```text
graph: 313458 nodes, 771623 edges; pings: 298588, vehicles: 981
match: with_candidates=293017 no_candidate=5571 matched=293017 fixes=293017 rate=0.981342
snap: median=4.486 m p90=27.775 m
transitions: 142220 dt_le_0=0 route_straight_median=1.002314 route_straight_p90=1.156254
chains: 7144 dropped: no_candidate=5856 gap_gt_300=5874 dt_lt_20=95194 no_route=4 route_lt_60=48458 straight_zero=1
wrote data\matched in 16.653s
PASS
```

Pass: exit 0; prints `PASS`; `data/matched/report.json` shows `match_rate` 0.981342 (98.13% ≥ 90%), `median_snap_m` 4.486 m (≤ 20 m), `route_straight_median` 1.0023 (≤ 1.35), `route_straight_p90` 1.1563 (≤ 2.5), `transitions` 142,220 (≥ 100,000), `transitions_dt_le_0` 0, `time_source: "gps_time"`. If step 2 overwrote `data/clean/pings.jsonl.gz` with live data, restore the snapshot file first (see step 2 note) or the pings line here will not say 298588.

---

## Step 6 — Fit the travel-time model (expected honest failure: exit 1)

```powershell
go run ./cmd/estimate
$LASTEXITCODE
```

Takes about 4–5 minutes. Expected: writes `data/model.json` and `data/model_report.json`, prints `ESTIMATE: FAIL`, and **exits 1**. `$LASTEXITCODE` prints `1`. This is the recorded T06 failure: the local group's free-flow median speed is 39.601 km/h against the 8–30 km/h band. Do not change the band or clamp the speed.

Key output (timings and the 20 per-iteration lines are omitted here; the full list is printed):

```text
estimate: loaded graph (313458 nodes, 771623 edges, 15 classes) and 142220 transitions in ...
estimate: candidate generation + 20 EM iterations + assembly finished in ...

Inputs / data hygiene
  transitions total:          142220
  dropped implied_kph > 90:   460 (0.323%)
  fitting transitions:        141760
  vehicles in fitting:        947

Candidates (up to 4 k-shortest, fixed under initial parameters)
  observations: 141760, mean candidates 3.1788, histogram map[1:36693 2:2974 3:388 4:101705]
  locked: 95454 (to matched 95426, to non-matched 28); latent: 46306
  matched path included in 141760 observations; single-candidate (locked): 36693
  k-shortest verification vs core/graph on 40 pairs (k=4): valid-path matches 151/151, cost-sequence matches 40/40, exact edge-sequence matches 40/40

EM (exactly 20 iterations; LL definition: Fenton-Wilkinson lognormal mixture, locks applied)
  observations 141760; locked observations 95454 (67.33%, 95454 active path slots); latent observations 46306 (32.67%, 179888 active path slots)
  LL sequence (index 0 = initial state, then after each iteration):
    iter  0:    -1484274.140379
    iter  1:     -763293.653670  delta +7.209805e+05  mstep_iters  75 conv true   qlift 6.867e+05  backtracks  0  step 1
    ...
    iter 20:     -758022.294461  delta +1.164153e-10  mstep_iters   1 conv true   qlift 3.842e-09  backtracks 17  step 7.63e-06
  initial LL -1484274.140379 -> final LL -758022.294461; per-observation -5.347223; max decrease 0 (gate <= 1e-09: true); safeguard backtracked iterations 4, total halvings 43; BFGS M-step iterations 326, all converged true, guards 0, line-search failures 0

Grouped all-day parameters (8 scalars; every named class inherits its group's mu/sigma):
  fast     mu -2.144533 sigma 0.467550 sec_per_m 0.130650 kmh 30.737 n_eff 68836.21 classes=[motorway motorway_link trunk trunk_link]
  arterial mu -2.089080 sigma 0.146633 sec_per_m 0.125139 kmh 29.079 n_eff 73298.60 classes=[primary primary_link secondary secondary_link]
  local    mu -2.397912 sigma 0.468938 sec_per_m 0.101473 kmh 39.601 n_eff 68622.83 classes=[busway living_street residential road tertiary tertiary_link unclassified]
```

The numbers that matter are `kmh 39.601` for local, `kmh 30.737` for fast and `kmh 29.079` for arterial. The band check prints:

```text
Group median-speed band check (...)
  fast     median 30.737 km/h in [30, 80]: true (total n=74573; members: motorway=30.74(n=2256), motorway_link=30.74(n=1349), trunk=30.74(n=58050), trunk_link=30.74(n=12918))
  arterial median 29.079 km/h in [15, 50]: true (total n=82964; members: primary=29.08(n=42706), primary_link=29.08(n=3991), secondary=29.08(n=34222), secondary_link=29.08(n=2045))
  local    median 39.601 km/h in [8, 30]: false (total n=99556; members: busway=39.60(n=325), living_street=39.60(n=2379), residential=39.60(n=40521), tertiary=39.60(n=51141), tertiary_link=39.60(n=1474), unclassified=39.60(n=3716))

Hour buckets (IST weekday/weekend x hour)
  total 48; non-empty 15; n>=500 14; n>=1000 13; thin (n<500) 34; thin all shrunk: true; max n 21481
  ... (15 non-empty bucket rows; the other 33 empty buckets are shrunk to all-day) ...
  thin buckets (n<500): 34; all marked shrunk: true

Contract checks
  em_iterations_eq_20: true
  log_likelihood_non_decreasing_within_1e-9: true (max decrease 0)
  all_numbers_finite: true
  group_median_speeds_in_bands: false
  at_least_4_buckets_n_ge_1000: true (13)
  all_buckets_n_lt_500_shrunk: true
  fitting_transitions_ge_100000: true (141760)
  wrote data\model.json (183593 bytes) and data\model_report.json in ...
estimate: total runtime ...
ESTIMATE: FAIL
```

On stderr the command also prints `estimate: one or more T06 contract checks failed` before exiting 1.

Acceptance for step 6: report shows **20 EM iterations**, log-likelihood never decreases (max decrease 0, -1,484,274.14 → -758,022.29), all parameters finite, at least 4 buckets with `n ≥ 1000` (13), every thin bucket `shrunk: true`, junction 7.4909 s with sigmaJ 1.493 — and the one recorded failure `group_median_speeds_in_bands: false` (local 39.601 km/h outside 8–30). `kmh = 3.6·exp(-mu)` is the road group's rate median and excludes junction delay.

---

## Step 7 — Held-out validation (PASS)

```powershell
go run ./cmd/validate
$LASTEXITCODE
```

Takes about 4–5 minutes (measured 3m56.8s with matched files, 5m0.8s on the fresh-clone fallback). Expected: exit 0, `$LASTEXITCODE` prints `0`, final line `VALIDATION: PASS`.

Output on this snapshot (`in ...s` timings vary):

```text
validate: using matched files from data/matched (fixes=293017 transitions=142220); graph=data/release/graph.bin.gz
validate: loaded graph (313458 nodes, 771623 edges, 15 classes), 142220 transitions, 293017 fixes in 3.059s
split: seed=42 vehicles=979 train=881 test=98 overlap=0 (vehicles with fitting transitions: total=947 train=853 test=94)
split: overlap == 0 asserted
train fit: fitting 125549 transitions from 853 train vehicles (dropped 417 teleports of 125966 train transitions)
train fit: candidates + 20 EM iterations finished in 3m51.275s
fixes collapse: raw=293017 unique=222423 repeated_rows_collapsed=70594 duplicate_vehicle_time_groups=43336 (keeping first row in (vehicle_no,time)-sorted order)
chains (deduped fixes): built in 123ms; transition-linked all fixes: 10139 chains (883 vehicles); literal all fixes: 5827 chains (teleport-excluded runs=336)
evaluation: predicted 1180 primary matched-path + 1180 primary shortest-path diagnostic + 615 literal test chains in 2.266s

Train refit summary (fitted on train vehicles only)
  observations: 125549, EM iterations: 20, LL -1298286.838618 -> -671892.556683, max decrease 0, non-decreasing: true
  candidates: mean 3.1687, histogram map[1:32898 2:2660 3:353 4:89638], locked 85155, latent 40394
  train all-day junction_s=7.7291 default_class=residential

Held-out test chains (new model vs old ad-hoc baseline, identical evaluated chains)
  chain set                             test    eval   MAPE %   MAE min   bias %  medAE min  base MAPE %
  primary matched path (gating)         1180    1180   24.728    2.9357   +3.963     2.0042       59.204
  primary shortest re-route (diag)      1180    1180   24.195    3.2777  -16.921     1.8624       37.335
  literal shortest re-route (diag)       615     615   45.747   21.3576  -51.424    11.1671       43.188
  primary matched-path baseline: MAPE 59.204%, MAE 6.9296 min, bias +44.676%, medAE 4.2835 min (baseline relative worse 139.424%)
  primary shortest-path diagnostic (NON-GATING): new MAPE 24.195%, MAE 3.2777 min, bias -16.921%; baseline MAPE 37.335%, MAE 4.3355 min, bias -1.445%
  literal diagnostic (NON-GATING) baseline: MAPE 43.188%, MAE 20.2098 min, bias -45.385%, medAE 9.1047 min
  primary dropped (no route): matched-path new=0 baseline=0; shortest-path new=0 baseline=0 of 1180 test chains; literal dropped: new=0 baseline=0 of 615

T07 gates
  [PASS] train/test vehicle overlap == 0: 0
  [PASS] test transition-linked chains >= 500: 1180 (built 1180, evaluated 1180)
  [PASS] chain-level MAPE <= 25%: 24.7277%
  [PASS] chain-level MAE <= 3.5 min: 2.9357 min
  [PASS] absolute bias <= 10%: +3.9629% (|bias| 3.9629%)
  [PASS] baseline MAPE at least 10% relatively worse: baseline 59.2042% vs new 24.7277% (139.4244% relatively worse)
  [PASS] all numbers finite: true
validate: wrote data\validation.json in 2.268s; total runtime 3m56.799s
VALIDATION: PASS
```

Pass: exit 0; prints `VALIDATION: PASS`; overlap 0; 1,180 test chains; MAPE **24.728%**; MAE **2.9357 min**; bias **+3.963%**; baseline MAPE 59.204% (139.42% relatively worse).

Notes:

- On the first line, `graph=data/release/graph.bin.gz` is used because `data/release/` exists. If it did not and `data/graph.bin` existed, that line would name `data/graph.bin` instead; the numbers do not change.
- On a fresh clone (`data/matched/` absent) the first line is instead `validate: matched files absent in data/matched; fell back to release graph data/release/graph.bin.gz + pings data/release/pings.jsonl.gz matched in memory (fixes=293017 transitions=142220)`; every number below it is the same.
- The primary prediction is the model time along each chain's own matched path; the shortest re-route and literal fixes-only rows are non-gating diagnostics.

---

## Step 8 — Car-speed sanity check (expected honest failure: exit 1)

```powershell
go run ./cmd/carcheck
$LASTEXITCODE
```

Takes under a second. Expected: writes `data/car_check.json`, prints `CAR CHECK: FAIL`, and **exits 1**. `$LASTEXITCODE` prints `1`. This is the recorded T08 failure.

```text
car check: model=data/model.json graph=data/graph.bin (313458 nodes, 771623 edges)
LOOCV: for each held-out trip, 1 multiplicative car scale fitted on the other 4 trips by log-space least squares (geometric mean of Google/model ratios), then applied to the model's all-day shortest-path time
trip                           google    model    scale     pred      err    abs%  old_min  old_abs    old% better
Bookshop -> Phoenix Whitefield     60    33.06   0.9367    30.97   -29.03   48.39    38.36    21.64   36.06 false
Forum -> Infosys E City            42    31.98   1.0156    32.48    -9.52   22.67    37.00     5.00   11.90 false
Orion Mall -> Airport T1           62    80.17   1.1594    92.95   +30.95   49.91    61.35     0.65    1.04 false
Esteem Hebbal -> Prestige TP       61    53.19   1.0506    55.89    -5.11    8.38    52.58     8.42   13.80 true
Jayanagar 4th B -> Manyata TP      35    52.95   1.2058    63.85   +28.85   82.42    66.05    31.05   88.71 true
  columns: google/model/pred/err/old_min/old_abs in minutes; abs% and old% are absolute percentage errors; old table has no car scale

Summary: LOOCV MAPE 42.356% (gate <= 25%); worst abs trip error 30.947 min (gate <= 20 min); new not worse on 2/5 trips (gate >= 3/5); old-table MAPE 30.302%, old worst abs error 31.047 min; full-fit car scale (informational) 1.0692
  [FAIL] leave-one-out MAPE <= 25%: 42.3558%
  [FAIL] worst absolute trip error <= 20 min: 30.9467 min
  [FAIL] new model not worse than old table on >= 3 of 5 trips: 2/5
  [PASS] all numbers finite: true
carcheck: wrote data\car_check.json; total runtime ...
CAR CHECK: FAIL
```

On stderr the command also prints `carcheck: one or more T08 gates failed` before exiting 1. Signed per-trip LOOCV errors in minutes: Bookshop -29.03, Forum -9.52, Orion +30.95, Esteem -5.11, Jayanagar +28.85 (rounded: -29.0, -9.5, +31.0, -5.1, +28.9). Acceptance for step 8: the report shows those recorded failures honestly; the gates were not relaxed.

---

## Step 9 — Build the static site

```powershell
go run ./cmd/buildsite
```

Takes about 45 s. Expected: exit 0, final line `site built: docs/`.

```text
core.wasm: 2919286 bytes (2.78 MiB, limit 3 MB) built in ...
graph.bin.gz: 9599718 bytes (9.16 MiB, limit 12 MB), graphVersion 2a0692622bb4, 313458 nodes, 771623 edges
venues.json: 3807 venues, 483799 bytes (snapped in ...)
model.json: 114412 bytes; parity.json: 861 bytes (S1-S3 in ...)
  S1: edges=20615 features=20615 worst_min=20.00 places=1168 snap_m=168.8
  S2: edges=395 features=395 worst_min=30.00 places=10 snap_m=168.8
  S3: edges=0 features=0 worst_min=0.00 places=0 snap_m=168.8
build time: ...
site built: docs/
```

Pass: exit 0; prints `site built: docs/`; `docs/data/graph.bin.gz` is 9,599,718 bytes (≤ 12 MB); `docs/core.wasm` is 2,919,286 bytes (≤ 3 MB); S2 is non-empty. `buildsite` preserves non-generated files in `docs/` (this `ACCEPTANCE.md`, the README docs, `diagrams/`, and the `explainer.html` redirect).

---

## Step 10 — Serve locally and run the S2 query

Start the server (put the `-addr` flag before the directory):

```powershell
go run ./cmd/serve -addr 127.0.0.1:8080 docs
```

Expected terminal line (timestamp varies):

```text
2026/12/19 13:10:00 serving docs on http://127.0.0.1:8080/
```

Leave it running. In Chrome or Edge open the S2 query for MG Road + Whitefield, 30 minutes, with debug logging on:

```text
http://127.0.0.1:8080/?p=12.9757,77.6065&p=12.9698,77.7500&min=30&debug=1
```

Expected on the page and in DevTools (F12) → Console:

- The map loads and prints `graph loaded: 313458 nodes, 771623 edges` (the `graph loaded` line needs `&debug=1`).
- The query draws **395 road edges** and lists **10 venues**. The console prints `query meta: 395 edges, 10 places, worst 30.00 min` (also gated by `&debug=1`; `debugLog` is a no-op without it).
- Network tab: MapLibre GL JS/CSS (`unpkg.com`), web fonts and OpenFreeMap basemap tiles load from the internet, so this step needs network access. All local requests return 200 (no 404s); if tiles are blocked, roads and venues still draw with a note.
- The terminal logs each request, for example `GET / -> 200 (10020 bytes)`, `GET /core.wasm -> 200 (2919286 bytes)`, `GET /data/graph.bin.gz -> 200 (9599718 bytes)`.

Pass: roads and the venue list appear; counts match S2 in `data/parity.json` (395 edges, 10 places, worst 30.00 min). Stop the server with `Ctrl+C`.

Note: the 5-point 60-minute scenario S3 (`?p=12.9757,77.6065&p=12.9698,77.7500&p=12.8452,77.6602&p=13.1976,77.7075&p=12.9266,77.5835&min=60`) correctly shows 0 edges and 0 places because the five points have no shared reachable set within 60 minutes. That is not an error.

---

## Step 11 — Public site on a phone

On a phone using **cellular data** (not office Wi-Fi), open a private/incognito tab:

```text
https://vanshv.github.io/blr-drive-time-map-site/?p=12.9757,77.6065&p=12.9698,77.7500&min=30
```

Expected:

- The page loads over HTTPS with no login prompt.
- The map draws the same **395 road edges** and **10 venues** (S2: MG Road + Whitefield, 30 minutes).
- Press **Share**; a URL with the same points and 30 minutes is copied; opening it in a new tab restores the same state.
- No console errors (use remote DevTools if available).

The public site is published from the separate public repository `vanshv/blr-drive-time-map-site` (contents of `docs/` at its root); the site files are the same ones step 9 builds locally. The full flow was verified in headless Chrome against the local server; the final cellular phone check is still pending for a human and is the only step not yet confirmed end-to-end.

---

## Fresh-clone shortcut (no local data)

A fresh clone has only the committed release files: `data/release/graph.bin.gz` (9,599,718 B) and `data/release/pings.jsonl.gz` (4,755,486 B). Since `data/matched/` is absent, `go run ./cmd/validate` automatically falls back to matching the release pings in memory with the release graph. It needs Go 1.26.12 and no network.

```powershell
git clone <repo> C:\temp\blr-check
cd C:\temp\blr-check
go run ./cmd/validate
```

Expected (about 4–5 minutes; fresh-clone run on 2026-12-19: 4m6s wall, 4m3s internal; earlier fallback run 5m0.8s):

```text
validate: matched files absent in data/matched; fell back to release graph data/release/graph.bin.gz + pings data/release/pings.jsonl.gz matched in memory (fixes=293017 transitions=142220)
validate: loaded graph (313458 nodes, 771623 edges, 15 classes), 142220 transitions, 293017 fixes in ...
split: seed=42 vehicles=979 train=881 test=98 overlap=0 (vehicles with fitting transitions: total=947 train=853 test=94)
split: overlap == 0 asserted
train fit: fitting 125549 transitions from 853 train vehicles (dropped 417 teleports of 125966 train transitions)
train fit: candidates + 20 EM iterations finished in ...
fixes collapse: raw=293017 unique=222423 repeated_rows_collapsed=70594 duplicate_vehicle_time_groups=43336 (keeping first row in (vehicle_no,time)-sorted order)
chains (deduped fixes): built in ...; transition-linked all fixes: 10139 chains (883 vehicles); literal all fixes: 5827 chains (teleport-excluded runs=336)
evaluation: predicted 1180 primary matched-path + 1180 primary shortest-path diagnostic + 615 literal test chains in ...
  ... (same train summary, held-out table and gates as step 7) ...
validate: wrote data\validation.json in ...; total runtime ...
VALIDATION: PASS
```

Pass: exit 0; `VALIDATION: PASS`; MAPE **24.728%**, MAE **2.9357 min**, bias **+3.963%** — the same values as the README table within 0.1. The written `data/validation.json` matches an in-tree run except for the `input` block.

Other commands that work on a fresh clone with no extra local data: `go build ./...`, `go run ./cmd/serve -addr 127.0.0.1:8080 docs` (serves the committed `docs/` build) and `node scripts/wasm-smoke.cjs` (runs the committed `docs/core.wasm` against `docs/data/`). `go run ./cmd/routecheck`, `go run ./cmd/parity` and `go run ./cmd/buildsite` need local generated files that are not committed (`data/graph.bin`, `data/model.json`, `data/places_osm.json`); run steps 3, 6 and 9 first on the snapshot machine.
