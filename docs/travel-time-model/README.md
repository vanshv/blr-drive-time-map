# 2. Travel-time model: fitting rates from sparse, ambiguous paths

[← 1. Map matching](../map-matching/README.md) · [How it works](../README.md) · [Terms](../README.md#terms) · Next: [3. Validation →](../validation/README.md)

Map matching leaves us with 142,220 transitions, each with an observed duration and a matched path. We want one static cost for each road group and one cost for each traversed edge portion. Two things make that awkward. First, 15 road classes and 48 hour buckets are too many separate speeds to estimate reliably. Second, because pings are about 90 seconds apart, more than one road path can look plausible between two fixes, so the path itself is partly unknown. [Hunter, Herring, Abbeel & Bayen (2009)](../README.md#references) handle that second problem with EM over candidate paths. This repo adapts their model to three road groups plus a junction pseudo-class and lognormal times summed by the Fenton–Wilkinson approximation.

## One edge portion costs a random amount of time

For an edge portion of length `L` in road group `g`, the model says

```text
time(edge portion) = L × R_g + J

R_g ~ LogNormal(mu_g, sigma_g²)     seconds per metre
J   ~ LogNormal(mu_J, sigma_J²)     seconds, charged once per edge portion
```

`R_g` and `J` are independent, and different edge portions get independent draws. There are eight fitted scalars: `mu` and `sigma` for each of fast, arterial and local, plus `mu_J` and `sigma_J`. All named classes in a group share the same pair, and a path's time is the sum over its edge portions. The group members are listed under [road group](../README.md#terms).

For a point prediction, use the mean of each random term: `E[R_g] = exp(mu_g + sigma_g² / 2)` and `E[J] = exp(mu_J + sigma_J² / 2)`. Those are the quantities stored as `sec_per_m` and `junction_s` in `model.json`. The speed usually quoted in reports is different: `3.6 × exp(-mu_g)` is the *median* speed of the rate distribution. Because a lognormal distribution is skewed, the mean rate is above the median rate whenever `sigma > 0`. For the local group, the reported median is 39.601 km/h, while the mean rate used for prediction, 0.10147 s/m, corresponds to about 35.5 km/h before junction delays.

All-day fit: 141,760 transitions from 947 vehicles after dropping 460 teleports (`data/model_report.json`).

| Term | Covers | Value reported | Used in a prediction |
| --- | --- | ---: | ---: |
| fast | motorway, motorway_link, trunk, trunk_link | 30.737 km/h median | 0.13065 s/m |
| arterial | primary, primary_link, secondary, secondary_link | 29.079 km/h median | 0.12514 s/m |
| local | busway, living_street, residential, road, tertiary, tertiary_link, unclassified | 39.601 km/h median | 0.10147 s/m |
| junction J | one per traversed edge portion | 7.4909 s mean; sigmaJ 1.4931 | 7.4909 s per portion |

The local row having the highest median speed is not a typo. The fit is not constrained to make motorways faster than residential streets, and the local group includes tertiary roads; the probes are buses, not cars. The junction delay also matters: on a 100 m edge, 7.4909 s is a large surcharge next to a 10 to 13 s road time. That is one reason the fitted free-flow speeds look high while full-trip predictions come out lower. The local value also fails a sanity band in the spec, and that failure is kept; see [Honest failures](../validation/README.md#honest-failures).

## Adding lognormals: the Fenton–Wilkinson approximation

A sum of independent lognormal variables is not lognormal, so there is no closed-form density for a path's time. The model uses the standard moment match, often called the Fenton–Wilkinson approximation ([Fenton, 1960](../README.md#references)). For a candidate path, add up the means and variances of its independent pieces:

```text
m = Σ_j ( L_j × E[R_g(j)] + E[J] )
v = Σ_j ( L_j² × Var(R_g(j)) + Var(J) )

S² = ln(1 + v / m²)
M  = ln(m) − S² / 2
```

Then the path time is treated as `LogNormal(M, S²)`, and `f_p(dt)` is that density evaluated at the observed duration `dt`. Matching the first two moments is an approximation, not an identity, but it is cheap and keeps the whole path as one distribution instead of a convolution.

## Ambiguous paths: candidates, locks, latent variables

Each transition gets up to four **candidate paths**: shortest paths between its two matched endpoints, with the map matcher's **matched path** always included. Their costs are sorted once under the fixed initial table (fast 45, arterial 28, local 15 km/h; junction 14 s). Candidate generation and locking never use fitted values, so the candidates cannot drift toward whatever the current parameters happen to like.

- **Locked.** If there is one candidate, or the shortest candidate costs at most 50% of the second shortest, the path is considered settled. The observation contributes `log f_shortest(dt)`.
- **Latent.** Otherwise all K candidates remain possible. The observation contributes `log((1/K) Σ_p f_p(dt))`, a uniform mixture over the K candidates. The data tells us how long the trip took, not which candidate was driven.

EM now alternates two steps. The **E-step** works out, under the current eight parameters, the responsibility of each candidate path for each latent transition: how much of the observed time should that path explain? The **M-step** adjusts the eight parameters to maximise the expected log-likelihood under those soft assignments. It uses deterministic BFGS with an analytic gradient, starts from the previous parameters, and keeps the old state as a fallback. After each outer iteration the actual observed-data log-likelihood is evaluated and guarded against any decrease. There are 20 outer iterations.

![From one transition to a mixture likelihood and an EM update of eight parameters](../diagrams/em-steps.svg)

*Figure 3. The fitting loop for one transition. The likelihood never sees a single hard path for a latent transition. Instead, EM averages over the candidate paths weighted by how well each explains the observed time under the current parameters.*

On the 141,760 fitting transitions, the shipped all-day fit runs 20 iterations and raises the observed log-likelihood from −1,484,274.14 to −758,022.29. The maximum decrease between iterations is 0 and every parameter is finite. Of the 141,760 transitions, 95,454 (67.33%) are locked and 46,306 (32.67%) are latent, with a mean of 3.18 candidate paths per transition. Each of the 48 weekday/weekend × IST-hour buckets is then fitted in the same grouped form; buckets with fewer than 500 transitions are shrunk toward all-day, and thin classes inside a bucket are shrunk the same way. The 34 thin buckets are all marked `shrunk: true` in the reports, and the site only uses the all-day model.

---

Previous: [1. Map matching](../map-matching/README.md) · Next: [3. Validation →](../validation/README.md)
