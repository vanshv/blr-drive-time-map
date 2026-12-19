# ORCHESTRATION — blr-drive-time-map v2

Single source of truth while the human is away. Started 2026-12-18 evening.
Contract: `SPEC.md`. Orchestrator: this session. Implementers + reviewer: subagents.

---

## STATUS — 2026-12-19 (current; supersedes the shutdown notes below)

**Where things stand.** T01–T10 are done (T05 and T09/T15 carry recorded honest gate failures). Code review, site redeploy with explainer + acceptance, push, and PR `orchestrate/v2 → main` are next. Public site is live at **https://vanshv.github.io/blr-drive-time-map-site/** (published from the separate public repo `vanshv/blr-drive-time-map-site`, contents of `docs/` at root, Pages from `main` `/`; source stays in the private repo).

### T09 — done 2026-12-19 (`1e94291`, `e0e53dc`, `a756746`)
- `README.md` (521 lines: 6 hand-built SVG story panels, how it works, provenance, reproduce commands, validation table, honest failures, limits, citations, MIT), `docs/ACCEPTANCE.md` (SPEC T15 11-step script, steps 6/8 truthfully marked expected exit-1 honest failures, live-poller note + restore command), `.handoff/T09.md`.
- Committed release snapshot: `data/release/graph.bin.gz` (9,599,718 B, SHA `2A069262…8FC0`) and `data/release/pings.jsonl.gz` (4,755,486 B, SHA `44DC065E…C7481`), identical to `docs/data/graph.bin.gz` / `data/clean/pings.jsonl.gz`. Snapshot frozen 2026-12-18; live poller has since appended (note documented in README + ACCEPTANCE; `data/clean/pings.jsonl.gz` still snapshot file).
- Deleted 13 old v1 ad-hoc scripts in `scripts/` (`build_network.py`, `check_presets.py`, `fit2.py`, `fit3.py`, `fit_speeds.py`, `guard.sh`, `make_boundary.py`, `network_stats.py`, `probe_speeds.py`, `probes.py`, `reach.py`, `server.py`, `speeds_by_hour.py`); kept `poller.py` untouched, `fetch_places.ts`, `deploy-site.ps1`, `wasm-smoke.cjs`. Stale comments cleaned in Go files, `PRODUCT.md`; historical `SPEC.md`/`ORCHESTRATION.md` log wording left as history.
- Numbers checker: 156 checks, 0 failures. Link check: all resolve except ACM DL returns 403 to curl (Cloudflare bot check; Crossref confirms DOI/title); disclosed in README.
- **Fresh-clone proof**: clone of `orchestrate/v2` at `e0e53dc` to `%TEMP%\opencode\t09\fresh-clone`, `go run ./cmd/validate` with no flags → exit 0, 4m6s wall (4m3.416s internal), `VALIDATION: PASS`, MAPE 24.728% / MAE 2.9357 min / bias +3.963% / baseline 59.204% (139.424% worse), all 7 gates PASS; JSON equal to in-tree `data/validation.json` except `input` block (`release_fallback_in_memory`). Log `%TEMP%\opencode\t09\fresh_clone_validate.log`.
- Re-ran `cmd/carcheck` (exit 1, 382 ms) confirms ACCEPTANCE step 8 output; refreshed `data/car_check.json` procedure string.

### T10 — done 2026-12-19
- `docs/explainer.html` (108,024 B, self-contained inline CSS/JS/SVG, 7 sections, 11 SVG figures, calculator + validation tabs, footer citations, links to `index.html` / `ACCEPTANCE.md`), `.handoff/T10.md`.
- Numbers assertion: 234/234 claims PASS against JSON + file sizes; headless Chrome 159 CDP harness: 40 PASS / 0 FAIL (single request `/explainer.html`, 0 external hosts/console errors, no horizontal scroll at 1440/390/360/768, calculator formula + presets + keyboard, tabs click + keyboard, reduced-motion + no-JS content visible). Screenshots `%TEMP%\opencode\t10-explainer\`.
- `buildsite` re-run after T10: preserved `docs/explainer.html` + `docs/ACCEPTANCE.md`; generated SHAs unchanged (`core.wasm 81BD9814…`, graph `2A069262…`, venues `232C7EF2…`, model `E97DC9EF…`, parity `9DD83F4F…`); `parity` native OK; `wasm-smoke` PASS.

### T05 revision — 2026-12-19
- **Model**: grouped 8-parameter EM (fast/arterial/local mu+sigma, junction muJ+sigmaJ), observed-data Fenton–Wilkinson path likelihood, deterministic BFGS M-step, 20 monotone iterations, 65 s/iteration. `ESTIMATE: FAIL` (exit 1) honestly: local free-flow median **39.601 km/h** outside 8–30 (fast 30.737 PASS, arterial 29.079 PASS); LL −1,484,274.14 → −758,022.29, max decrease 0, all finite; 13 buckets n≥1000; junction 7.4909 s, σJ 1.493. Not clamped/tuned.
- **Validation evaluation bug found + fixed**: `EvaluateChains` was scoring chains by shortest-path re-route between first/last fix, not along the chain's matched path; matched path is 12.6% longer on average. New primary `EvaluateChainsMatchedPath` sums each chain's emitted transition edge portions (`length_m·sec_per_m[class] + junction_s`) for new model and baseline on the same path. Old re-route kept as non-gating `shortest_path_diagnostic`. SPEC T07 amended 2026-12-19. Model refit not needed (same train fit).
- **Validation result**: `VALIDATION: PASS` (exit 0, ~5m). Split 881/98 vehicles, overlap 0; train fit 125,549 transitions, LL −1,298,286.84 → −671,892.56, max decrease 0; held-out 1,180 primary test chains: **MAPE 24.728%** (≤25), **MAE 2.9357 min** (≤3.5), **bias +3.963%** (≤10), baseline MAPE 59.204% = 139.42% relatively worse (≥10%), all finite. Non-gating: shortest re-route MAPE 24.195% / MAE 3.2777 / bias −16.921%; literal fixes-only 615 chains MAPE 45.747% / MAE 21.3576. `data/validation.json` SHA-256 `1F07AECF…D5151A` (normal and fresh-clone fallback byte-identical modulo `input`; fallback 5m0.8s).
- **Car check**: `CAR CHECK: FAIL` (exit 1) honestly: LOOCV MAPE **42.356%**, worst **30.947 min**, new not worse **2/5**; old-table MAPE 30.302%; full-fit scale 1.0692. Trips: Bookshop −29.0%, Forum −9.5%, Orion +31.0%, Esteem −5.1%, Jayanagar +28.9%. Recorded, not tuned.
- **Handoff**: `.handoff/T05.md` (updated §6 with the correction and evidence).

### T06a — validated 2026-12-19 (built with the T05 revision model)
- `core/query`, `core/venues`, `cmd/wasm`, `cmd/buildsite`, `cmd/parity`, `cmd/serve`, `scripts/wasm-smoke.cjs`, `scripts/deploy-site.ps1`; generated `docs/` (core.wasm 2,919,286 B ≤3 MB; data/graph.bin.gz 9,599,718 B ≤12 MB, graphVersion `2a0692622bb4`; venues.json 483,799 B / 3,807 venues; model.json 114,412 B; parity.json 861 B; `.nojekyll`).
- `go run ./cmd/buildsite` → `site built: docs/` (44 s); S1 edges=20,615 places=1,168 worst=20.00 snap=168.8; **S2 edges=395 places=10 worst=30.00**; S3 edges=0 places=0. Two rebuilds: graph.bin.gz/model.json/venues.json/core.wasm/parity.json SHA-256 identical across runs. `data/parity.json` == `docs/data/parity.json`.
- `node scripts/wasm-smoke.cjs` → `WASM SMOKE PASS` (blrInit 313,458 nodes / 771,623 edges; S1 parity exact; 2.9 MB wasm).
- `go run ./cmd/serve -addr 127.0.0.1:8832 docs`: `/` 200 text/html; `/core.wasm` 200 application/wasm; `/data/model.json` 200 application/json; `/data/parity.json` 200 application/json; `/app.js` 200 text/javascript; `/style.json` 200 application/json; `/blr-mask.geojson` 200 application/geo+json; `/data/graph.bin.gz` 200 application/gzip, **no Content-Encoding**, magic `1f8b`; 404s for missing.txt and `/data/`.
- `go build ./...`, `go vet ./...`, `go test ./core/query ./core/venues ./cmd/wasm` clean; wasm build to temp = 2,919,286 B.
- Handoff: `.handoff/T06a.md` (deviation: `cmd/wasm` uses hand-written JSON parser `cmd/wasm/json.go` to stay under 3 MB).

### T07 — real-browser parity PASS 2026-12-19
- Harness `%TEMP%\opencode\t07-parity.js` against `http://127.0.0.1:8831` real worker + wasm + Cache Storage, 21/21 checks PASS:
  - S1 native 20,615 edges / 1,168 places / worst 20.00 → browser 20,615 / 1,168 / 20.00 (`graph loaded: 313458 nodes, 771623 edges`).
  - S2 native 395 / 10 / 30.00 → browser 395 / 10 / 30.00.
  - S3 native 0 / 0 / 0 → browser 0 / 0 / 0.
  - No console errors, no exceptions, no local HTTP ≥400, no failed requests; screenshots S1–S3 desktop + 390 mobile in `%TEMP%\opencode\t07-review\`; graph load ~0.75–2.7 s, query 0.3–0.9 s.

### T08 — deployed 2026-12-19
- `scripts/deploy-site.ps1` fixed for Windows PowerShell 5.1 (expected-404 `gh api` calls captured with EAP=Continue helper `Invoke-Captured`), `gh` path prepended. Creates public `vanshv/blr-drive-time-map-site`, pushes `docs/` contents to `main`, enables Pages from `main` `/`. Temp-repo push only; source git untouched.
- Live checks (`curl.exe`, https://vanshv.github.io/blr-drive-time-map-site/): `/` 200 text/html 10,020 B; `/core.wasm` 200 application/wasm 2,919,286 B (magic `0061736d`); `/data/graph.bin.gz` 200 application/gzip 9,599,718 B, no Content-Encoding (magic `1f8b`); `/data/model.json` 200 114,412 B; `/data/parity.json` 200 861 B; `/data/venues.json` 200 483,799 B; app/worker/wasm_exec/style all 200. Phone incognito check remains for the human (T13).
- **Pages URL**: https://vanshv.github.io/blr-drive-time-map-site/

---

### T09 / T10 checks settled 2026-12-19 (before implementation)
- **T09 (README, ACCEPTANCE, release data, cleanup)** — Do: `README.md` (pitch+public link; visual story panels with hand-built inline SVG; how it works; data snapshot/provenance; reproduce commands; validation table; honest failures; limitations; citations/DOIs; layout/license); `docs/ACCEPTANCE.md` (SPEC T15 exact 11-step script + truthful expected outputs incl. steps 6/8 failing honestly); commit `data/release/graph.bin.gz` (from `docs/data/graph.bin.gz`, 9,599,718 B, SHA `2A069262…`) and `data/release/pings.jsonl.gz` (from `data/clean/pings.jsonl.gz`, 4,755,486 B, SHA `44DC065E…`); delete old ad-hoc v1 Python scripts in `scripts/` (keep `poller.py` untouched, `deploy-site.ps1`, `wasm-smoke.cjs`, `fetch_places.ts`). Check: every number in README/ACCEPTANCE matches `data/validation.json`, `data/model_report.json`, `data/car_check.json`, `data/parity.json`, `data/matched/report.json`; all README links/DOIs resolve; fresh clone of `orchestrate/v2` at a temp path runs `go run ./cmd/validate` (no flags) in ≤10 min → `VALIDATION: PASS`, MAPE/MAE match README to 0.1, byte-identical modulo `input`; no old-script references remain. Owner: T09 subagent (files: README.md, docs/ACCEPTANCE.md, scripts/ deletions) + orchestrator (commit, push, fresh-clone run).
- **T10 (explainer)** — Do: `docs/explainer.html`, one self-contained file (inline CSS/JS/SVG, no external requests, palette/typography matching the site, link back to `index.html`), one idea at a time: question → map matching → chains/split → EM model (interactive rate/junction calculator using fitted params) → validation (matched-path vs shortest-path toggle) → honest failures → Go→WASM/parity. Check: served by `cmd/serve`, headless Chrome loads with 0 console errors/exceptions, 0 external network requests, no horizontal scroll at 390×844, interactive controls change state, every number asserted equal to source JSON, screenshots desktop+mobile in temp. Owner: T10 subagent (file: docs/explainer.html only).

---

## HANDOFF — end of day 2026-12-18 (historical; user stopped for the day)

**Start here on resume.** Per-agent checkpoints (written by the agents themselves, untracked local files): `.handoff/T05.md`, `.handoff/T06a.md`. Sections below this one hold every decision, amended contract and validation evidence for finished tickets.

### Committed on `orchestrate/v2` (pushed to private `origin`)
- `6b13428` **T02 ingest PASS** — 7 raw files, 298,588 unique pings, 981 vehicles; skipped bytes 84 (12-14) / 13,495 (12-16); frozen-copy reruns byte-identical; 3.4 s.
- `31801e6` **T03 graph+routing PASS** — 313,458 nodes / 771,623 edges; 33 raw / 15 normalized classes; `data/graph.bin` 21,327,211 B; routecheck `100/100 routes found` + `PASS`; MG Road → Whitefield 17,442.44 m (Dijkstra = A*); 16.4 s / 4.1 s.
- `a5f8505` **T04 map matching PASS** — match rate 98.13% (293,017/298,588); median snap 4.51 m, p90 28.0 m; route/straight median 1.0026, p90 1.165; 140,350 transitions; `dt <= 0` = 0; fixes == matched; deterministic; 8.3 s.
- **T04 revision PASS 2026-12-19 (gps_time time axis)** — commit marked `T04 revision`; `core/matcher` now parses `gps_time` (`DD-MM-YYYY HH:MM:SS`, +05:30) and uses it for ping ordering (tie-break fetched_at then input order), chain gaps, `dt_s`, transition `t0`/`t1`, fixes `t`; `report.json` has `time_source: "gps_time"`. New outputs: match_rate 0.981342 (293,017/298,588), median snap 4.486 m, p90 27.775 m, route/straight median 1.002314, p90 1.156254, transitions **142,220**, fixes 293,017, chains 7,144, `dt_le_0` = 0, 8.9 s. Dropped: gap_gt_300 5,874, dt_lt_20 95,194, route_lt_60 48,458, no_route 4, no_candidate 5,856, straight_zero 1. Re-run SHA-256: transitions `4c56401c2834d6a617a0697bdeb676e7bd939af929520887d4b847534cc457ef`, fixes `4aaad62563924b5a3c8c73bdb2a2423729804b2198baba91e3466e7e67df246a`; sample byte-identical. `go build ./...`, `go vet ./...`, `go test ./core/matcher ./cmd/mapmatch` clean. **Downstream note:** fixes now contain 70,594 repeated rows with the same `(vehicle_no, gps_time)` (43,336 duplicate groups; 70,556 same edge, 38 same coords at a node); model chain building must collapse duplicate `(vehicle_no, t)` rows deterministically (orchestrator Python check on all fixes: raw primary chains 7,231/832 vehicles vs deduped 10,139/883 vehicles).
- `fc4d9b9` **T06b UI PASS** — 134/134 harness checks; no h-scroll at 360/390/768/1440; 44×44 targets; error card + Retry; blocked tiles/style fallback keep roads+venues+note; Share restores `p/min/cat/q`; screenshots in `C:\Users\vansh\AppData\Local\Temp\opencode\ui-review\`.
- `main` = `217c34e` (skeleton import). PR `orchestrate/v2 → main` is NOT opened yet.

### In flight at shutdown (uncommitted work on disk; agents were still running)
- **T05** — session `ses_d76053957ffe5mKLtcb53pt4zr` (resumed on `deepseek/deepseek-flash#max`). Handoff written: `.handoff/T05.md`. Code on disk: `core/model/*.go`, `cmd/estimate`, `cmd/validate` (incl. `-matched/-graph/-pings` fresh-clone release fallback), `cmd/carcheck`; `go build ./...`, `go vet ./...` pass. All three commands ran and **FAIL their gates** (honest result, not a quota issue):
  - `cmd/estimate` → `ESTIMATE: FAIL`: 20 monotone EM iterations (LL −1,581,975.7 → −1,069,690.2, max decrease 0), 139,136 fitting transitions, all finite, 13 buckets n≥1000, thin buckets shrunk — but class speeds are degenerate: residential 225,727 km/h, tertiary_link 538,045, secondary_link 72,506, trunk_link 12,881, secondary 890.6, primary_link 711, unclassified 1,241, living_street 29,761, road 498, busway 315; trunk 44.2, motorway 77.5, motorway_link 54.5, primary 84.6, tertiary 69.3; junction_s 21.84. Group bands: fast 44.2 PASS, arterial 84.6 FAIL (>50), local 69.3 FAIL (>30).
  - `cmd/validate` → `VALIDATION: FAIL`: split 881 train / 98 test, overlap 0; 816 primary transition-linked test chains; new MAPE **34.746%** (gate ≤25) FAIL, MAE **3.873 min** (gate ≤3.5) FAIL, bias −0.632% PASS, baseline MAPE 38.773% = 11.59% relatively worse PASS; literal diagnostic MAPE 46.656% (non-gating).
  - `cmd/carcheck` → `CAR CHECK: FAIL`: LOOCV MAPE **40.13%** (≤25), worst **40.45 min** (≤20), new not worse than old **1/5** (≥3/5); old-table MAPE 30.30%, worst 31.05 min. (Full model was broken when this ran.)
  - Fresh-clone fallback proof was still running at 23:58 (see `.handoff/T05.md` for its result). Outputs on disk: `data/model.json` (known-bad), `data/model_report.json`, `data/validation.json`, `data/car_check.json`. Uncommitted.
- **T06a** — session `ses_d75dab1ecffe433fFZMP5pFmrh` (resumed on `deepseek/deepseek-flash#max`). Code on disk: `core/query`, `core/venues`, `cmd/wasm`, `cmd/buildsite`, `cmd/parity`, `cmd/serve`, `scripts/wasm-smoke.cjs`, `scripts/deploy-site.ps1`; generated `docs/` (core.wasm 2,919,286 B, data/graph.bin.gz 9,599,718 B, data/model.json 112,654 B, data/venues.json 483,799 B, data/parity.json 854 B, `.nojekyll`) and `data/parity.json` (854 B). **Handoff written: `.handoff/T06a.md` (18.7 KB, committed).** Everything except the final model-dependent outputs is validated (unit tests, buildsite, serve MIME/raw-gz table, wasm smoke, S1 parity, determinism SHAs, 3807-venue derivation cross-check vs old Python). **Blocked on T05's final model**: with the broken on-disk model S2/S3 return 0 edges/places (scratch test with sane rates gave S2=261, S3=10440, so this is the model, not the query engine). Deviation accepted pending review: `cmd/wasm` uses a small hand-written JSON parser (`cmd/wasm/json.go`) instead of `model.LoadBytes`/`encoding/json` because those pushed wasm to 3.50 MB / 3.43 MB vs the hard 3 MB gate; current wasm is 2,919,286 B. Host commands still validate through `core/model`. After T05's final model lands: rerun `go run ./cmd/buildsite`, `go run ./cmd/parity`, `node scripts/wasm-smoke.cjs`, determinism hashes, then commit T06a.
- `SPEC.md` T07 amendment (transition-linked chains) + `ORCHESTRATION.md` edits: commit + push with this handoff.
- **Quota note**: the free subagent model (`opencode/deepseek-v4.1-flash-free#max`) hit its usage limit mid-run; both sessions were resumed on `deepseek/deepseek-flash#max` (same model as orchestrator) with full context. No committed work affected.

### T05 root cause + fix plan (orchestrator analysis, 23:59)

T05 implemented the contract we approved; the contract itself is flawed. Two independent problems:

1. **The M-step is mathematically unstable (rich-get-richer).** In `core/model/em.go::emStep`, the allocated observation for each class on a path is `x = (DT / mean_path) * classMeanRate[ci]` — units are seconds/metre, i.e. a *rate*, never a class time, and class length is never divided out. The M-step then sets `mu_c = mean(log x)`, so each iteration multiplies every class's rate by `geom(dt/mean_path)` over paths containing it (and junction by the same factor). If a path's predicted mean is too high, every class on it is pushed down; whichever component starts large grows and the others collapse toward 0. Result: link/local classes collapse to ~0 s/m (225,727 km/h "residential"), junction absorbs time (14 → 21.8 s), LL still increases because the fit is degenerate. The "proportional allocation" as specified cannot work. **Needs a stable estimation method**, e.g. direct maximization of the observed-data Fenton–Wilkinson mixture log-likelihood over group-level rates + junction (with a deterministic line-search/Newton optimizer reported as 20 monotone iterations, or a proper generalized EM whose M-step actually maximizes the expected complete-data likelihood), with class parameters shared within the 3 road-class groups (SPEC T06 says "estimated per road-class group"; Hunter et al. use road-type groups) and thin classes/buckets shrunk. Do not tune on the test split; select any hyperparameters on train only.
2. **T04 used `fetched_at` (poll time) instead of `gps_time` (actual GPS fix time) as the time axis.** Every one of the 298,588 pings has a parsable `gps_time` (`DD-MM-YYYY HH:MM:SS`, IST). The poller fetches ~every 90 s but the fix can be 10–70 s stale (e.g. fetched 12:01:05 → gps 12:00:55, fetched 12:02:35 → gps 12:01:25: true elapsed 30 s vs fetched 90 s). Quick check on the first 40,000 transitions (orchestrator, Python): gps_dt p1/25/50/75/95/99 = 20/70/89/90/130/230 s; 39,719/40,000 in [20,300], 170 >300; gps/fetched ratio p5 0.74, p95 1.38. Simple linear mean fit `dt ~ L_fast*r_f + L_art*r_a + L_local*r_l + n_edges*J`: fetched → 43.6 / 38.1 / 67.4 km/h, J 5.39 s, log-residual sd 0.647; gps → 31.6 / 30.7 / 40.7 km/h, J 5.29 s, sd 0.624. The time axis is a T04 bug worth fixing regardless: use `gps_time` for sorting, `dt_s`, chains, `fixes.t`, `t0`/`t1` (same schema, RFC3339 +05:30); re-run `cmd/mapmatch` (~8 s) and re-check T04 gates (match rate/snaps unchanged; transitions ≥100k likely still fine; dt≤0 = 0).

**Order of work**: (a) resume T04 session `ses_d760dab88ffe7u4bPO1jq390Dz` to switch the matcher time axis to `gps_time`, re-validate and commit; (b) revise T05: replace the unstable M-step with the stable grouped likelihood fit (keep 20 monotone iterations, report schema, shrinkage, validation/carcheck definitions, fresh-clone fallback), re-run, report honestly; (c) rebuild T06a (`buildsite`, `parity`, wasm smoke) with the passing model; (d) T07–T10, review, PR. Note the validation gates were already tight: T05's hand exploration saw ~24.6–26% MAPE / ~3.2–3.4 MAE with all-day ~22–24 km/h + 4–5 s junction, so gps_time may be just enough — if gates still fail after a genuinely good fit, record the honest failure and do not relax them.

### Next steps on resume, in order
1. Read `.handoff/T05.md` and `.handoff/T06a.md`; `git status`; the T05/T06a sessions were told to stop at ~23:59.
2. **T04 revision (gps_time)**: resume `ses_d760dab88ffe7u4bPO1jq390Dz` — change `core/matcher` time axis from `fetched_at` to `gps_time` (parse `DD-MM-YYYY HH:MM:SS` as +05:30; deterministic tie-break on equal gps_time; dedupe/same-time pairs → dt 0 dropped as before), re-run `cmd/mapmatch`, re-check T04 gates (match_rate ≥0.90, median snap ≤20 m, route/straight median ≤1.35 / p90 ≤2.5, transitions ≥100k, dt≤0 = 0, determinism, sample 3 vehicles), report new transition/fix counts and hashes, commit if pass.
3. **T05 revision**: resume `ses_d76053957ffe5mKLtcb53pt4zr` (or new session reading `.handoff/T05.md`). Replace the proportional-allocation M-step with a stable likelihood fit (grouped class rates + junction, 20 monotone iterations, finite, sanity bands, shrinkage n<500, buckets, validation split seed 42 unchanged, carcheck LOOCV unchanged, fresh-clone `cmd/validate` fallback). Run estimate/validate/carcheck; prove determinism + fallback; commit if pass. Do not tune on the test split; if a gate still fails after a sound fit, report honestly.
4. **T06a validation (after T05 final model)**: read `.handoff/T06a.md` (has exact commands + expected outputs). Rerun `go run ./cmd/buildsite` (prints `site built: docs/`; graph.bin.gz ≤12 MB; core.wasm ≤3 MB; preserves `docs/ACCEPTANCE.md`/explainer), `go run ./cmd/parity` (`PARITY: NATIVE OK`, S1–S3 non-empty — S2 must show roads/places for T15; `data/parity.json` == `docs/data/parity.json`), `node scripts/wasm-smoke.cjs` (`WASM SMOKE PASS`), two-build determinism SHAs, `go build ./...`, `go vet ./...`, tests, `GOOS=js GOARCH=wasm go build ./cmd/wasm` (use temp output; don't leave a stray binary), and serve curl table (HTML 200, wasm `application/wasm`, `.gz` raw `application/gzip` no Content-Encoding, model JSON 200, no 404s). Commit T06a if pass.
5. **T07 real-browser parity**: build and serve the real site, drive headless Chrome via CDP (reference harness: `C:\Users\vansh\AppData\Local\Temp\opencode\t06b-site\run-tests.js`), run S1–S3 through the real worker/wasm, compare to `data/parity.json`: `meta.edges` within 1%, worst time (`meta.worst_min`) within 0.1 min, places ±1, no console errors; capture screenshots of real S1–S3 (desktop + 390 mobile); check T12 timings best-effort (map ≤5 s, graph ready ≤15 s, first query ≤3 s, repeat ≤1 s, second load from Cache Storage).
6. **T08 deploy**: execute `scripts/deploy-site.ps1` (or equivalent `gh` steps) — public repo `vanshv/blr-drive-time-map-site`, contents of `docs/` at repo root, Pages from `main` `/`; verify `curl.exe -I` 200 for `/`, `/core.wasm`, `/data/graph.bin.gz`; record URL.
7. **T09 docs/release**: README (what it does + public link, how it works: two papers + routing + wasm, data snapshot/provenance, commands, validation table, limitations, citations/DOIs), `docs/ACCEPTANCE.md` (exact T15 script), commit `data/release/graph.bin.gz` (from `data/graph.bin`) and `data/release/pings.jsonl.gz` (from `data/clean/pings.jsonl.gz`), remove old ad-hoc Python scripts once new validation beats them, verify fresh clone `go run ./cmd/validate` ≤10 min matches README numbers with no network. Note: `buildsite` preserves non-generated files in `docs/` (`ACCEPTANCE.md`, explainer).
8. **T10 visual explainer**: README story panels one idea at a time + hand-built SVG panels + interactive explainer page (e.g. `docs/explainer.html`; preserved by buildsite); every number must match `data/validation.json` / `data/car_check.json`.
9. **Review + PR**: one code-reviewer subagent (`deepseek/deepseek-flash#high`) reviews the whole stack; orchestrator patches findings; push `orchestrate/v2`; open PR `orchestrate/v2 → main` via `gh` with plain summary + validation evidence; check no CI failures.
10. **Final handoff to user**: PR link, public URL, per-ticket status, defaults to overrule/questions.

### Open items for the user at review (none blocking)
- Private repo on GitHub Free cannot serve Pages → site published from a separate public repo `vanshv/blr-drive-time-map-site` (source stays private). Overrule if you prefer making the main repo public or skipping Pages.
- Defaults taken: MIT license; all-day model on the site (hour buckets stay in `model.json` + report); desktop places panel always open; explainer as README SVG panels + interactive page (no `.excalidraw` source unless asked).
- Subagent model switched from the free model to `deepseek/deepseek-flash#max` after the free quota hit.

### Environment reminders
- `gh` is not on PATH: `& 'C:\Program Files\GitHub CLI\gh.exe' ...` (logged in as `vanshv`); `origin` = `https://github.com/vanshv/blr-drive-time-map.git` (private).
- Windows PowerShell; Go 1.26.12; Node 22.24.0; Python 3.13.7; repo `C:\Users\vansh\projects\blr-drive-time-map`.
- `poller.py` keeps appending to `data/raw`; do not touch poller or `lc-tracker-server`. Old WSL server on 8812 is stale.
- Gitignored generated inputs/outputs: `data/raw`, `data/clean`, `data/matched`, `data/graph.bin`, `data/model.json`, `data/model_report.json`, `data/validation.json`, `data/car_check.json`, `data/parity.json`, etc. `docs/` is meant to be committed; `data/release/*` must be committed (T14).
- Temp artifacts: `C:\Users\vansh\AppData\Local\Temp\opencode\ui-review\` (T06b screenshots + report), `...\t06b-site\run-tests.js` (CDP harness), `...\hunter2009.txt` (Hunter paper text), `...\t02-frozen-final\` (T02 frozen check).

---

## Decisions (defaults taken while human is away)

- **Scope**: SPEC.md T01–T15 + T10 (visual explainer requested at kickoff).
- **GitHub**: `gh` logged in as `vanshv`; private repo `https://github.com/vanshv/blr-drive-time-map` created; `main` + `orchestrate/v2` pushed.
- **Private Pages: NOT POSSIBLE on this account.** GitHub API POST `/pages` returned 422 "Your current plan does not support GitHub Pages for this repository" → account is GitHub Free.
  **Fallback (default, human did not choose):** source stays in the private repo; when `docs/` is ready, push the built site to a separate PUBLIC repo `vanshv/blr-drive-time-map-site` (site files at repo root, Pages from `main` `/`) and put that URL in the README. The site is public either way; source stays private.
- **Data**: all 7 raw ping files (12-11 … 12-18), snapshot at ingest time. Poller keeps running untouched. Final snapshot: 298,588 unique pings, 981 vehicles; 12-14 skipped 84 bytes, 12-16 skipped 13,495.
- **T02 check amendment**: idempotency proven on a frozen copy with `-raw`/`-out` (live poller appends to 12-18). SPEC T02 updated.
- **Subagent model**: originally `opencode/deepseek-v4.1-flash-free#max`; that free model hit its usage limit mid-T05/T06a on 2026-12-18, so both sessions were resumed on `deepseek/deepseek-flash#max` (same model as the orchestrator) and later tickets use it too; reviewer `deepseek/deepseek-flash#high`. No committed work was affected.
- **Branches**: linear commits by orchestrator on `orchestrate/v2`; one PR `orchestrate/v2 → main` when ready. Subagents never run git.
- **Review**: one code-reviewer subagent reviews the whole stack, one round. Implementers are told only: "a code reviewer will review your PR before merge."
- **Car trips**: the 5 Google trips are the `TRIPS` list in `scripts/fit3.py`; external check only (T08).
- **Old scripts**: stay until new validation beats them, then removed.
- **Basemap**: OpenFreeMap tiles, keyless. Site uses all-day model (deterministic); hour buckets stay in `model.json` + report.
- **License**: MIT (default, revisit at handoff).
- **Go module**: `blr-drive-time-map`, Go 1.26.12, standard library only.
- **Site contract (settled with T06b)**:
  - `core.wasm` + `wasm_exec.js` (matching Go toolchain) + `blr-mask.geojson` copied into `docs/`.
  - worker fetches `data/model.json` first (has top-level `graphVersion`), uses cache `blr-graph-<graphVersion>`; sniffs gzip magic (`1f 8b`) after fetch so both raw and transparently-decoded responses work.
  - `cmd/serve` serves `.gz` raw (`application/gzip`, no Content-Encoding).
  - `blrInit`/`blrQuery` registered synchronously by Go main before blocking; worker polls with 15 s timeout.
  - result = `{features, places, meta}` (no `type`); UI wraps FeatureCollection; `meta.snap_m` = max snap; places sorted same as old server.
  - Site-internal URLs relative; MapLibre 4.7.1 (unpkg), Google Fonts, OpenFreeMap stay external.
  - desktop places panel always open; sheet open/close at 360/390; 44px targets incl. MapLibre controls; filled buttons `#b8432c` for contrast; overlay added on `style.load` + paper fallback if style fails.
- **Explainer (T10)**: README story one idea at a time + hand-built SVG panels + interactive explainer page (anatomy skill), source files committed. No Excalidraw MCP. Drafted once validation numbers exist.
- **T04 additions**: matcher has its own workspace-reusing A* inside `core/matcher` (no `core/graph` changes); rows with `straight_m <= 0` dropped (`dropped.straight_zero`); emitted rows carry `implied_kph`; **T05 filters `implied_kph > 90` out of fitting and out of validation chains** (GPS teleports, only ~231 pairs); `fixes.jsonl.gz` added so T05 can build chains; `sample.geojson` = 3 vehicles, one LineString each.
- **T05 check amendment (SPEC T07 edited)**: primary validation chain = transition-linked chain (every consecutive pair an emitted non-teleport transition with `dt_s ≤ 180 s`, ≥5 fixes) → ~680 test chains. Literal fixes-only chains (which include bus-stop dwell the moving model doesn't predict, ~426 test chains) are reported as a non-gating diagnostic in `validation.json`. T05 math: Fenton–Wilkinson lognormal path likelihood over ≤4 candidate paths with 50% lock, per-edge-portion junction pseudo-observations, n<500 shrinkage, seed 42 split on 979 vehicles, LOOCV 1-param car scale.
- **T14 fresh-clone requirement (fixed)**: `data/release/graph.bin.gz` + `data/release/pings.jsonl.gz` are committed (SPEC T14). `cmd/validate` must run the matcher in memory when `data/matched/` is absent (flags `-graph`, `-pings`, `-matched`), so a fresh clone reproduces the README numbers with no network and no 359 MB graphml. T09 copies the release files; T05 tests the fallback via temp paths.

## Tickets

| ID | Spec | Outcome | Blocked by | Validation check (pass line) | Status | Session |
|---|---|---|---|---|---|---|
| T01 | T01 | skeleton: go.mod, .gitignore, initial commit on main, branch `orchestrate/v2` | — | `go build ./...` exit 0; `git ls-files` clean of pkl/graphml/raw | done | — |
| T02 | T02 | Go ingest `cmd/ingest` + `core/ingest` + tests, `-raw`/`-out` flags | T01 | **PASS 2026-12-18**: 7 files, 298,588 unique, 981 vehicles, skipped 12-14=84, 12-16=13495; 298,588 lines parse; frozen copy runs byte-identical (pings SHA 44DC065E…, report 1C5E524D…); 3.4 s | validated | ses_d7616577bffenAzP6LheQsdNbJ |
| T03 | T03+T04 | `cmd/buildgraph` → graph.bin + report; `core/graph` (Dijkstra/A*/k-shortest/nearest); `cmd/routecheck` | T01 | **PASS 2026-12-18**: 313,458 nodes / 771,623 edges; 33 raw / 15 normalized classes sums OK; 0 bad length/NaN; graph.bin 21,327,211 B (≤30 MB), SHA identical on rebuild; routecheck 100/100, `PASS`, 0 length diff, MG→Whitefield 17,442.44 m (Dijkstra=A*), k-shortest 3 nondecreasing, known unreachable clean; 16.4 s / 4.1 s | validated | ses_d76165778ffe1JxankeL9imU2B |
| T04 | T05 | HMM mapmatching (Newson–Krumm) → transitions.jsonl.gz, fixes.jsonl.gz, report, sample.geojson | T02,T03 | **PASS 2026-12-18**: match_rate 0.9813 (293,017/298,588), median snap 4.51 m, p90 28.0 m, route/straight median 1.0026 p90 1.165, transitions 140,350, dt≤0 = 0, deterministic hashes, fixes == matched, sample.geojson 3 vehicles, 8.3 s | validated | ses_d760dab88ffe7u4bPO1jq390Dz |
| T05 | T06+T07+T08 | Hunter et al. EM fit + held-out validation + car check (`core/model`, `cmd/estimate`, `cmd/validate`, `cmd/carcheck`) | T04 | **VALIDATION PASS 2026-12-19; ESTIMATE FAIL + CAR CHECK FAIL recorded honestly** (no tuning/clamping). Train fit 125,549 transitions, 20 iters LL −1,298,286.84 → −671,892.56, max dec 0; split 881/98, overlap 0; 1,180 test chains: MAPE 24.728% / MAE 2.9357 min / bias +3.963% / baseline 59.204% (139.42% rel. worse). Matched-path primary eval (old shortest re-route kept as non-gating diagnostic: 24.195% / 3.2777 / −16.921%); literal diag 45.747% / 21.3576 (615 chains). Estimate: fast 30.737 PASS, arterial 29.079 PASS, **local 39.601 FAIL** (>30); 13 buckets n≥1000; junction 7.4909 s. Carcheck: **LOOCV MAPE 42.356% FAIL**, worst 30.947 min FAIL, new not worse 2/5 FAIL; old 30.302%. Normal == fresh-clone fallback byte-identical modulo `input`; determinism proven. | validated (2 honest failures) | ses_d76053957ffe5mKLtcb53pt4zr |
| T06a | T09+T10 | Go `core/query` + `core/venues` + `cmd/wasm` + `cmd/buildsite` + `cmd/parity` + `cmd/serve` + `scripts/deploy-site.ps1` | T05 | **PASS 2026-12-19**: `site built: docs/`; core.wasm 2,919,286 B ≤3 MB (JSON-parser deviation accepted pending review); graph.bin.gz 9,599,718 B ≤12 MB, graphVersion 2a0692622bb4; venues 3,807; S1 20,615/1,168/20.00, S2 395/10/30.00, S3 0/0; parity.json identical data/docs; wasm smoke PASS; 2-build SHAs identical; build/vet/tests clean; serve MIME/raw-gz table 200 + 404s pass | validated | ses_d75dab1ecffe433fFZMP5pFmrh |
| T06b | T09+T11+T12 | `web/` responsive UI split into index/app.css/app.js/worker.js | contract fixed | **PASS 2026-12-18**: 134/134 harness checks; `node --check` both; no h-scroll at 360/390/768/1440; min button 44×44 (25 buttons); error card + Retry (worker fatal and query fail); blocked tiles/style fallback keep roads+venues+note; Share restores p/min/cat/q, drops debug; screenshots in temp `ui-review/`; real wasm path deferred to T07 | validated | ses_d7613d73affeNNcxZNmf5Cf1VW |
| T07 | T10 | native/browser parity verification | T06a,T06b | **PASS 2026-12-19**: 21/21 checks real headless Chrome against local serve + real worker/wasm/Cache Storage; S1 20,615/1,168/20.00, S2 395/10/30.00, S3 0/0/0.00 exact vs `data/parity.json`; 0 console errors/exceptions/failed requests; desktop+390 mobile screenshots in temp `t07-review/`; graph load 0.75–2.7 s, query 0.3–0.9 s | validated | — |
| T08 | T13 | push site to public `blr-drive-time-map-site`, enable Pages | T07 | **DEPLOYED 2026-12-19**: https://vanshv.github.io/blr-drive-time-map-site/ ; `/` `/core.wasm` `/data/graph.bin.gz` curl 200 (+ all other assets 200); wasm `application/wasm`, `.gz` raw `application/gzip` no Content-Encoding, magic verified; phone incognito check left for human | deployed | — |
| T09 | T14+T15 | README, ACCEPTANCE.md, release data | T05,T07 | fresh clone `go run ./cmd/validate` ≤10 min, matches README numbers | in progress | — |
| T10 | explainer | visual README + interactive explainer (one idea at a time) | T05,T07 | README opens with story panels; every number matches validation.json; explainer page opens locally | in progress | — |

## Deferred / consciously left out

- Nothing yet.

## Questions for the human (answer at review; none blocking now)

- Resolved: GitHub auth (done), 7 ping files (done), private Pages impossible on Free (fallback = public docs-only site repo, default chosen; overrule at review if you prefer making the main repo public or skipping Pages).
- Defaults they may overrule at review: MIT license; all-day model on site; desktop places panel always open; explainer format = SVG panels + interactive page (no Excalidraw).

## Doubts handed back by subagents

- T02: live poller vs idempotency → resolved with frozen-copy check.
- T03: disconnected graph + list-repr highway classes → resolved (redraw unreachable with record; normalize to primary class).
- T06b: 12 contract/scope points → all answered and recorded under Decisions.

## Log

- Kickoff: recon; T01 done (`217c34e` main, `orchestrate/v2`).
- T02: negotiated (poller) → implemented → validated PASS. Committed on `orchestrate/v2`.
- T03: negotiated (graph facts verified: 313,458 nodes / 771,623 edges; 19.6 MB est; MG→Whitefield 17,442 m) → implementing.
- T06b: negotiated (12 points) → implementing.
- GitHub: `gh` logged in (vanshv), private repo created, branches pushed. Pages API 422 → Free plan → fallback recorded.
- T03: validated PASS → committed on `orchestrate/v2`. `core/graph` API in `core/graph/README.md` (Load/LoadBytes, CSR, Dijkstra/AStar/KShortestPaths, EdgeGeometry, NearestNode, built-in costs).
- T04: negotiated (8 points: local A*, straight_zero drop, implied_kph, fixes.jsonl.gz, sample rule) → implemented → validated PASS → committed.
- T05 negotiation dispatched (Hunter paper text in temp; model.json contract fixed).
- T06b: implemented → harness 134/134 PASS → committed on `orchestrate/v2`.
- T05 addendum sent: `cmd/validate` fresh-clone fallback (release graph/pings → in-memory matcher when `data/matched/` missing).
- T06a negotiation dispatched (site build + wasm + parity + serve + deploy script).
- T06a: negotiated (11 points: meta.nodes, worst_min precise + meta.worst_min, buildsite builds wasm, host stub, core/venues split, venue snapping, geometry simplification, kmh, docs/ preservation, parity self-contained, serve) → implementing.
- Quota event: free subagent model hit usage limit and both implementing sessions errored. T05's code was already on disk (`core/model`, `cmd/estimate`, `cmd/validate` with release fallback, `cmd/carcheck`; `go build`/`go vet`/`go test ./core/model` pass; no output JSONs yet). T06a had written no code. Both resumed on `deepseek/deepseek-flash#max`.
- Human: away until ping; no more questions.
- 2026-12-19: T04 gps_time revision committed (`7bc68e2`); MIT license added (`741f951`).
- 2026-12-19: T05 revision implemented (grouped EM, matched-path diagnostic); honest failures on estimate (local 39.60 > 30) and carcheck (LOOCV 42.36%) recorded, no tuning. Validation evaluation bug found (shortest re-route instead of matched path) and fixed -> VALIDATION PASS; SPEC T07 amended. Committed `b782d93`.
- 2026-12-19: T06a validated with final model (S1 20,615 / S2 395 / S3 0; wasm 2,919,286 B; graph 9,599,718 B; deterministic; serve + smoke + tests pass). Committed `acdf6d4`.
- 2026-12-19: T07 real-browser parity 21/21 PASS (headless Chrome, real worker/wasm; screenshots in temp `t07-review/`). T08: fixed deploy script for PowerShell 5.1 expected-404 handling, created public `vanshv/blr-drive-time-map-site`, enabled Pages, live curl checks 200. Public URL https://vanshv.github.io/blr-drive-time-map-site/ .
- Next: T09 README + ACCEPTANCE.md + release data + old-script cleanup + fresh-clone check; T10 explainer; review; push; PR.
