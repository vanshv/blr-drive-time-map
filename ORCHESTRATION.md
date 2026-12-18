# ORCHESTRATION — blr-drive-time-map v2

Single source of truth while the human is away. Started 2026-12-18 evening.
Contract: `SPEC.md`. Orchestrator: this session. Implementers + reviewer: subagents.

---

## HANDOFF — end of day 2026-12-18 (user stopping for the day)

**Start here on resume.** Per-agent checkpoints (written by the agents themselves, untracked local files): `.handoff/T05.md`, `.handoff/T06a.md`. Sections below this one hold every decision, amended contract and validation evidence for finished tickets.

### Committed on `orchestrate/v2` (pushed to private `origin`)
- `6b13428` **T02 ingest PASS** — 7 raw files, 298,588 unique pings, 981 vehicles; skipped bytes 84 (12-14) / 13,495 (12-16); frozen-copy reruns byte-identical; 3.4 s.
- `31801e6` **T03 graph+routing PASS** — 313,458 nodes / 771,623 edges; 33 raw / 15 normalized classes; `data/graph.bin` 21,327,211 B; routecheck `100/100 routes found` + `PASS`; MG Road → Whitefield 17,442.44 m (Dijkstra = A*); 16.4 s / 4.1 s.
- `a5f8505` **T04 map matching PASS** — match rate 98.13% (293,017/298,588); median snap 4.51 m, p90 28.0 m; route/straight median 1.0026, p90 1.165; 140,350 transitions; `dt <= 0` = 0; fixes == matched; deterministic; 8.3 s.
- `fc4d9b9` **T06b UI PASS** — 134/134 harness checks; no h-scroll at 360/390/768/1440; 44×44 targets; error card + Retry; blocked tiles/style fallback keep roads+venues+note; Share restores `p/min/cat/q`; screenshots in `C:\Users\vansh\AppData\Local\Temp\opencode\ui-review\`.
- `main` = `217c34e` (skeleton import). PR `orchestrate/v2 → main` is NOT opened yet.

### In flight at shutdown (uncommitted work on disk; agents were still running)
- **T05** — session `ses_d76053957ffe5mKLtcb53pt4zr` (resumed on `deepseek/deepseek-flash#max`). Code on disk: `core/model/*.go`, `cmd/estimate`, `cmd/validate` (incl. `-matched/-graph/-pings` fresh-clone release fallback), `cmd/carcheck`; `go build ./...`, `go vet ./...`, `go test ./core/model` pass. Outputs seen on disk at handoff time: `data/model.json` (181,835 B, 22:53), `data/model_report.json` (274,868 B), `data/car_check.json` (6,251 B). **WARNING: that `data/model.json` is an in-progress fit that FAILS T05's own checks** (`model_report.json` `checks.pass=false`, arterial/local speed bands fail, absurd class speeds like residential kmh ~225,727). `data/validation.json` had not appeared. T05 was still working (editing `core/model`/`cmd/validate` around 23:37–23:45); `.handoff/T05.md` had not been written when the user shut down — check it first on resume. Not validated, not committed.
- **T06a** — session `ses_d75dab1ecffe433fFZMP5pFmrh` (resumed on `deepseek/deepseek-flash#max`). Code on disk: `core/query`, `core/venues`, `cmd/wasm`, `cmd/buildsite`, `cmd/parity`, `cmd/serve`, `scripts/wasm-smoke.cjs`, `scripts/deploy-site.ps1`; generated `docs/` (core.wasm 2,919,286 B, data/graph.bin.gz 9,599,718 B, data/model.json 112,654 B, data/venues.json 483,799 B, data/parity.json 854 B, `.nojekyll`) and `data/parity.json` (854 B). **Handoff written: `.handoff/T06a.md` (18.7 KB, committed).** Everything except the final model-dependent outputs is validated (unit tests, buildsite, serve MIME/raw-gz table, wasm smoke, S1 parity, determinism SHAs, 3807-venue derivation cross-check vs old Python). **Blocked on T05's final model**: with the broken on-disk model S2/S3 return 0 edges/places (scratch test with sane rates gave S2=261, S3=10440, so this is the model, not the query engine). Deviation accepted pending review: `cmd/wasm` uses a small hand-written JSON parser (`cmd/wasm/json.go`) instead of `model.LoadBytes`/`encoding/json` because those pushed wasm to 3.50 MB / 3.43 MB vs the hard 3 MB gate; current wasm is 2,919,286 B. Host commands still validate through `core/model`. After T05's final model lands: rerun `go run ./cmd/buildsite`, `go run ./cmd/parity`, `node scripts/wasm-smoke.cjs`, determinism hashes, then commit T06a.
- `SPEC.md` T07 amendment (transition-linked chains) + `ORCHESTRATION.md` edits: commit + push with this handoff.
- **Quota note**: the free subagent model (`opencode/deepseek-v4.1-flash-free#max`) hit its usage limit mid-run; both sessions were resumed on `deepseek/deepseek-flash#max` (same model as orchestrator) with full context. No committed work affected.

### Next steps on resume, in order
1. Read `.handoff/T05.md` and `.handoff/T06a.md`; `git status`; check whether the two sessions finished (their background-result messages) or resume them with the session IDs above.
2. **T05 validation**: read `.handoff/T05.md` (if absent, inspect code/results) and `data/model_report.json` first. The on-disk `data/model.json` from 22:53 is known-bad (fails sanity bands); T05 was debugging an EM/normalisation bug. Run `go run ./cmd/estimate`, `go run ./cmd/validate`, `go run ./cmd/carcheck`; check gates: exactly 20 monotonic EM iters, finite params, sanity bands (fast 30–80, arterial 15–50, local 8–30 km/h group medians), `checks.pass=true`; 0 train/test vehicle overlap; ≥500 transition-linked test chains; MAPE ≤25%; MAE ≤3.5 min; |bias| ≤10%; baseline ≥10% relatively worse; literal-chain diagnostics reported non-gating; car LOOCV MAPE ≤25%, worst ≤20 min, beats old on ≥3/5. Prove determinism + fresh-clone fallback (`-matched <empty temp dir> -graph <temp graph.bin.gz> -pings <temp pings.jsonl.gz>`). Commit if pass; if a gate fails, report honestly and do not relax it.
3. **T06a validation (after T05 final model)**: read `.handoff/T06a.md` (has exact commands + expected outputs). Rerun `go run ./cmd/buildsite` (prints `site built: docs/`; graph.bin.gz ≤12 MB; core.wasm ≤3 MB; preserves `docs/ACCEPTANCE.md`/explainer), `go run ./cmd/parity` (`PARITY: NATIVE OK`, S1–S3 non-empty — S2 must show roads/places for T15; `data/parity.json` == `docs/data/parity.json`), `node scripts/wasm-smoke.cjs` (`WASM SMOKE PASS`), two-build determinism SHAs, `go build ./...`, `go vet ./...`, tests, `GOOS=js GOARCH=wasm go build ./cmd/wasm` (use temp output; don't leave a stray binary), and serve curl table (HTML 200, wasm `application/wasm`, `.gz` raw `application/gzip` no Content-Encoding, model JSON 200, no 404s). Commit T06a if pass.
4. **T07 real-browser parity**: build and serve the real site, drive headless Chrome via CDP (reference harness: `C:\Users\vansh\AppData\Local\Temp\opencode\t06b-site\run-tests.js`), run S1–S3 through the real worker/wasm, compare to `data/parity.json`: `meta.edges` within 1%, worst time (`meta.worst_min`) within 0.1 min, places ±1, no console errors; capture screenshots of real S1–S3 (desktop + 390 mobile); check T12 timings best-effort (map ≤5 s, graph ready ≤15 s, first query ≤3 s, repeat ≤1 s, second load from Cache Storage).
5. **T08 deploy**: execute `scripts/deploy-site.ps1` (or equivalent `gh` steps) — public repo `vanshv/blr-drive-time-map-site`, contents of `docs/` at repo root, Pages from `main` `/`; verify `curl.exe -I` 200 for `/`, `/core.wasm`, `/data/graph.bin.gz`; record URL.
6. **T09 docs/release**: README (what it does + public link, how it works: two papers + routing + wasm, data snapshot/provenance, commands, validation table, limitations, citations/DOIs), `docs/ACCEPTANCE.md` (exact T15 script), commit `data/release/graph.bin.gz` (from `data/graph.bin`) and `data/release/pings.jsonl.gz` (from `data/clean/pings.jsonl.gz`), remove old ad-hoc Python scripts once new validation beats them, verify fresh clone `go run ./cmd/validate` ≤10 min matches README numbers with no network. Note: `buildsite` preserves non-generated files in `docs/` (`ACCEPTANCE.md`, explainer).
7. **T10 visual explainer**: README story panels one idea at a time + hand-built SVG panels + interactive explainer page (e.g. `docs/explainer.html`; preserved by buildsite); every number must match `data/validation.json` / `data/car_check.json`.
8. **Review + PR**: one code-reviewer subagent (`deepseek/deepseek-flash#high`) reviews the whole stack; orchestrator patches findings; push `orchestrate/v2`; open PR `orchestrate/v2 → main` via `gh` with plain summary + validation evidence; check no CI failures.
9. **Final handoff to user**: PR link, public URL, per-ticket status, defaults to overrule/questions.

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
| T05 | T06+T07+T08 | Hunter et al. EM fit + held-out validation + car check (`core/model`, `cmd/estimate`, `cmd/validate`, `cmd/carcheck`) | T04 | 20 monotonic EM iters, finite params, sanity speeds; 0 vehicle overlap, ≥500 transition-linked chains, MAPE ≤25%, MAE ≤3.5 min, \|bias\| ≤10%, baseline ≥10% worse; literal-chain diagnostics reported non-gating; car LOOCV MAPE ≤25%, worst ≤20 min, beats old ≥3/5 | implementing | ses_d76053957ffe5mKLtcb53pt4zr |
| T06a | T09+T10 | Go `core/query` + `core/venues` + `cmd/wasm` + `cmd/buildsite` + `cmd/parity` + `cmd/serve` + `scripts/deploy-site.ps1` | T05 | `go run ./cmd/buildsite` → `site built: docs/`; graph.bin.gz ≤12 MB; core.wasm ≤3 MB; parity.json 3 scenarios; wasm smoke via Node; serve MIME/raw-gz checks; deterministic build; docs/ non-generated files preserved | implementing | ses_d75dab1ecffe433fFZMP5pFmrh |
| T06b | T09+T11+T12 | `web/` responsive UI split into index/app.css/app.js/worker.js | contract fixed | **PASS 2026-12-18**: 134/134 harness checks; `node --check` both; no h-scroll at 360/390/768/1440; min button 44×44 (25 buttons); error card + Retry (worker fatal and query fail); blocked tiles/style fallback keep roads+venues+note; Share restores p/min/cat/q, drops debug; screenshots in temp `ui-review/`; real wasm path deferred to T07 | validated | ses_d7613d73affeNNcxZNmf5Cf1VW |
| T07 | T10 | native/browser parity verification | T06a,T06b | 3 scenarios: edges within 1%, worst time ±0.1 min, venues ±1, no console errors | planned | — |
| T08 | T13 | push site to public `blr-drive-time-map-site`, enable Pages, PR | T07 | public URL loads in phone incognito; query + share; curl 200 page/wasm/graph | blocked on T07 | — |
| T09 | T14+T15 | README, ACCEPTANCE.md, release data | T05,T07 | fresh clone `go run ./cmd/validate` ≤10 min, matches README numbers | planned | — |
| T10 | explainer | visual README + interactive explainer (one idea at a time) | T05,T07 | README opens with story panels; every number matches validation.json; explainer page opens locally | planned | — |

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
