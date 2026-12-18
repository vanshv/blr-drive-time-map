# ORCHESTRATION — blr-drive-time-map v2

Single source of truth while the human is away. Started 2026-12-18 evening.
Contract: `SPEC.md`. Orchestrator: this session. Implementers + reviewer: subagents.

## Decisions (defaults taken while human is away)

- **Scope**: SPEC.md T01–T15. T13 (deploy) is blocked on `gh` auth; the rest proceeds.
- **Data**: all 7 raw ping files (12-11 … 12-18), snapshot at ingest time. Poller keeps running, untouched.
- **Subagent model**: `opencode/deepseek-v4.1-flash-free#max` for implementers, `#high` for the reviewer (`general` agent).
- **Branches**: subagents share one worktree, so no parallel branch checkouts. Orchestrator commits each gated ticket linearly on `orchestrate/v2`. One PR `orchestrate/v2 → main` once a remote exists. One review surface.
- **Review**: one code-reviewer subagent reviews the whole stack, one round. Implementers are told only: "a code reviewer will review your PR before merge."
- **Car trips**: the 5 Google trips are the `TRIPS` list in `scripts/fit3.py` (coords + minutes); external check only (T08).
- **Old scripts**: stay until new validation beats them, then removed.
- **Basemap**: OpenFreeMap tiles, keyless. No API key.
- **License**: MIT (default, revisit at handoff).
- **Go module**: `blr-drive-time-map`, Go 1.26.12, standard library only.

## Tickets

| ID | Spec | Outcome | Blocked by | Validation check (pass line) | Status |
|---|---|---|---|---|---|
| T01 | T01 | skeleton: go.mod, .gitignore, initial commit on main | — | `go build ./...` exit 0; `git ls-files` has no pkl/graphml/raw | done |
| T02 | T02 | Go ingest, all 7 files → clean pings + report | T01 | `go run ./cmd/ingest` → report ≥260k unique, 7 files, skipped>0 for 12-14 & 12-16, rerun same count, every line parses | negotiating |
| T03 | T03+T04 | graph.bin + core/graph (Dijkstra/A*/k-shortest) + routecheck | T01 | `go run ./cmd/routecheck` → `100/100 routes found`, lengths agree ≤0.1%, MG→Whitefield 14–20 km, graph report 313458/771623, graph.bin ≤30 MB | negotiating |
| T04 | T05 | HMM mapmatching (Newson–Krumm) | T02,T03 | report: match_rate ≥90%, median snap ≤20 m, route/straight median ≤1.35 p90 ≤2.5, transitions ≥100k, deterministic, sample.geojson | planned |
| T05 | T06+T07+T08 | Hunter et al. EM fit + held-out validation + car check | T04 | 20 monotonic EM iters, finite params, sanity speeds; validation 0 overlap, ≥500 chains, MAPE ≤25%, MAE ≤3.5 min, \|bias\| ≤10%, baseline ≥10% worse; car check LOOCV MAPE ≤25%, worst ≤20 min, beats old table ≥3/5 | planned |
| T06 | T09+T11+T12 | static site: wasm routing worker, responsive UI, perf | T05 | console `graph loaded: 313458 nodes, 771623 edges`; graph.bin.gz ≤12 MB; core.wasm ≤3 MB; query draws roads+venues; viewports 360/390/768/1440 no h-scroll; blocked-graph + blocked-tiles states | planned |
| T07 | T10 | native/browser parity on 3 fixed scenarios | T06 | edges within 1%, worst time within 0.1 min, venues ±1, no console errors | planned |
| T08 | T13 | deploy GitHub Pages | T07 + gh auth | public URL loads in phone incognito, query + share work, curl 200 on page/wasm/graph | blocked |
| T09 | T14+T15 | README, ACCEPTANCE.md, release data | T05,T07 | fresh clone `go run ./cmd/validate` ≤10 min, matches README numbers | planned |

## Deferred / consciously left out

- Nothing yet.

## Questions for the human (batched, answer at review)

- GitHub auth: run `winget install --id GitHub.cli -e` then `gh auth login`. Deploy (T08) waits on this. If not done, everything else still lands committed on `orchestrate/v2`.

## Doubts handed back by subagents

- None yet.

## Log

- Kickoff: recon done (7 raw ping files incl 12-17, 12-18; graphml 377 MB; OpenFreeMap keyless; git + Go + Node on PATH; no gh).
- T01 done: go.mod, .gitignore, initial commit `main`.
