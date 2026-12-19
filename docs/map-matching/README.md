# 1. Map matching: from noisy pings to a road path

[← How it works](../README.md) · [Terms](../README.md#terms) · Next: [2. Travel-time model →](../travel-time-model/README.md)

The first job is to decide which road each ping came from and how the bus moved between pings. Snapping each ping to the nearest road is not enough: near a junction or a flyover the nearest edge can be the wrong one, and one bad ping can jump to a parallel road. [Newson & Krumm (2009)](../README.md#references) treat the problem as a hidden Markov model, so the whole sequence of roads is chosen together.

## The hidden states are candidate road edges

For each ping, take the road edges within 100 m and keep the 6 closest. The hidden state at that ping is one of those candidate edges, at a particular position along it. The ping itself is a noisy observation of that state. A path through the trellis picks one candidate per ping, and the transitions between pings must be connected by roads.

![A trellis of candidate roads for three successive pings](../diagrams/hmm.svg)

*Figure 2. A three-ping trellis. Each ping can be explained by several candidate edges. Viterbi picks one candidate per ping so the sum of emission and transition scores is as large as possible. The dashed vertical lines are the emission comparisons for that ping's candidates.*

## Two scores: fit the road, and fit the trip

- **Emission: is this candidate close to the ping?** The score is a Gaussian on the map distance `d` from the ping to the candidate edge, with `sigma = 15 m`. In log terms it is `-0.5 * (d / 15)^2`, so 15 m off costs about half a nat and 30 m off costs about two nats.
- **Transition: is this move plausible on roads?** Let `d_route` be the road distance from the previous candidate to the current one (from an A* search on the graph) and `d_line` the straight-line distance between them. The log score is `-|d_route - d_line| / 30` metres, an exponential penalty with `beta = 30 m`. A move that needs a long detour for a short straight line scores badly; a move along a straight road scores near zero.
- **Viterbi picks the sequence.** It maximises the sum of emission and transition scores over all candidate sequences, keeping back-pointers as it goes. The result is one chosen edge (and position) per ping, so the road path between consecutive fixes is filled in rather than guessed after the fact.

A track is split when the GPS gap exceeds 300 s, when a ping has no candidate within 100 m, or when no candidate route connects to the previous ping, because there is no reliable way to connect across that break. The transition penalty does not use the elapsed time; time is used to split tracks and, later, to filter which matched pairs become transitions.

## What this repo emits

The matcher runs on the parsed `gps_time` axis in IST, not on poll time, and uses cached A* route distances between candidate edges. A **transition** is emitted for each consecutive pair of matched fixes inside a track when the GPS gap is 20 to 300 s and the route is at least 60 m long. Each transition carries the observed seconds, the implied speed `length_m / dt * 3.6`, the edge portions, and the matched path endpoints.

On the snapshot:

- **293,017 fixes** from 298,588 pings, a 98.13% match rate.
- Median snap distance **4.49 m** (90th percentile 27.77 m).
- Route-to-straight ratio median **1.0023** (90th percentile 1.1563). A ratio near 1 means the chosen road route is almost as direct as the straight line between pings.
- **142,220 transitions**, with no zero or negative durations.

Of those transitions, 460 imply more than 90 km/h and are treated as teleports, leaving 141,760 fitting transitions from 947 vehicles. The transitions file still contains all 142,220; the filter is applied when building the model and chains.

## From fixes to chains

Before validation builds chains, it collapses repeated fixes with the same vehicle and `gps_time`, keeping the first row in a stable sort by vehicle and time. That turns 293,017 fix rows into 222,423 unique fixes (70,594 repeated rows in 43,336 duplicate groups).

The primary unit is the transition-linked **chain**: at least five consecutive collapsed fixes from one vehicle where every consecutive pair is a non-teleport emitted transition and every gap is at most 180 s. Teleports, gaps over 180 s, or pairs with no emitted transition break a run. Because every pair is a real transition with a matched path, the whole chain has a matched path, and the observed duration is simply the last fix time minus the first. This gives 10,139 chains from 883 vehicles. The looser fixes-only runs that keep bus dwell are reported separately as a diagnostic, never as a gate; see [the literal chain definition](../README.md#terms) and [validation diagnostics](../validation/README.md#why-matched-path-is-primary-and-what-the-diagnostics-say).

---

Next: [2. Travel-time model: fitting rates from sparse, ambiguous paths →](../travel-time-model/README.md)
