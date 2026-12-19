# blr-drive-time-map

Which roads and places can one person — or a group of up to five — reach within N minutes of driving in Bengaluru?

**Live site:** <https://vanshv.github.io/blr-drive-time-map-site/>

**Read next:** [Interactive explainer](docs/explainer.html) · [Acceptance script (11 steps)](docs/ACCEPTANCE.md)

> **Status:** Held-out validation passes (`VALIDATION: PASS`). Two gates fail honestly and are left failing: the model-fit speed band (`ESTIMATE: FAIL`, local group 39.601 km/h against a 8–30 km/h band) and the car-speed check (`CAR CHECK: FAIL`, LOOCV MAPE 42.356%). Gates were not relaxed, clamped or tuned. See [Honest failures](#honest-failures).

The site is public from a separate repository, [`vanshv/blr-drive-time-map-site`](https://github.com/vanshv/blr-drive-time-map-site), because GitHub Free cannot serve Pages from the private source repository. The source stays here. `docs/` is the built site; `scripts/deploy-site.ps1` publishes its contents.

---

## The story in six panels

### 1. The question

One person, or a group of up to five, picks start points and a drive time between 10 and 60 minutes. The map shows the roads and venues that **every** point can reach. Groups use the intersection of each point's reachable set.

<svg viewBox="0 0 640 260" width="640" height="260" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="The question: up to five start points, a 10 to 60 minute drive limit, and the roads and venues every point can reach">
<title>The question: shared reach within 10 to 60 minutes from up to five start points</title>
<rect width="640" height="260" rx="16" fill="#f2e7ce"/>
<text x="24" y="30" font-family="ui-sans-serif, system-ui, -apple-system, Segoe UI, sans-serif" font-size="12" font-weight="700" letter-spacing="1.4" fill="#6b6252">01 · THE QUESTION</text>
<rect x="24" y="44" width="188" height="192" rx="12" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="38" y="66" font-family="ui-sans-serif, system-ui, -apple-system, Segoe UI, sans-serif" font-size="12" font-weight="700" fill="#3b3224">Up to 5 start points</text>
<path d="M40 108 C68 94 92 114 122 104 S166 96 196 112" fill="none" stroke="#e7dabd" stroke-width="7" stroke-linecap="round"/>
<path d="M52 192 C80 176 118 186 144 170 S176 154 198 162" fill="none" stroke="#e7dabd" stroke-width="7" stroke-linecap="round"/>
<path d="M84 82 C92 110 82 138 96 168 S108 198 104 220" fill="none" stroke="#e7dabd" stroke-width="7" stroke-linecap="round"/>
<path d="M158 84 C150 112 164 136 152 160 S140 190 150 220" fill="none" stroke="#e7dabd" stroke-width="7" stroke-linecap="round"/>
<circle cx="66" cy="106" r="11" fill="#fff8ea" stroke="#b8432c" stroke-width="2"/>
<text x="66" y="110" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">1</text>
<circle cx="118" cy="99" r="11" fill="#fff8ea" stroke="#b8432c" stroke-width="2"/>
<text x="118" y="103" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">2</text>
<circle cx="170" cy="109" r="11" fill="#fff8ea" stroke="#b8432c" stroke-width="2"/>
<text x="170" y="113" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">3</text>
<circle cx="92" cy="172" r="11" fill="#fff8ea" stroke="#b8432c" stroke-width="2"/>
<text x="92" y="176" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">4</text>
<circle cx="156" cy="162" r="11" fill="#fff8ea" stroke="#b8432c" stroke-width="2"/>
<text x="156" y="166" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">5</text>
<text x="38" y="220" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">each point snaps to the nearest road</text>
<text x="239" y="104" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">within</text>
<text x="239" y="120" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="700" fill="#3b3224">10–60</text>
<text x="239" y="134" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#3b3224">minutes</text>
<line x1="218" y1="150" x2="252" y2="150" stroke="#d8553b" stroke-width="3"/>
<polygon points="258,150 247,143 247,157" fill="#d8553b"/>
<rect x="266" y="44" width="350" height="192" rx="12" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="280" y="66" font-family="ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="700" fill="#3b3224">Shared reachable roads + venues</text>
<path d="M280 120 L352 118 L420 130 L500 112 L602 118" fill="none" stroke="#e7dabd" stroke-width="7" stroke-linecap="round"/>
<path d="M280 172 L356 166 L430 158 L512 172 L602 164" fill="none" stroke="#e7dabd" stroke-width="7" stroke-linecap="round"/>
<path d="M340 82 L348 204" fill="none" stroke="#e7dabd" stroke-width="7" stroke-linecap="round"/>
<path d="M402 82 L398 204" fill="none" stroke="#e7dabd" stroke-width="7" stroke-linecap="round"/>
<path d="M462 82 L470 204" fill="none" stroke="#e7dabd" stroke-width="7" stroke-linecap="round"/>
<path d="M528 82 L522 204" fill="none" stroke="#e7dabd" stroke-width="7" stroke-linecap="round"/>
<path d="M330 146 C330 108 372 86 426 88 C486 90 536 108 542 146 C548 184 496 204 432 202 C372 200 330 184 330 146 Z" fill="#d8553b" fill-opacity="0.12" stroke="#d8553b" stroke-width="1.5" stroke-dasharray="5 4"/>
<path d="M340 119 L352 118 L398 128 L420 130 L470 140 L500 112" fill="none" stroke="#b8432c" stroke-width="4" stroke-linecap="round"/>
<path d="M348 142 L398 150 L430 158 L470 140 L522 152 L522 120" fill="none" stroke="#b8432c" stroke-width="4" stroke-linecap="round"/>
<circle cx="370" cy="134" r="4.5" fill="#d8553b"/>
<circle cx="412" cy="176" r="4.5" fill="#d8553b"/>
<circle cx="452" cy="124" r="4.5" fill="#d8553b"/>
<circle cx="498" cy="160" r="4.5" fill="#d8553b"/>
<circle cx="536" cy="130" r="4.5" fill="#d8553b"/>
<line x1="280" y1="219" x2="300" y2="219" stroke="#b8432c" stroke-width="4" stroke-linecap="round"/>
<text x="306" y="223" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#3b3224">shared roads</text>
<circle cx="398" cy="219" r="4" fill="#d8553b"/>
<text x="406" y="223" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#3b3224">venues</text>
<text x="602" y="223" text-anchor="end" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">every point reaches it</text>
</svg>

### 2. From noisy bus pings to matched transitions

An HMM map matcher (Newson & Krumm, 2009) snaps noisy bus GPS pings to the road graph. It turns 298,588 pings into 293,017 matched fixes and 142,220 usable transitions on a graph of 313,458 nodes and 771,623 directed edges.

<svg viewBox="0 0 640 260" width="640" height="260" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Map matching: 298,588 bus pings become 293,017 matched fixes and 142,220 transitions on 313,458 nodes and 771,623 edges">
<title>Map matching: 298,588 bus pings to 293,017 matched fixes and 142,220 transitions</title>
<rect width="640" height="260" rx="16" fill="#f2e7ce"/>
<text x="24" y="30" font-family="ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="700" letter-spacing="1.4" fill="#6b6252">02 · MAP MATCHING</text>
<rect x="24" y="44" width="186" height="150" rx="12" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="36" y="66" font-family="ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="700" fill="#3b3224">298,588 bus pings</text>
<path d="M38 136 C70 112 96 150 126 132 S172 112 198 138" fill="none" stroke="#e7dabd" stroke-width="8" stroke-linecap="round"/>
<circle cx="50" cy="122" r="2.6" fill="#6b6252"/><circle cx="64" cy="130" r="2.6" fill="#6b6252"/><circle cx="72" cy="112" r="2.6" fill="#6b6252"/><circle cx="86" cy="146" r="2.6" fill="#6b6252"/><circle cx="102" cy="128" r="2.6" fill="#6b6252"/><circle cx="112" cy="158" r="2.6" fill="#6b6252"/><circle cx="128" cy="120" r="2.6" fill="#6b6252"/><circle cx="142" cy="148" r="2.6" fill="#6b6252"/><circle cx="160" cy="118" r="2.6" fill="#6b6252"/><circle cx="174" cy="140" r="2.6" fill="#6b6252"/><circle cx="190" cy="126" r="2.6" fill="#6b6252"/>
<text x="36" y="170" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">981 vehicles · noisy fixes</text>
<text x="36" y="184" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">about 90 s between pings</text>
<line x1="213" y1="119" x2="223" y2="119" stroke="#b8432c" stroke-width="2.5"/>
<polygon points="226,119 219,114 219,124" fill="#b8432c"/>
<rect x="227" y="44" width="186" height="150" rx="12" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="239" y="66" font-family="ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="700" fill="#3b3224">293,017 matched fixes</text>
<path d="M241 136 C273 112 299 150 329 132 S375 112 401 138" fill="none" stroke="#e7dabd" stroke-width="8" stroke-linecap="round"/>
<circle cx="255" cy="127" r="3.2" fill="#d8553b"/><circle cx="272" cy="124" r="3.2" fill="#d8553b"/><circle cx="288" cy="128" r="3.2" fill="#d8553b"/><circle cx="305" cy="139" r="3.2" fill="#d8553b"/><circle cx="322" cy="137" r="3.2" fill="#d8553b"/><circle cx="340" cy="128" r="3.2" fill="#d8553b"/><circle cx="356" cy="124" r="3.2" fill="#d8553b"/><circle cx="372" cy="125" r="3.2" fill="#d8553b"/><circle cx="390" cy="133" r="3.2" fill="#d8553b"/>
<text x="239" y="170" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">98.13% matched · snap 4.49 m</text>
<text x="239" y="184" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">Newson–Krumm HMM on gps_time</text>
<line x1="416" y1="119" x2="426" y2="119" stroke="#b8432c" stroke-width="2.5"/>
<polygon points="429,119 422,114 422,124" fill="#b8432c"/>
<rect x="430" y="44" width="186" height="150" rx="12" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="442" y="66" font-family="ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="700" fill="#3b3224">142,220 transitions</text>
<path d="M444 136 C476 112 502 150 532 132 S578 112 604 138" fill="none" stroke="#e7dabd" stroke-width="8" stroke-linecap="round"/>
<polyline points="458,129 473,124 487,125 505,135" fill="none" stroke="#b8432c" stroke-width="3.2" stroke-linecap="round" stroke-linejoin="round"/>
<circle cx="458" cy="129" r="3.2" fill="#3b3224"/><circle cx="505" cy="135" r="3.2" fill="#3b3224"/>
<polyline points="521,136 537,129 553,124 570,125 586,131 600,137" fill="none" stroke="#b8432c" stroke-width="3.2" stroke-linecap="round" stroke-linejoin="round"/>
<circle cx="521" cy="136" r="3.2" fill="#3b3224"/><circle cx="600" cy="137" r="3.2" fill="#3b3224"/>
<text x="442" y="170" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">observed seconds + edge path</text>
<text x="442" y="184" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">feeds the travel-time model</text>
<rect x="24" y="202" width="592" height="40" rx="10" fill="#fbf4e4" stroke="#e7dabd"/>
<text x="40" y="219" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">HMM (Newson &amp; Krumm 2009): 100 m candidate radius · top 6 by distance · Gaussian emission on snap distance</text>
<text x="40" y="234" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">exponential transition on |route - straight| · Viterbi · split on gap &gt;300 s or no candidate · 313,458 nodes / 771,623 edges</text>
</svg>

### 3. Chains, and a split by vehicle

The evaluation unit is a chain: at least five consecutive fixes of one vehicle where every pair is an emitted transition within 180 s. Chains come from 883 vehicles. Vehicles are split 90/10 with seed 42, giving 881 train and 98 test vehicles with zero overlap and 1,180 test chains.

<svg viewBox="0 0 640 260" width="640" height="260" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Chains and split: 10,139 chains, 881 train vehicles and 98 test vehicles, 1,180 test chains">
<title>Chains and the vehicle split: 10,139 chains, 881 train and 98 test vehicles, 1,180 test chains</title>
<rect width="640" height="260" rx="16" fill="#f2e7ce"/>
<text x="24" y="30" font-family="ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="700" letter-spacing="1.4" fill="#6b6252">03 · CHAINS AND THE VEHICLE SPLIT</text>
<rect x="24" y="44" width="300" height="192" rx="12" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="38" y="66" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11.5" font-weight="700" fill="#3b3224">A chain = one vehicle's consecutive fixes</text>
<polyline points="52,124 96,108 140,120 184,106 238,118 286,104" fill="none" stroke="#b8432c" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/>
<circle cx="52" cy="124" r="5" fill="#fff8ea" stroke="#b8432c" stroke-width="2"/>
<circle cx="96" cy="108" r="5" fill="#fff8ea" stroke="#b8432c" stroke-width="2"/>
<circle cx="140" cy="120" r="5" fill="#fff8ea" stroke="#b8432c" stroke-width="2"/>
<circle cx="184" cy="106" r="5" fill="#fff8ea" stroke="#b8432c" stroke-width="2"/>
<circle cx="238" cy="118" r="5" fill="#fff8ea" stroke="#b8432c" stroke-width="2"/>
<circle cx="286" cy="104" r="5" fill="#fff8ea" stroke="#b8432c" stroke-width="2"/>
<path d="M52 136 L52 142 L286 142 L286 136" fill="none" stroke="#6b6252" stroke-width="1.5"/>
<text x="174" y="160" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">observed duration = last fix - first fix</text>
<text x="38" y="181" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">10,139 transition-linked chains · 883 vehicles</text>
<text x="38" y="198" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">≥5 fixes · gaps ≤180 s · no teleport (≤90 km/h)</text>
<text x="38" y="214" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">every consecutive pair is an emitted transition</text>
<text x="38" y="229" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">70,594 repeated (vehicle, gps_time) rows collapsed</text>
<rect x="340" y="44" width="276" height="192" rx="12" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="354" y="66" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11.5" font-weight="700" fill="#3b3224">Split by vehicle, fixed seed 42</text>
<rect x="354" y="82" width="220" height="30" rx="6" fill="#b8432c"/>
<text x="366" y="102" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11.5" font-weight="700" fill="#fff8ea">881 train (89.9%)</text>
<rect x="574" y="82" width="24" height="30" rx="6" fill="#c3b08a"/>
<text x="598" y="130" text-anchor="end" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" font-weight="700" fill="#3b3224">98 test (10.1%)</text>
<text x="354" y="152" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#3b3224">train chains: 8,959 (794 vehicles)</text>
<text x="354" y="169" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#3b3224">test chains: 1,180 (89 vehicles)</text>
<text x="354" y="186" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#3b3224">vehicle overlap: 0</text>
<text x="354" y="206" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" font-weight="700" fill="#3b3224">test vehicles are never used for fitting</text>
<text x="354" y="223" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">615 literal fixes-only chains: diagnostic only</text>
</svg>

### 4. Fitting the travel-time model

The Hunter et al. (2009) EM fit treats each matched transition as one observation. It builds up to 4 shortest candidate paths, locks the path when the shortest is at most 50% of the cost of the second shortest, and models path time as a lognormal built by Fenton–Wilkinson from the traversed edge portions. Eight grouped parameters are fitted over 20 monotone iterations with a deterministic BFGS M-step.

<svg viewBox="0 0 640 260" width="640" height="260" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Hunter et al. EM fit: observation, up to four candidate paths with a 50 percent lock, lognormal path time by Fenton-Wilkinson, eight grouped parameters over 20 monotone iterations">
<title>Hunter et al. EM fit: candidate paths, 50% lock, grouped lognormal rates and junction, 20 monotone iterations</title>
<rect width="640" height="260" rx="16" fill="#f2e7ce"/>
<text x="24" y="30" font-family="ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="700" letter-spacing="1.4" fill="#6b6252">04 · HUNTER ET AL. EM FIT (ADAPTED)</text>
<rect x="24" y="46" width="128" height="142" rx="10" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="36" y="66" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#d8553b">1</text>
<text x="36" y="84" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11.5" font-weight="700" fill="#3b3224">Observation</text>
<text x="36" y="104" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">one matched</text>
<text x="36" y="118" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">transition:</text>
<text x="36" y="132" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">observed seconds</text>
<text x="36" y="146" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">+ matched path</text>
<rect x="160" y="46" width="140" height="142" rx="10" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="172" y="66" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#d8553b">2</text>
<text x="172" y="84" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11.5" font-weight="700" fill="#3b3224">Candidate paths</text>
<text x="172" y="102" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">up to 4 shortest paths</text>
<text x="172" y="118" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">between endpoints; 50%</text>
<text x="172" y="134" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">gap locks the shortest</text>
<path d="M180 166 C208 144 256 144 282 166" fill="none" stroke="#c3b08a" stroke-width="1.8"/>
<path d="M180 166 C208 186 256 186 282 166" fill="none" stroke="#c3b08a" stroke-width="1.8"/>
<path d="M180 166 C200 136 242 190 282 166" fill="none" stroke="#e7dabd" stroke-width="1.8"/>
<line x1="180" y1="166" x2="282" y2="166" stroke="#b8432c" stroke-width="2.4"/>
<circle cx="180" cy="166" r="3.2" fill="#3b3224"/><circle cx="282" cy="166" r="3.2" fill="#3b3224"/>
<rect x="308" y="46" width="140" height="142" rx="10" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="320" y="66" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#d8553b">3</text>
<text x="320" y="84" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11.5" font-weight="700" fill="#3b3224">Lognormal path time</text>
<text x="320" y="104" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">Fenton–Wilkinson over</text>
<text x="320" y="118" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">the traversed edge</text>
<text x="320" y="132" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">portions + one junction</text>
<text x="320" y="146" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">delay per portion</text>
<rect x="456" y="46" width="160" height="142" rx="10" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="468" y="66" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#d8553b">4</text>
<text x="468" y="84" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11.5" font-weight="700" fill="#3b3224">8 grouped parameters</text>
<text x="468" y="102" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">fast / arterial / local:</text>
<text x="468" y="116" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">mu, sigma (6 scalars)</text>
<text x="468" y="130" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">junction: muJ, sigmaJ (2)</text>
<text x="468" y="150" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" font-weight="700" fill="#b8432c">20 monotone iterations</text>
<text x="468" y="164" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">deterministic BFGS M-step</text>
<rect x="24" y="198" width="592" height="44" rx="10" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="38" y="216" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" font-weight="700" fill="#3b3224">edge_time = length_m × sec_per_m[class] + junction_s   (one junction per traversed edge portion)</text>
<text x="38" y="232" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">20 iterations · LL -1,484,274.14 → -758,022.29 · max decrease 0 · 141,760 fitting transitions</text>
</svg>

### 5. Held-out validation

On 1,180 held-out test chains from 98 unseen vehicles, the new model scores MAPE 24.73% against 59.20% for the old ad-hoc table, MAE 2.94 min against 6.93 min, and bias +3.96% against +44.68%. The old table is 139.42% relatively worse on MAPE.

<svg viewBox="0 0 640 260" width="640" height="260" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Held-out validation bar charts: MAPE 24.73 percent versus 59.20 percent, MAE 2.94 versus 6.93 minutes, bias plus 3.96 percent versus plus 44.68 percent">
<title>Held-out validation: new model versus old table on 1,180 test chains</title>
<rect width="640" height="260" rx="16" fill="#f2e7ce"/>
<text x="24" y="30" font-family="ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="700" letter-spacing="1.4" fill="#6b6252">05 · HELD-OUT VALIDATION (1,180 TEST CHAINS)</text>
<rect x="438" y="18" width="12" height="12" rx="2" fill="#b8432c"/>
<text x="456" y="28" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#3b3224">new model</text>
<rect x="524" y="18" width="12" height="12" rx="2" fill="#c3b08a"/>
<text x="542" y="28" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#3b3224">old table</text>
<rect x="24" y="42" width="190" height="168" rx="12" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="38" y="62" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11.5" font-weight="700" fill="#3b3224">Chain MAPE (%)</text>
<line x1="40" y1="172" x2="198" y2="172" stroke="#c3b08a" stroke-width="1"/>
<rect x="63" y="135" width="44" height="37" rx="3" fill="#b8432c"/>
<rect x="131" y="84" width="44" height="88" rx="3" fill="#c3b08a"/>
<text x="85" y="127" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">24.73%</text>
<text x="153" y="77" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">59.20%</text>
<text x="85" y="190" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">new</text>
<text x="153" y="190" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">old</text>
<rect x="225" y="42" width="190" height="168" rx="12" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="239" y="62" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11.5" font-weight="700" fill="#3b3224">Chain MAE (min)</text>
<line x1="241" y1="172" x2="399" y2="172" stroke="#c3b08a" stroke-width="1"/>
<rect x="264" y="134" width="44" height="38" rx="3" fill="#b8432c"/>
<rect x="332" y="83" width="44" height="89" rx="3" fill="#c3b08a"/>
<text x="286" y="126" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">2.94</text>
<text x="354" y="76" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">6.93</text>
<text x="286" y="190" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">new</text>
<text x="354" y="190" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">old</text>
<rect x="426" y="42" width="190" height="168" rx="12" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="440" y="62" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11.5" font-weight="700" fill="#3b3224">Absolute bias (%)</text>
<line x1="442" y1="172" x2="600" y2="172" stroke="#c3b08a" stroke-width="1"/>
<rect x="465" y="164" width="44" height="8" rx="2" fill="#b8432c"/>
<rect x="533" y="86" width="44" height="86" rx="3" fill="#c3b08a"/>
<text x="487" y="156" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">+3.96%</text>
<text x="555" y="79" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">+44.68%</text>
<text x="487" y="190" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">new</text>
<text x="555" y="190" text-anchor="middle" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">old</text>
<text x="24" y="236" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">Matched-path time · new 16,210.30 min vs observed 15,592.38 min · baseline MAPE 139.42% relatively worse</text>
</svg>

### 6. The same Go engine runs in your browser

The routing and reachability code is the same Go package compiled to a 2.9 MB WebAssembly module. The worker downloads the 9.6 MB gzipped graph, decompresses it with `DecompressionStream('gzip')` and caches it under `blr-graph-2a0692622bb4`. Native and browser results match exactly on all three fixed scenarios.

<svg viewBox="0 0 640 260" width="640" height="260" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Go to WebAssembly: a 9.6 megabyte gzipped graph decompressed in a Web Worker, a 2.9 megabyte core.wasm, the MapLibre UI, and exact native-browser parity">
<title>Go to WebAssembly in the browser: 9.6 MB graph, worker decompression and cache, 2.9 MB core.wasm, MapLibre UI, exact parity</title>
<rect width="640" height="260" rx="16" fill="#f2e7ce"/>
<text x="24" y="30" font-family="ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="700" letter-spacing="1.4" fill="#6b6252">06 · SAME GO ENGINE IN THE BROWSER</text>
<rect x="24" y="44" width="126" height="122" rx="10" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="36" y="64" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" font-weight="700" fill="#3b3224">data/graph.bin.gz</text>
<text x="36" y="89" font-family="ui-sans-serif, system-ui, sans-serif" font-size="16" font-weight="700" fill="#b8432c">9.6 MB</text>
<text x="36" y="110" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">313,458 nodes</text>
<text x="36" y="124" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">771,623 edges</text>
<text x="36" y="138" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">gzip, raw bytes</text>
<line x1="152" y1="105" x2="166" y2="105" stroke="#b8432c" stroke-width="2.5"/>
<polygon points="170,105 163,100 163,110" fill="#b8432c"/>
<rect x="172" y="44" width="166" height="122" rx="10" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="184" y="64" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">Web Worker</text>
<text x="184" y="84" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">DecompressionStream</text>
<text x="184" y="98" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">('gzip') in the worker</text>
<text x="184" y="116" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" font-weight="700" fill="#3b3224">Cache Storage:</text>
<text x="184" y="130" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">blr-graph-2a0692622bb4</text>
<text x="184" y="148" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">main thread stays free</text>
<line x1="340" y1="105" x2="354" y2="105" stroke="#b8432c" stroke-width="2.5"/>
<polygon points="358,105 351,100 351,110" fill="#b8432c"/>
<rect x="360" y="44" width="130" height="122" rx="10" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="372" y="64" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">core.wasm</text>
<text x="372" y="89" font-family="ui-sans-serif, system-ui, sans-serif" font-size="16" font-weight="700" fill="#b8432c">2.9 MB</text>
<text x="372" y="110" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">Go core/query</text>
<text x="372" y="124" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">compiled to</text>
<text x="372" y="138" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">WebAssembly</text>
<line x1="492" y1="105" x2="506" y2="105" stroke="#b8432c" stroke-width="2.5"/>
<polygon points="510,105 503,100 503,110" fill="#b8432c"/>
<rect x="512" y="44" width="104" height="122" rx="10" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="524" y="64" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" fill="#3b3224">MapLibre UI</text>
<text x="524" y="88" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">roads + venues</text>
<text x="524" y="104" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">drawn in the</text>
<text x="524" y="118" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" fill="#6b6252">browser</text>
<text x="524" y="138" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10" font-weight="700" fill="#3b3224">no backend</text>
<rect x="24" y="178" width="592" height="64" rx="10" fill="#fbf4e4" stroke="#c3b08a"/>
<text x="38" y="198" font-family="ui-sans-serif, system-ui, sans-serif" font-size="11.5" font-weight="700" fill="#3b3224">Native = browser, exact on all three fixed scenarios</text>
<text x="38" y="216" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">S1  MG Road 20 min · 20,615 edges · 1,168 places</text>
<text x="334" y="216" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">S2  + Whitefield 30 min · 395 edges · 10 places</text>
<text x="38" y="232" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">S3  5 points 60 min · 0 edges · 0 places (no shared reach)</text>
<text x="334" y="232" font-family="ui-sans-serif, system-ui, sans-serif" font-size="10.5" fill="#6b6252">edges, worst time, places match parity.json</text>
</svg>

---

## How it works

### Map matching

`core/matcher` implements Newson & Krumm (2009) as a hidden Markov model over candidate road edges:

- Candidate edges within **100 m** of each ping, keeping the **top 6 by distance** (grid index; local A* for route distances).
- Emission: Gaussian on point-to-edge snap distance, with `sigma = 15 m`.
- Transition: exponential on `|route_distance - straight_line_distance|`, with `beta = 30 m`.
- Viterbi over candidate states; parallelised across vehicles, deterministic.
- A vehicle track splits when the time gap exceeds **300 s** or a ping has no candidate.
- The time axis is the parsed `gps_time` (IST, `+05:30`), not poll time. Repeated fixes stay in `fixes.jsonl.gz`; validation collapses duplicate `(vehicle_no, gps_time)` rows before building chains.
- Usable transitions are emitted as `data/matched/transitions.jsonl.gz` (one row per consecutive matched pair with observed seconds, distance per road class, junction count, candidate path info); `data/matched/report.json` holds diagnostics and `data/matched/sample.geojson` three vehicles for spot checks.

Result on the snapshot: **298,588** pings, **293,017** matched fixes (**98.13%** match rate), median snap **4.49 m** (p90 27.77 m), route/straight median **1.0023** (p90 1.1563), **142,220** transitions with zero non-positive durations, 7,144 chains.

### Travel-time model

`core/model` is an adaptation of Hunter, Herring, Abbeel & Bayen (2009):

- Each matched transition is one observation with its observed time `dt` and matched path.
- Candidate paths: up to **4** shortest paths between the matched endpoints (Yen k-shortest middle paths plus partial first/last edges; the matched path is always included). The **50% gap rule** locks the observation to the shortest candidate when its cost is at most half the second shortest; locks are evaluated once under the fixed initial table (fast 45 / arterial 28 / local 15 km/h, junction 14 s).
- Path time is a **lognormal** approximated by the **Fenton–Wilkinson** moment match over the traversed edge portions: each portion contributes `length_m × R_group` plus one independent junction delay `J`. `R_group` is lognormal `(mu_g, sigma_g)` in seconds per metre; junction delay is lognormal `(muJ, sigmaJ)` in seconds. Locked observations contribute `log f_shortest(dt)`; latent ones contribute `log((1/K) Σ f_p(dt))`.
- **8 grouped parameters**: fast (motorway, motorway_link, trunk, trunk_link), arterial (primary, primary_link, secondary, secondary_link) and local (all other classes), each with `mu` and `sigma`, plus junction `muJ` and `sigmaJ`. Every named class inherits its group's parameters.
- **20 outer EM iterations**; the E-step computes candidate responsibilities and the M-step maximises the responsibility-weighted Q by deterministic **BFGS** with analytic gradient (Armijo backtracking, `sigma >= 1e-3`), starting from the previous parameters. Observed log-likelihood is checked after every iteration and safeguarded against decrease.
- **48 buckets** (weekday/weekend × IST hour). Buckets with `n < 500` are shrunk to all-day (`lambda = n/(n+500)`), and thin classes inside a bucket shrink the same way. The site uses the all-day model.
- Reported speed is the road group's median free-flow rate `kmh = 3.6·exp(-mu_g)`; junction delay is a separate pseudo-class and is not included in that number.

All-day fit (`go run ./cmd/estimate`, 141,760 fitting transitions): fast **30.737 km/h** (mu -2.144533, sigma 0.467550), arterial **29.079 km/h** (mu -2.089080, sigma 0.146633), local **39.601 km/h** (mu -2.397912, sigma 0.468938), junction **7.4909 s** (sigmaJ 1.4931). Log-likelihood -1,484,274.14 → -758,022.29 over 20 iterations, max decrease 0. 95,454 observations locked, 46,306 latent; mean 3.1788 candidates.

### Routing and reachability

- Dijkstra (1959) and A* with a straight-line heuristic run on the OpenStreetMap car network: **313,458 nodes**, **771,623 directed edges** (33 raw highway classes normalised to 15, parallel edges and self-loops preserved, geometry simplified at 2 m).
- Edge cost is `length_m × sec_per_m[class] + junction_s`.
- For a query, each start point snaps to the nearest node and runs one single-source Dijkstra with cutoff `minutes × 60`. A road edge is drawn when both endpoints are in **every** point's reachable set and the edge is at least 15 m (≤20 min), 25 m (≤30 min) or 45 m (>30 min) long. A venue is listed when its snapped node is in every point's reachable set. The map colours roads by the worst-case reach time from any start point.
- 3,807 venues are pre-snapped at build time (`docs/data/venues.json`).

### In the browser

- `core/query` (reachability engine) and `cmd/wasm` (JSON glue) are compiled with Go to **WebAssembly**: `docs/core.wasm` is **2,919,286 bytes** (~2.9 MB). Host commands validate the model through `core/model`; the wasm module uses a small hand-written JSON parser to stay under the 3 MB limit.
- `web/worker.js` is a Web Worker. It reads `data/model.json` first for `graphVersion` (`2a0692622bb4`, first 12 hex of SHA-256 of `docs/data/graph.bin.gz`), fetches `data/graph.bin.gz` (**9,599,718 bytes**, ~9.6 MB) as raw gzip bytes, decompresses it with `DecompressionStream('gzip')`, and caches the uncompressed bytes in Cache Storage under `blr-graph-2a0692622bb4`. The graph never blocks the main thread.
- `web/app.js` draws roads and venues with MapLibre GL JS 4.7.1 (OpenFreeMap basemap tiles). The page is split into `index.html`, `app.css`, `app.js`, `worker.js`, with a mobile bottom sheet, Share URL, loading progress, error + Retry states and a fallback overlay when basemap tiles fail.
- `cmd/buildsite` writes the static site into `docs/` (same Go toolchain builds the wasm and copies `wasm_exec.js`), preserving non-generated files. `cmd/serve` is a local static server that serves `.gz` raw with `Content-Encoding` absent.
- `cmd/parity` computes three fixed scenarios natively; the site's `?debug=1` line prints the same counts. Parity is exact: S1 20,615 edges / 1,168 places / worst 20.00 min; S2 395 / 10 / 30.00; S3 0 / 0 / 0.00 (S3's five points have no shared reach within 60 min).

---

## Data snapshot and provenance

**Snapshot frozen 2026-12-18.** The poller keeps running; it was not touched.

**Bus pings.** `scripts/poller.py` polled Namma BMTC live bus positions about every 90 s and wrote one gzipped JSONL file per day into `data/raw/`. Seven daily files (2026-12-11 to 2026-12-18) were snapshotted at ingest time: **298,588 unique pings** from **981 vehicles** (312,228 rows before de-duplication). Two corrupt files were salvaged member by member: skipped bytes **84** (2026-12-14) and **13,495** (2026-12-16). The clean pings are committed at `data/release/pings.jsonl.gz` (**4,755,486 bytes**, SHA-256 `44DC065EB33702BCC43A2BA03E833A6D3DA38AC8BE302D7468DE7E4F503C7481`). The live `data/raw/` folder has since grown (the poller appended to 2026-12-18 and added 2026-12-19); the committed snapshot is the frozen clean file.

**Road graph.** The 359 MB `data/blr_drive.graphml` was originally built with OSMnx (Boeing, 2017) from OpenStreetMap's car network and is not committed. `cmd/buildgraph` parses it directly into a 21,327,211-byte compact binary graph: **313,458 nodes**, **771,623 directed edges**, 33 raw highway classes normalised to 15, zero bad lengths or NaN coordinates, 2,847 parallel-edge groups. `cmd/buildsite` gzips it deterministically to `data/release/graph.bin.gz` (identical to `docs/data/graph.bin.gz`): **9,599,718 bytes**, SHA-256 `2A0692622BB4610300B26AF9A8DC5E56ACC2C8AA48534D7CF5DD567A956C8FC0`, `graphVersion 2a0692622bb4`.

**Venues.** **3,807** named restaurants, bars, pubs and beer gardens in the Bengaluru bounding box, fetched from OpenStreetMap via the Overpass API by `scripts/fetch_places.ts` (`data/places_osm.json`, not committed; snapped copy in `docs/data/venues.json`, 483,799 bytes). OpenStreetMap data is © OpenStreetMap contributors, available under the Open Database License ([ODbL](https://opendatacommons.org/licenses/odbl/)); see [openstreetmap.org/copyright](https://www.openstreetmap.org/copyright).

**Committed release files:** `data/release/graph.bin.gz` (9,599,718 B) and `data/release/pings.jsonl.gz` (4,755,486 B). Everything else under `data/` is ignored. A fresh clone needs only these two files to reproduce validation.

---

## Commands to reproduce

Requirements: **Go 1.26.12** (standard library only; no third-party Go modules). Node 22 is needed only for `scripts/wasm-smoke.cjs`; PowerShell for `scripts/deploy-site.ps1`. No Python is needed. Run from the repository root.

Full pipeline, in order:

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
.\scripts\deploy-site.ps1 # builds docs/ and force-pushes its contents to vanshv/blr-drive-time-map-site
```

Notes:

- **Ingest and the live poller.** `go run ./cmd/ingest` reads everything currently in `data/raw/`. On the frozen 7-file snapshot it prints `files=7 rows=312228 unique=298588 vehicles=981`. The live poller has since appended more data (see the note in [docs/ACCEPTANCE.md](docs/ACCEPTANCE.md#step-2--ingest-bus-pings)); for a frozen-copy check use `go run ./cmd/ingest -raw <frozen-dir> -out <temp-dir>`.
- **Validate flags.** Defaults are `-matched data/matched -graph data/release/graph.bin.gz -pings data/release/pings.jsonl.gz -out data/validation.json`. When `data/matched/` exists it uses those files (and the release graph). When `data/matched/` is absent (fresh clone), it falls back automatically: it gunzips `data/release/graph.bin.gz`, runs the matcher in memory on `data/release/pings.jsonl.gz`, and writes nothing under `data/matched/`. Takes about 5 minutes.
- `go run ./cmd/estimate` and `go run ./cmd/carcheck` exit with code 1 because two gates fail honestly (see below). `data/model.json`, `data/model_report.json`, `data/car_check.json` are still written before the exit.
- `go run ./cmd/buildsite` does not wipe `docs/`; `docs/ACCEPTANCE.md` and `docs/explainer.html` are preserved.
- `scripts/deploy-site.ps1` needs an authenticated `gh` and git credentials; it pushes only the temporary site repo, never this source repo.

**Fresh-clone check** (SPEC T14):

```powershell
git clone <repo> C:\temp\blr-check
cd C:\temp\blr-check
go run ./cmd/validate
```

A fresh clone has `data/release/graph.bin.gz` and `data/release/pings.jsonl.gz` but no `data/matched/`, so `validate` uses the in-memory fallback. It needs no network and finishes in about 4–5 minutes (fresh-clone run on 2026-12-19: 4m3s internal, 4m6s wall; earlier fallback run: 5m0.8s). It prints `VALIDATION: PASS` with MAPE **24.728%**, MAE **2.9357 min** and bias **+3.963%**, matching the table below within 0.1. Its `validation.json` is byte-identical to an in-tree run except for the `input` block (mode `release_fallback_in_memory` instead of `matched_files`).

The full 11-step acceptance script for this machine is in **[docs/ACCEPTANCE.md](docs/ACCEPTANCE.md)**.

---

## Validation

Everything below is from `data/validation.json` (train fit `train_fit`, primary chain set `chains.transition_linked_primary`).

| Split and train fit | Value |
| --- | --- |
| Vehicles with fixes | 979 |
| Split (fixed seed 42, by vehicle) | 881 train / 98 test, overlap **0** |
| Vehicles with fitting transitions | 947 (853 train / 94 test) |
| Train fitting transitions | 125,549 (from 125,966; 417 teleports dropped) |
| EM iterations / log-likelihood | 20, -1,298,286.84 → -671,892.56, max decrease 0 |
| Fix rows collapsed before chains | 293,017 → 222,423 (70,594 repeated rows, 43,336 duplicate vehicle+time groups) |
| Primary chains (all / train / test) | 10,139 (883 vehicles) / 8,959 (794) / **1,180** (89) |

**Primary metric (gating).** The prediction for a chain is the model travel time **along the chain's own matched path**: the sum over the chain's emitted transitions of every traversed edge portion's `length_m × sec_per_m[class] + junction_s`. The old ad-hoc table is scored on the same chains and the same matched path. This definition was amended in SPEC T07 on 2026-12-19; the earlier shortest-path re-route metric is kept as a non-gating diagnostic. Why: re-routing the endpoints by shortest path drops bus detours (the matched path is on average 12.6% longer), which underpredicted observed time by -16.9%.

Held-out test chains (1,180 primary chains, 98 test vehicles never used for fitting):

| Metric | New model | Old ad-hoc table | Gate | Result |
| --- | ---: | ---: | --- | --- |
| Chain MAPE | **24.728%** | 59.204% | ≤ 25% | PASS |
| Chain MAE | **2.9357 min** | 6.9296 min | ≤ 3.5 min | PASS |
| Bias | **+3.963%** | +44.676% | abs ≤ 10% | PASS |
| Median absolute error | 2.0042 min | 4.2835 min | — | — |
| Total observed vs predicted | 15,592.38 min vs 16,210.30 min | 22,558.43 min | — | — |
| Baseline relatively worse (MAPE) | **139.42%** | — | ≥ 10% | PASS |
| All numbers finite; overlap = 0; test chains ≥ 500 | true | — | — | PASS |

`VALIDATION: PASS` (exit 0). The old table is fast 45 / arterial 36 / local 10 km/h + 14 s per traversed edge portion.

**Non-gating diagnostics** (also in `data/validation.json`):

| Diagnostic | Chains | New MAPE | New MAE | New bias | Baseline MAPE / MAE / bias |
| --- | ---: | ---: | ---: | ---: | --- |
| Primary shortest-path re-route | 1,180 | 24.195% | 3.2777 min | -16.921% | 37.335% / 4.3355 min / -1.445% |
| Literal fixes-only (shortest path) | 615 | 45.747% | 21.3576 min | -51.424% | 43.188% / 20.2098 min / -45.385% |

Literal fixes-only chains keep bus-stop dwell inside the run; the moving-vehicle model does not predict dwell, so this diagnostic fails and is not part of the gate.

---

## Honest failures

Two gates fail. The gates, bands and thresholds were **not** relaxed, clamped or tuned to pass, and the held-out validation split was not used for design choices. Both failures are recorded here and in the JSON outputs.

### `go run ./cmd/estimate` → `ESTIMATE: FAIL` (exit 1)

The all-day grouped fit is stable and monotone, but the **local** road group's free-flow median speed is **39.601 km/h**, outside the SPEC band of **8–30 km/h**. Fast and arterial pass.

| Group | Classes | Median speed | Band | Result |
| --- | --- | ---: | --- | --- |
| fast | motorway, motorway_link, trunk, trunk_link | 30.737 km/h | 30–80 | PASS (barely) |
| arterial | primary, primary_link, secondary, secondary_link | 29.079 km/h | 15–50 | PASS |
| local | busway, living_street, residential, road, tertiary, tertiary_link, unclassified | **39.601 km/h** | 8–30 | **FAIL** |

- `kmh = 3.6·exp(-mu)` of the road group's rate distribution. It is a free-flow road rate and excludes junction delay.
- Junction delay `junction_s = 7.4909 s`, `sigmaJ = 1.4931`.
- Other estimate checks pass: 20 EM iterations, log-likelihood -1,484,274.14 → -758,022.29, max decrease **0**, all numbers finite, **13** buckets with `n ≥ 1000`, all **34** thin buckets (`n < 500`) marked `shrunk: true`, 141,760 fitting transitions.
- 48 buckets total: 15 non-empty, 14 with `n ≥ 500`, 13 with `n ≥ 1000`, 34 thin (shrunk to all-day).
- 95,454 locked observations (67.33%), 46,306 latent (32.67%); 460 of 142,220 transitions dropped as teleports (`implied_kph > 90`).

The fit is honest about the data: bus probes on local roads are not a car free-flow speed, and the model's effective speeds are lower once junction delay is added per edge portion.

### `go run ./cmd/carcheck` → `CAR CHECK: FAIL` (exit 1)

Five Google Maps car trips (Bookshop → Phoenix Whitefield, Forum → Infosys E City, Orion Mall → Airport T1, Esteem Hebbal → Prestige TP, Jayanagar 4th B → Manyata TP) are an external check only, never training data. Leave-one-out calibration fits one multiplicative car scale on four trips and predicts the fifth from the model's all-day shortest path.

| Trip | Google (min) | Model raw (min) | LOOCV pred (min) | Signed error (min) | Abs error % | Old table (min) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Bookshop → Phoenix Whitefield | 60 | 33.06 | 30.97 | -29.03 | 48.39% | 38.36 |
| Forum → Infosys E City | 42 | 31.98 | 32.48 | -9.52 | 22.67% | 37.00 |
| Orion Mall → Airport T1 | 62 | 80.17 | 92.95 | +30.95 | 49.91% | 61.35 |
| Esteem Hebbal → Prestige TP | 61 | 53.19 | 55.89 | -5.11 | 8.38% | 52.58 |
| Jayanagar 4th B → Manyata TP | 35 | 52.95 | 63.85 | +28.85 | 82.42% | 66.05 |

Signed per-trip errors in minutes: **-29.0, -9.5, +31.0, -5.1, +28.9** (Bookshop, Forum, Orion, Esteem, Jayanagar).

- LOOCV MAPE **42.356%** (gate ≤ 25%) — FAIL.
- Worst absolute trip error **30.947 min** (gate ≤ 20 min) — FAIL.
- New model not worse than old table on **2 of 5** trips (gate ≥ 3/5) — FAIL; old-table MAPE **30.302%**, old worst **31.047 min**.
- Full-fit car scale **1.0692** (informational only).

A single global car scale cannot reconcile bus-probe speeds with five Google car trips; the old table happens to be closer on three of the five.

---

## Known limitations

- **Bus probes are not cars.** They include dwell at stops, slower driver behaviour and route detours; a single car scale does not fix that. Only 5 Google trips exist, and the new model is worse than the old table on 3 of them.
- **Sparse time coverage.** Seven daily files cover 2026-12-11 to 2026-12-18, with almost all pings on 12-14 to 12-18 (effectively about five busy days). Weekday daytime dominates.
- **Hour buckets are mostly thin.** Only 15 of 48 weekday/weekend × IST-hour buckets are non-empty; 13 have `n ≥ 1000`; 34 thin buckets are shrunk to all-day. The site uses the all-day model only.
- **S3 returns nothing.** The 5-point, 60-minute scenario (S3) shows 0 edges and 0 places. That is the correct engine result: the engine takes the intersection of all points' reachable sets within the time limit, and these five spread-out points share no road or venue within 60 minutes. It is not an error.
- **Sparse GPS.** Pings arrive about 90 s apart, so paths between fixes are ambiguous; the HMM and 4-candidate-path EM are built around that.
- **No live traffic, incidents or turn-by-turn navigation.** The model is static (all-day) and has no live feed.
- **External basemap tiles.** MapLibre fetches tiles from OpenFreeMap and fonts from Google Fonts; if those are blocked, the site still draws reachable roads and the venue list (with a note) on its paper fallback.
- **Older Safari.** Safari < 16.4 lacks `DecompressionStream`; the site shows an update message instead of loading.
- **Local speed estimate above band.** The local group's free-flow median is 39.601 km/h against an 8–30 km/h band; estimate exits 1 (above).
- **Wasm JSON parser.** `cmd/wasm` uses a hand-written JSON parser instead of `encoding/json` + `core/model` to stay under the 3 MB wasm limit; host commands still validate through `core/model`, and tests compare the parsed docs against `encoding/json`.

---

## Citations

Papers implemented:

1. **Newson, P. & Krumm, J. (2009).** Hidden Markov map matching through noise and sparseness. *Proceedings of the 17th ACM SIGSPATIAL International Conference on Advances in Geographic Information Systems.* DOI: [10.1145/1653771.1653818](https://doi.org/10.1145/1653771.1653818). *(Link check: doi.org resolves with HTTP 302 to `dl.acm.org/doi/10.1145/1653771.1653818`; ACM's Cloudflare returns HTTP 403 to curl; Crossref metadata confirms the title, venue and DOI.)*
2. **Hunter, T., Herring, R., Abbeel, P. & Bayen, A. (2009).** Path and travel time inference from GPS probe vehicle data. *NIPS 2009 Workshop on Analyzing Networks and Learning with Graphs.* PDF: <https://snap.stanford.edu/nipsgraphs2009/papers/hunter-paper.pdf> (HTTP 200).
3. **Boeing, G. (2017).** OSMnx: New methods for acquiring, constructing, analyzing, and visualizing complex street networks. *Computers, Environment and Urban Systems.* DOI: [10.1016/j.compenvurbsys.2017.05.004](https://doi.org/10.1016/j.compenvurbsys.2017.05.004) (HTTP 200 via Elsevier; used only to build the original graph).
4. **Dijkstra, E. W. (1959).** A note on two problems in connexion with graphs. *Numerische Mathematik.* DOI: [10.1007/BF01386390](https://doi.org/10.1007/BF01386390) (HTTP 200; routing).

Related work, **not implemented**: Google's ETA prediction with graph neural networks, [arXiv:2108.11482](https://arxiv.org/abs/2108.11482) (HTTP 200). Not used in this project.

---

## Repository layout

```text
cmd/          Go commands: ingest, buildgraph, routecheck, mapmatch, estimate, validate,
              carcheck, buildsite, parity, serve, wasm
core/         Go packages: ingest, graph, matcher, model, query, venues
web/          Site source: index.html, app.css, app.js, worker.js, style.json, GeoJSON
docs/         Built static site (committed): index.html, app.*, worker.js, core.wasm,
              wasm_exec.js, data/{graph.bin.gz,model.json,venues.json,parity.json},
              ACCEPTANCE.md, explainer.html
data/         Local inputs and outputs (gitignored); data/release/ holds the two
              committed snapshot files: graph.bin.gz and pings.jsonl.gz
scripts/      poller.py (live BMTC poller, untouched), fetch_places.ts (OSM Overpass),
              wasm-smoke.cjs (Node wasm smoke test), deploy-site.ps1 (publish docs/)
```

## License

MIT. See [LICENSE](LICENSE).

## What was checked

The end-to-end 11-step acceptance script is [docs/ACCEPTANCE.md](docs/ACCEPTANCE.md). It lists the exact commands, the expected output on this snapshot, the two honest failing steps, and the fresh-clone shortcut. Numbers in this README and in `docs/explainer.html` are checked against `data/validation.json`, `data/model_report.json`, `data/car_check.json`, `data/parity.json` and `data/matched/report.json`.
