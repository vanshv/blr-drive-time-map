# How the Bengaluru drive-time map works

[Open the map](https://vanshv.github.io/blr-drive-time-map-site/) · [Acceptance script](ACCEPTANCE.md)

> **Transparency note:** This is mostly an AI-driven project, built mainly to test specific skills and workflows and try out ideas from Anthropic developer blogs. Treat it as an experiment, not a production transit service. Results, including the two failed gates, are reported as run.

You give it up to five start points and a time limit, and it shows the roads and venues that every point can reach by car within that limit. This page explains how the numbers get there. It assumes undergrad CS maths and no prior reading in map matching or travel-time estimation.

Two papers do most of the work: [Newson & Krumm (2009)](#references) for map matching, and [Hunter, Herring, Abbeel & Bayen (2009)](#references) for fitting travel times. The rest is Dijkstra on an OpenStreetMap graph, some data cleanup, and a browser build. The result numbers are checked against the output files; the [acceptance script](ACCEPTANCE.md) shows how to regenerate them.

## The system in one page

**The question.** Pick up to five start points and a drive limit from 10 to 60 minutes. The map should show roads and venues that *every* point can reach within the limit. With one point that is one reachable set. With several, take the intersection: a road appears only if every start point's reachable set contains it, and a venue appears only if every start point can reach its location within the limit.

**What the data is.** The traffic evidence is bus GPS, not car GPS: 298,588 pings from 981 BMTC vehicles in seven daily files (11 to 18 December 2026, with almost all traffic in five busy days). A bus reports roughly every 90 seconds, so consecutive pings can be a block or more apart, and the coordinates are noisy. The road network and venues come from OpenStreetMap. The graph has 313,458 nodes and 771,623 directed edges, with 33 raw road classes folded into 15.

**What shapes the design.** There is no server. The site is static files on GitHub Pages, so a query runs in the browser. The browser downloads a 9.6 MB gzipped graph, a small fitted model, and a 2.9 MB WebAssembly module compiled from the same Go query package that the native checks use. The model is fitted offline once. Validation is separate from the shipped fit: vehicles are split into train and test, and gates are fixed before the results are looked at.

![The five stages: road graph, map matching, chains and split, travel-time fit, and browser query](diagrams/pipeline.svg)

*Figure 1. The five stages. Stages 1–4 run offline and produce static files; validation refits stage 4 on train vehicles only. Stage 5 is the only stage that runs when someone changes a start point or the time limit. The shipped model is fitted on every usable transition; the held-out score below comes from a separate fit that never sees the test vehicles.*

For the held-out test, 98 vehicles were kept out of fitting; 89 of them contribute 1,180 primary chains. Each chain is scored against the time the bus actually took between its first and last fix. The old table is the hand-picked baseline this project started with: fast 45, arterial 36, local 10 km/h, plus 14 seconds per edge portion.

| Metric | New model | Old table | Gate |
| --- | ---: | ---: | --- |
| Map error (MAPE) | **24.728%** | 59.204% | ≤ 25% PASS |
| Mean absolute error (MAE) | **2.9357 min** | 6.9296 min | ≤ 3.5 min PASS |
| Bias | **+3.963%** | +44.676% | within ±10% PASS |

The old table is 139.42% relatively worse on MAPE. All the validation gates pass. Two other checks fail and stay failing: the model-fit speed band for the local road group, and a five-trip car check. See [Honest failures](validation/README.md#honest-failures).

### Choices that explain the rest

- **Time differences use `gps_time`, not poll time.** The poller fetches about every 90 seconds, but the GPS timestamp on a ping can be tens of seconds older. Subtracting fetch times mixes the polling interval with the time the bus actually moved.
- **The train/test split is by vehicle.** Chains from one bus share a driver, a route and a day. A random split by chain would put pieces of the same bus on both sides. All chains from a vehicle stay on one side.
- **Validation scores the chain's matched path, not a fresh shortest path.** Re-routing between the first and last fix drops bus detours and made predictions too low by 16.921% overall. The shortest-path reroute is still reported, but it does not gate.
- **Roads share parameters in three groups.** Fifteen OSM classes collapse into fast, arterial and local, plus a junction delay: eight fitted numbers in total. Sparse classes and thin hour buckets borrow strength from their group or from all-day.
- **The site ships the all-day model.** Hourly buckets were fitted, but 34 of the 48 weekday/weekend hour buckets have fewer than 500 transitions and are shrunk to all-day. Only 15 buckets are non-empty. Splitting the site by hour would mostly show the all-day model anyway.

## Read next

- [1. Map matching](map-matching/README.md) — noisy pings to candidate road edges, Viterbi, transitions and chains.
- [2. Travel-time model](travel-time-model/README.md) — lognormal edge times, Fenton–Wilkinson, EM over candidate paths, hour buckets.
- [3. Validation](validation/README.md) — vehicle split, held-out score, diagnostics and honest failures.
- [4. Queries and the browser](browser/README.md) — Dijkstra intersection, WebAssembly, parity and limits.
- [Acceptance script](ACCEPTANCE.md) — the exact 11-step run-through and expected outputs.

## Terms

Several ordinary words have a narrower meaning here than in everyday speech. These are the definitions used in the READMEs and in the JSON outputs.

- **ping** — one raw GPS report from a bus: vehicle number, latitude, longitude, `gps_time` and `fetched_at`. The snapshot has 298,588 unique pings from 981 vehicles after de-duplication.
- **fix** — a ping that the map matcher has placed on the road graph: a directed edge plus a fractional position along that edge. There are 293,017 fixes.
- **snap** — two different snaps. Map matching measures from a ping to a candidate edge; the median snap is 4.49 m. A browser query snaps a start point to the nearest graph *node*. They are separate steps.
- **graph, node, edge, edge portion** — the directed road graph has 313,458 nodes and 771,623 edges. An *edge portion* is part or all of an edge used on a path. The first and last edges of a path can be partial; every portion still contributes its own length and junction delay.
- **junction delay** — a fitted random delay `J`, one per traversed edge portion, including partial first and last edges. It is a pseudo-cost for passing through a road segment, not a literal count of intersections in OpenStreetMap. The all-day fit gives it a mean of 7.4909 s.
- **transition** — one pair of consecutive matched fixes inside the same map-matched track, emitted when the GPS time difference is 20 to 300 s and the road route is at least 60 m. It stores the observed seconds, implied speed, and the edge portions taken. There are 142,220 of them.
- **teleport** — a transition whose implied speed is over 90 km/h. It usually means a GPS jump, a bad snap, or missing fixes in between. Teleports break chains and are dropped from model fitting: 460 of the 142,220 transitions are dropped, leaving 141,760.
- **candidate path** — one of up to four road paths between a transition's two matched endpoints, used while fitting the model. Candidate costs use a fixed initial table (fast 45, arterial 28, local 15 km/h; junction 14 s), never fitted values, so candidate sets cannot depend on the data being fitted. The map matcher's matched path is always included.
- **matched path** — the sequence of edge portions the HMM chose between two fixes. It is stored with each transition. Validation predicts a chain's time by adding up costs along these portions; it does not re-route the chain from its endpoints. The shortest-path alternative is kept as a diagnostic.
- **chain (primary)** — a maximal run of at least five consecutive collapsed fixes from one vehicle where every consecutive pair is a non-teleport emitted transition with a gap of at most 180 s. Its observed duration is the last fix time minus the first fix time. The snapshot gives 10,139 chains from 883 vehicles; the held-out split has 1,180 test chains from 89 vehicles. This is the unit validation scores.
- **literal fixes-only chain** — a looser run of at least five fixes with gaps of at most 180 s and no teleport transition, which does not require each pair to be an emitted transition. It keeps bus-stop dwell inside the run. It is scored by shortest-path rerouting as a non-gating diagnostic: 615 test chains. The moving-vehicle model is not built to predict dwell.
- **road group** — the fitted unit for road speed. The 15 graph classes map to three groups: **fast** (motorway, motorway_link, trunk, trunk_link), **arterial** (primary, primary_link, secondary, secondary_link), and **local** (busway, living_street, residential, road, tertiary, tertiary_link, unclassified). Every class in a group shares one lognormal rate distribution. Junction delay is a separate pseudo-class.
- **bucket, all-day model** — a bucket is one of 48 weekday/weekend × IST-hour cells (weekday Monday to Friday, hours 00 to 23). A bucket with fewer than 500 transitions is shrunk toward the all-day fit with weight `n / (n + 500)`. The all-day model is the single fit over all hours, and it is the only model the site ships. Of the 48 buckets, 15 are non-empty, 13 have at least 1,000 transitions, and 34 are thin (fewer than 500).
- **locked, latent observation** — two ways the fit handles path ambiguity. If the shortest candidate costs at most 50% of the second shortest, the transition is *locked*: that path gets probability 1. Otherwise it is *latent*: the observed time is a uniform mixture over its K candidates, and EM splits credit among them. The shipped fit has 95,454 locked and 46,306 latent transitions.
- **old table (baseline)** — the fixed hand-picked cost table used before fitting: fast 45, arterial 36, local 10 km/h, plus 14 s per edge portion. It is never fitted. Validation scores it on the same chains and the same matched paths as the new model.
- **gate** — a pass/fail threshold fixed in the spec before results are seen. Failing gates are recorded, not relaxed. Held-out validation passes; the estimate speed band and car check fail. See [Honest failures](validation/README.md#honest-failures).

## References

Papers implemented:

1. **Newson, P. & Krumm, J. (2009).** "Hidden Markov map matching through noise and sparseness." *Proceedings of the 17th ACM SIGSPATIAL International Conference on Advances in Geographic Information Systems*, 336–343. [doi:10.1145/1653771.1653818](https://doi.org/10.1145/1653771.1653818). Map matching: candidate states, Gaussian emission, exponential transition, Viterbi.
2. **Hunter, T., Herring, R., Abbeel, P. & Bayen, A. (2009).** "Path and travel time inference from GPS probe vehicle data." *NIPS 2009 Workshop on Analyzing Networks and Learning with Graphs*. [PDF](https://snap.stanford.edu/nipsgraphs2009/papers/hunter-paper.pdf). EM over candidate paths for travel times; adapted here to three road groups plus a junction pseudo-class.
3. **Fenton, L. F. (1960).** "The sum of log-normal probability distributions in scatter transmission systems." *IRE Transactions on Communications Systems*, 8(1), 57–67. [doi:10.1109/TCOM.1960.1097606](https://doi.org/10.1109/TCOM.1960.1097606). The moment-matching approximation referred to here as Fenton–Wilkinson.
4. **Dijkstra, E. W. (1959).** "A note on two problems in connexion with graphs." *Numerische Mathematik*, 1(1), 269–271. [doi:10.1007/BF01386390](https://doi.org/10.1007/BF01386390). Shortest paths for map matching, candidate paths and queries.
5. **Boeing, G. (2017).** "OSMnx: New methods for acquiring, constructing, analyzing, and visualizing complex street networks." *Computers, Environment and Urban Systems*, 65, 126–139. [doi:10.1016/j.compenvurbsys.2017.05.004](https://doi.org/10.1016/j.compenvurbsys.2017.05.004). Used only to build the original OpenStreetMap graph.

Data and software:

- **OpenStreetMap contributors.** Road network and venue data, available under the Open Database License (ODbL). [openstreetmap.org/copyright](https://www.openstreetmap.org/copyright) · [ODbL](https://opendatacommons.org/licenses/odbl/).
- **OpenFreeMap** ([openfreemap.org](https://openfreemap.org/)) for basemap tiles, and **MapLibre GL JS 4.7.1** ([maplibre.org](https://maplibre.org/)) for drawing the main map. Neither is loaded by this README.
- **BMTC bus location feed.** Polled by the project's own poller into seven daily files (11–18 December 2026) and snapshotted for the release. The snapshot is frozen; the live poller is separate.

Related work that is not implemented here, such as graph-neural-network ETA models or commercial routing services, is not used for any number in these docs. The old table is this project's own hand-picked baseline, not a published method.

The number sources are `data/validation.json`, `data/model_report.json`, `data/car_check.json`, `data/parity.json` and `data/matched/report.json`. The [acceptance script](ACCEPTANCE.md) lists the commands that produce them.
