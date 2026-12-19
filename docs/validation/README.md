# 3. Validation: what was held out, and what failed

[← 2. Travel-time model](../travel-time-model/README.md) · [How it works](../README.md) · [Terms](../README.md#terms) · Next: [4. Queries and the browser →](../browser/README.md)

The validation question is narrow: given the time a bus actually took over a chain of fixes and the path the matcher says it took, how close is the model's predicted time? Every number on this page comes from one held-out run, `data/validation.json`. The thresholds were set before the run and were not changed afterward.

## Split by vehicle, then refit on train only

There are 979 vehicles with matched fixes. They are sorted and shuffled with a fixed seed (42): the first 881 are train and the remaining 98 are test, with zero vehicle overlap. Chains from the same bus never appear on both sides.

Validation does not score the shipped model, because the shipped model used all vehicles. It refits the same 8-parameter EM procedure on train vehicles only: 125,549 fitting transitions after dropping 417 teleports from 125,966 train transitions. That refit runs 20 iterations and raises the log-likelihood from −1,298,286.84 to −671,892.56 with maximum decrease 0. The test side has 1,180 primary chains from 89 of the 98 test vehicles (the other 9 test vehicles have no qualifying chain).

## What gets scored

For a test chain `i`, the observed time `O_i` is the last fix time minus the first fix time. The predicted time `P_i` is the cost of that same chain's matched path: sum `length_m × sec_per_m[class] + junction_s` over every traversed edge portion under the train-only model. The old table is summed over exactly the same portions and edge classes. There is no car scale and no re-routing. The chain and path definitions are in [Terms](../README.md#terms) and [the model README](../travel-time-model/README.md).

```text
MAPE  = (100 / n) × Σ |P_i − O_i| / O_i
MAE   = (1 / n) × Σ |P_i − O_i|, converted to minutes
bias  = 100 × (Σ P_i − Σ O_i) / Σ O_i
```

MAPE weights every chain equally in relative error, so short chains are not drowned out by long ones. MAE is in minutes. Bias is signed and aggregate, so it answers whether the model is systematically too high or too low across the test set.

Held-out primary chains: 1,180 chains, matched-path prediction, train-only fit vs old table.

| Metric | New model | Old table | Gate | Result |
| --- | ---: | ---: | --- | --- |
| MAPE | **24.728%** | 59.204% | ≤ 25% | PASS |
| MAE | **2.9357 min** | 6.9296 min | ≤ 3.5 min | PASS |
| Bias | **+3.963%** | +44.676% | abs ≤ 10% | PASS |
| Median abs. error | 2.0042 min | 4.2835 min | — | — |
| Total predicted vs observed | 16,210.30 vs 15,592.38 min | 22,558.43 vs 15,592.38 min | — | — |

All gating checks pass: vehicle overlap is 0, there are 1,180 test chains (at least 500), MAPE is under 25%, MAE is under 3.5 minutes, absolute bias is under 10%, all numbers are finite, and the old table is 139.42% relatively worse on MAPE. The old table is too slow: it predicts 22,558.43 minutes for trips that took 15,592.38, a +44.676% bias. The new model predicts 16,210.30 minutes, +3.963% high.

## Why matched path is primary, and what the diagnostics say

The first version of this validation scored each chain by re-routing between its first and last snapped fix with the shortest path. That was the wrong question: a bus does not drive the shortest car route between two points. Dropping detours made the model predict a total of 12,954.03 minutes against 15,592.38 observed, a −16.921% bias, even though MAPE happened to look slightly better (24.195%). The matched-path definition uses the path the matcher already inferred and gives the honest aggregate bias. The shortest-path version stays in `validation.json` as a non-gating diagnostic, and both the new model and the baseline are always scored on the same paths.

- **Shortest-path reroute (diagnostic, 1,180 chains):** new MAPE 24.195%, MAE 3.2777 min, bias −16.921%; old table 37.335%, 4.3355 min, −1.445%.
- **Literal fixes-only chains (diagnostic, 615 chains):** new MAPE 45.747%, MAE 21.3576 min, bias −51.424%; old table 43.188%, 20.2098 min, −45.385%. These runs include bus-stop dwell, which a moving-vehicle model does not predict, so this is reported for transparency and does not gate.

## Honest failures

Two gates fail. Neither was clamped, relaxed, or re-tuned after the run. The values below are what the pipeline wrote.

### `ESTIMATE: FAIL`: the local group's speed is outside its band

The fit's own sanity check expects each road group's median free-flow speed to land in a preset band. Free-flow here means `3.6 × exp(-mu_g)`, the median of the road-rate distribution, without the per-portion junction delay. The local group lands above its band:

| Group | OSM classes | Median free-flow speed | Spec band | Result |
| --- | --- | ---: | --- | --- |
| fast | motorway, motorway_link, trunk, trunk_link | 30.737 km/h | 30–80 km/h | PASS |
| arterial | primary, primary_link, secondary, secondary_link | 29.079 km/h | 15–50 km/h | PASS |
| local | busway, living_street, residential, road, tertiary, tertiary_link, unclassified | 39.601 km/h | 8–30 km/h | **FAIL** |

Everything else in the estimate check passes: 20 EM iterations, log-likelihood −1,484,274.14 to −758,022.29 with maximum decrease 0, all numbers finite, 13 buckets with at least 1,000 transitions, every thin bucket shrunk, and 141,760 fitting transitions. The failing value was left alone. Why? The probes are buses on a coarse road grouping, the local group mixes tertiary roads with residential streets, and the reported speed excludes the junction delay that every edge portion pays. A bus on a tertiary road can post a higher free-flow rate than a bus on a crowded arterial. The model is not a car free-flow model, and the next check shows what that costs.

### `CAR CHECK: FAIL`: five car trips, and one scale factor does not rescue it

Five Google Maps car trips are an external check. They are never used for training. For each trip, the check fits one global multiplicative car scale on the other four trips using the geometric mean of Google time over model raw time, then predicts the held-out trip as `scale × model_raw`. The prediction uses the model's all-day shortest-path time. The old table is shown without any scale.

| Trip | Google (min) | Model raw (min) | LOOCV prediction (min) | Signed error (min) | Old table (min) |
| --- | ---: | ---: | ---: | ---: | ---: |
| Bookshop → Phoenix Whitefield | 60 | 33.06 | 30.97 | −29.0 | 38.36 |
| Forum → Infosys E City | 42 | 31.98 | 32.48 | −9.5 | 37.00 |
| Orion Mall → Airport T1 | 62 | 80.17 | 92.95 | +30.9 | 61.35 |
| Esteem Hebbal → Prestige TP | 61 | 53.19 | 55.89 | −5.1 | 52.58 |
| Jayanagar 4th B → Manyata TP | 35 | 52.95 | 63.85 | +28.8 | 66.05 |

- LOOCV MAPE is **42.356%** against a gate of 25%: **FAIL**.
- Worst absolute error is **30.947 min** against a gate of 20 min: **FAIL**.
- The new model is no worse than the old table on only **2 of 5** trips (Esteem and Jayanagar), against a gate of at least 3: **FAIL**.
- For reference, the old table's MAPE is 30.302% and its worst error is 31.047 min. The full-fit car scale is 1.0692, informational only.

The errors go in both directions: the model is 29.0 minutes short on Bookshop to Phoenix Whitefield and 30.9 minutes long on Orion Mall to Airport T1. One global car scale cannot fix that, and the old table happens to be closer on three of five trips. This is a real external-validity failure for using bus probes as a stand-in for car travel, not something to average away.

### Two earlier bugs that changed the method

Two earlier bugs are worth knowing about. First, the original M-step **allocated each class a share of time without dividing by that class's length**, so it updated rates in a way that let whichever group started largest take over while the log-likelihood kept increasing. The current M-step maximises the observed-data likelihood directly with BFGS and checks monotonicity after every iteration. Second, the original validation **re-routed each chain between its endpoints** instead of following the matched path, which is the −16.921% bias described above. Both fixes are in the code that produced the numbers on this page.

---

Previous: [2. Travel-time model](../travel-time-model/README.md) · Next: [4. Queries and the browser →](../browser/README.md)
