package model

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"sort"
)

// Definitions recorded in model.json / model_report.json so the fitting
// procedure is unambiguous to readers and reviewers.
const (
	PathLikelihoodDef = "Per-candidate path time T_p is approximated as lognormal by the Fenton-Wilkinson moment match over its traversed edge portions j (portion j has length L_j, road-group g(j) with fitted group parameters (mu_g, sigma_g), and contributes one independent junction delay with parameters (mu_J, sigma_J)): mean m_p = sum_j(L_j*exp(mu_g + sigma_g^2/2) + exp(mu_J + sigma_J^2/2)), variance v_p = sum_j(L_j^2*(exp(sigma_g^2)-1)*mean_g^2 + (exp(sigma_J^2)-1)*mean_J^2); S_p^2 = ln(1+v_p/m_p^2), M_p = ln(m_p)-S_p^2/2 and f_p(t) is the LogNormal(M_p, S_p^2) density at t. Locked observations contribute log f_shortest(t); latent observations contribute log((1/K)*sum_p f_p(t)) with a uniform 1/K prior over their K candidates."
	InitialStateDef   = "Fixed initial grouped constants (never derived from data): fast group (motorway, motorway_link, trunk, trunk_link) 45 km/h; arterial group (primary, primary_link, secondary, secondary_link) 28 km/h; local group (all other classes) 15 km/h, with mu_g = ln(3.6/kph_g); junction 14 s (mu_J = ln 14); sigma_g = 0.35 for every group; sigma_J = 0.6."
	MStepDef          = "E-step: candidate-path responsibilities r_ip under the current 8 grouped parameters (locked observations: r=1 on the shortest candidate only; latent observations: r_ip proportional to candidate Fenton-Wilkinson density with uniform 1/K prior). M-step: maximize Q(theta) = sum_i sum_p r_ip * log f_p(dt_i; theta) over the 8 grouped parameters (mu_g, sigma_g for fast/arterial/local and mu_J, sigma_J), excluding additive constants independent of theta, by deterministic BFGS with analytic gradient and Armijo backtracking line search, starting at the previous theta (theta_old is always included so Q cannot decrease); sigma >= 1e-3 is enforced for every group and junction; the initial BFGS inverse Hessian is a scaled identity (diagonal 0.25/max(1, ||grad(Q/N)||_inf) when that norm exceeds 1, else 1); BFGS stops when the infinity norm of grad(Q/N) (N = number of fitting observations) is <= 1e-8, a step improves Q/N by <= 1e-14*max(1,|Q/N|), or after 100 BFGS iterations. No allocation heuristic is used. After each M-step the observed-data log-likelihood is evaluated and recorded. Per-iteration mstep_final_grad_inf_norm is the infinity norm of grad(Q) (divide by N for grad(Q/N)); mstep_q_start/end/lift are on the actual Q scale. Counts: n for a class is the number of fitting transitions with at least one active candidate containing the class with positive responsibility; junction n counts a transition once when it has at least one active candidate with positive responsibility; n_eff is the sum of responsibilities over active candidate occurrences."
	LockRuleDef       = "The 50% gap rule is evaluated once per transition before EM under the fixed initial cost table (fast 45 / arterial 28 / local 15 km/h, junction 14 s) and never re-evaluated. Candidates are sorted by that initial cost; the observation is locked to the shortest candidate when only one candidate exists or when shortest_cost <= 0.5 * second_shortest_cost. Candidate sets have at most 4 paths: suffix of the matched first edge + up to 4 (or 3 for same-edge forward) Yen k-shortest middle paths target(from_edge)->source(to_edge) + prefix of the matched last edge; same-edge forward uses the direct portion in place of the middle path. The matched path is always included (it replaces the worst k-shortest path if absent)."
	BacktrackDef      = "After each BFGS M-step the observed-data log-likelihood is evaluated at the updated parameters; if it is below the previous accepted value, a safeguard halves the step geometrically (alpha = 1/2, 1/4, ...) in (mu, log sigma) space toward the previous parameters until the observed-data log-likelihood is >= the previous accepted value; if no halving succeeds the previous parameters are kept (step 0). The recorded value is the accepted state's log-likelihood; backtracked and backtrack_steps report this safeguard. Each iteration also records BFGS iterations, convergence, final gradient infinity norm, Q start/end/lift, and line-search-failure/guard flags. Log-likelihood values are for the unshrunk EM sequence: class shrinkage flags/lambda are applied to reported class parameters after iteration 20 and bucket parameters are fitted from final responsibilities and shrunk after iteration 20."
	BucketShrinkDef   = "Bucket raw grouped parameters (mu_g, sigma_g for each road group and mu_J, sigma_J) are obtained by maximizing the same responsibility-weighted Q on the bucket's observations with responsibilities fixed from the final all-day grouped model (deterministic BFGS initialized at the all-day parameters; no separate per-bucket EM loop). Every class inherits the bucket parameters of its road group. Buckets with n < 500 shrink every class and the junction toward the final all-day parameters with lambda = n/(n+500) in log-moment space and have shrunk=true (classes with no bucket data copy all-day with lambda=0). In a thick bucket (n >= 500) a class with n_c < 500 shrinks toward its all-day class with lambda = n_c/(n_c+500) (class shrunk=true), a class with no bucket data copies the all-day class (shrunk=true), and classes with n_c >= 500 keep their bucket grouped parameters (shrunk=false); bucket.shrunk is false. Junction parameters in a thick bucket keep their own bucket Q-maximizing parameters. Per-class bucket n/n_eff are counts and responsibility sums under the final all-day responsibilities as defined for all-day classes."
)

// DataHygiene records the teleport filter applied before fitting.
type DataHygiene struct {
	TransitionsTotal      int     `json:"transitions_total"`
	DroppedImpliedKPHGT90 int     `json:"dropped_implied_kph_gt_90"`
	FittingTransitions    int     `json:"fitting_transitions"`
	TeleportThresholdKPH  float64 `json:"teleport_threshold_kph"`
	VehiclesInTransitions int     `json:"vehicles_in_fitting_transitions"`
	DroppedPct            float64 `json:"dropped_pct"`
}

// EMReport is the EM section of model_report.json.
type EMReport struct {
	Iterations                       int          `json:"iterations"`
	LogLikelihood                    []float64    `json:"log_likelihood"`
	InitialLogLikelihood             float64      `json:"initial_log_likelihood"`
	FinalLogLikelihood               float64      `json:"final_log_likelihood"`
	FinalLogLikelihoodPerObservation float64      `json:"final_log_likelihood_per_observation"`
	NonDecreasing                    bool         `json:"log_likelihood_non_decreasing"`
	MaxDecrease                      float64      `json:"max_log_likelihood_decrease"`
	MonotonicityTolerance            float64      `json:"monotonicity_tolerance"`
	Observations                     int          `json:"observations"`
	LockedObservations               int          `json:"locked_observations"`
	LatentObservations               int          `json:"latent_observations"`
	LockedObservationPct             float64      `json:"locked_observation_pct"`
	LatentObservationPct             float64      `json:"latent_observation_pct"`
	LockedActivePathSlots            int          `json:"locked_active_path_slots"`
	LatentActivePathSlots            int          `json:"latent_active_path_slots"`
	TotalBacktrackSteps              int          `json:"total_backtrack_steps"`
	BacktrackedIterations            int          `json:"backtracked_iterations"`
	TotalMStepIterations             int          `json:"total_mstep_iterations"`
	AllMStepConverged                bool         `json:"all_mstep_converged"`
	TotalMStepGuards                 int          `json:"total_mstep_guard_iterations"`
	TotalMStepLineSearchFailures     int          `json:"total_mstep_line_search_failures"`
	PerIteration                     []IterRecord `json:"per_iteration"`
	LogLikelihoodDefinition          string       `json:"log_likelihood_definition"`
	InitialState                     string       `json:"initial_state"`
	LockRule                         string       `json:"lock_rule"`
	MStep                            string       `json:"m_step"`
	Backtracking                     string       `json:"backtracking"`
	ShrinkageNote                    string       `json:"shrinkage_note"`
}

// GroupPoolReport records the fitted grouped parameters of a road group and
// the sum of effective counts of its member classes.
type GroupPoolReport struct {
	Classes  []string `json:"classes"`
	NEff     float64  `json:"n_eff"`
	RawMu    float64  `json:"raw_mu"`
	RawSigma float64  `json:"raw_sigma"`
	RawKmh   float64  `json:"raw_kmh"`
}

// ClassReport is one all-day class entry in model_report.json.
type ClassReport struct {
	Class        string  `json:"class"`
	Group        string  `json:"group"`
	SecPerM      float64 `json:"sec_per_m"`
	Mu           float64 `json:"mu"`
	Sigma        float64 `json:"sigma"`
	Kmh          float64 `json:"kmh"`
	N            int     `json:"n"`
	NEff         float64 `json:"n_eff"`
	Shrunk       bool    `json:"shrunk"`
	HasData      bool    `json:"has_data"`
	RawMu        float64 `json:"raw_mu"`
	RawSigma     float64 `json:"raw_sigma"`
	RawKmh       float64 `json:"raw_kmh"`
	ShrinkLambda float64 `json:"shrink_lambda"`
}

// AllDayReport is the all-day section of model_report.json.
type AllDayReport struct {
	JunctionS     float64                    `json:"junction_s"`
	JunctionMu    float64                    `json:"junction_mu"`
	JunctionSigma float64                    `json:"junction_sigma"`
	JunctionN     int                        `json:"junction_n"`
	JunctionNEff  float64                    `json:"junction_n_eff"`
	DefaultClass  string                     `json:"default_class"`
	Classes       map[string]ClassReport     `json:"classes"`
	Groups        map[string]GroupPoolReport `json:"groups"`
}

// BucketClassReport is one class entry of an hour bucket.
type BucketClassReport struct {
	SecPerM      float64 `json:"sec_per_m"`
	Mu           float64 `json:"mu"`
	Sigma        float64 `json:"sigma"`
	Kmh          float64 `json:"kmh"`
	N            int     `json:"n"`
	NEff         float64 `json:"n_eff"`
	Shrunk       bool    `json:"shrunk"`
	HasData      bool    `json:"has_data"`
	ShrinkLambda float64 `json:"shrink_lambda"`
}

// BucketReport is one hour bucket entry of model_report.json.
type BucketReport struct {
	N                    int                          `json:"n"`
	Shrunk               bool                         `json:"shrunk"`
	ShrinkLambda         float64                      `json:"shrink_lambda"`
	JunctionS            float64                      `json:"junction_s"`
	JunctionMu           float64                      `json:"junction_mu"`
	JunctionSigma        float64                      `json:"junction_sigma"`
	JunctionN            int                          `json:"junction_n"`
	JunctionNEff         float64                      `json:"junction_n_eff"`
	JunctionShrinkLambda float64                      `json:"junction_shrink_lambda"`
	FitIterations        int                          `json:"fit_iterations"`
	FitConverged         bool                         `json:"fit_converged"`
	FitLineSearchFailed  bool                         `json:"fit_line_search_failed"`
	FitGuardUsed         bool                         `json:"fit_guard_used"`
	FitGradNorm          float64                      `json:"fit_final_grad_inf_norm"`
	FitQStart            float64                      `json:"fit_q_start"`
	FitQEnd              float64                      `json:"fit_q_end"`
	FitQLift             float64                      `json:"fit_q_lift"`
	Classes              map[string]BucketClassReport `json:"classes"`
}

// BucketSummary summarizes the 48 hour buckets.
type BucketSummary struct {
	TotalBuckets  int  `json:"total_buckets"`
	NonEmpty      int  `json:"non_empty_buckets"`
	AtLeast500    int  `json:"buckets_n_ge_500"`
	AtLeast1000   int  `json:"buckets_n_ge_1000"`
	Thin          int  `json:"thin_buckets_n_lt_500"`
	ThinAllShrunk bool `json:"thin_buckets_all_shrunk"`
	MaxN          int  `json:"max_bucket_n"`
}

// BandMember is one class inside a group-median computation.
type BandMember struct {
	Class string  `json:"class"`
	Kmh   float64 `json:"kmh"`
	N     int     `json:"n"`
}

// BandGroup is the checked median speed of one road group.
type BandGroup struct {
	Classes        []string     `json:"classes"`
	Members        []BandMember `json:"members"`
	TotalN         int          `json:"total_n"`
	GroupMedianKmh float64      `json:"group_median_kmh"`
	BandMinKmh     float64      `json:"band_min_kmh"`
	BandMaxKmh     float64      `json:"band_max_kmh"`
	Pass           bool         `json:"pass"`
}

// BandCheck records the group median speed sanity bands.
type BandCheck struct {
	Formula string               `json:"formula"`
	Groups  map[string]BandGroup `json:"groups"`
	Pass    bool                 `json:"pass"`
}

// EstimateChecks records the T06 contract checks.
type EstimateChecks struct {
	EMItersEquals20               bool `json:"em_iterations_eq_20"`
	LogLikelihoodNonDecreasing    bool `json:"log_likelihood_non_decreasing_within_1e-9"`
	AllFinite                     bool `json:"all_numbers_finite"`
	GroupMedianBands              bool `json:"group_median_speeds_in_bands"`
	AtLeast4BucketsN1000          bool `json:"at_least_4_buckets_n_ge_1000"`
	BucketCountN1000              int  `json:"bucket_count_n_ge_1000"`
	ThinBucketsAllShrunk          bool `json:"all_buckets_n_lt_500_shrunk"`
	FittingTransitionsAtLeast100k bool `json:"fitting_transitions_ge_100000"`
	FittingTransitions            int  `json:"fitting_transitions"`
	Pass                          bool `json:"pass"`
}

// ModelReport is the data/model_report.json document.
type ModelReport struct {
	Version               int                     `json:"version"`
	GraphVersion          string                  `json:"graphVersion"`
	Method                string                  `json:"method"`
	FittedOn              string                  `json:"fitted_on"`
	DataHygiene           DataHygiene             `json:"data_hygiene"`
	VehiclesInFitting     int                     `json:"vehicles_in_fitting_transitions"`
	Candidates            CandidateStats          `json:"candidates"`
	KShortestVerification KShortestCheck          `json:"kshortest_verification"`
	EM                    EMReport                `json:"em"`
	AllDay                AllDayReport            `json:"all_day"`
	Buckets               map[string]BucketReport `json:"buckets"`
	BucketSummary         BucketSummary           `json:"bucket_summary"`
	BandCheck             BandCheck               `json:"band_check"`
	Checks                EstimateChecks          `json:"checks"`
}

// ModelBuildInput is everything needed to assemble model.json and
// model_report.json from a completed EM fit.
type ModelBuildInput struct {
	ClassNames   []string
	DefaultClass string
	FittedOn     string
	SplitSeed    int
	Vehicles     int
	Hygiene      DataHygiene
	Candidates   CandidateStats
	KShortest    KShortestCheck
	Fit          *FitResult
	Acc          *FinalAccum
}

// BuildModel assembles the final model.json and model_report.json documents
// (applying shrinkage and computing the band and contract checks).
func BuildModel(in ModelBuildInput) (*Model, *ModelReport, error) {
	if in.Fit == nil || in.Acc == nil {
		return nil, nil, fmt.Errorf("model: missing fit or accumulation")
	}
	nClasses := len(in.ClassNames)
	if nClasses == 0 {
		return nil, nil, fmt.Errorf("model: no graph classes")
	}
	if len(in.Acc.Classes) != nClasses {
		return nil, nil, fmt.Errorf("model: class count mismatch")
	}
	defClass := in.DefaultClass
	if defClass == "" {
		defClass = DefaultClass
	}
	classIdx := make(map[string]int, nClasses)
	for i, name := range in.ClassNames {
		classIdx[name] = i
	}
	if _, ok := classIdx[defClass]; !ok {
		return nil, nil, fmt.Errorf("model: default class %q not in graph classes", defClass)
	}
	if len(in.Acc.Buckets) != len(BucketKeys()) {
		return nil, nil, fmt.Errorf("model: expected %d bucket accumulators, got %d", len(BucketKeys()), len(in.Acc.Buckets))
	}

	// Final grouped parameters are the accepted state after EM iteration 20.
	final := in.Fit.Final
	for g := 0; g < NumGroups; g++ {
		gs := final.Groups[g]
		if !finiteFloat(gs.Mu) || !finiteFloat(gs.Sigma) || gs.Sigma < 0 || !finitePos(MeanRate(gs.Mu, gs.Sigma)) {
			return nil, nil, fmt.Errorf("model: invalid final group %s parameters", GroupNames[g])
		}
	}
	if !finiteFloat(final.MuJ) || !finiteFloat(final.SigmaJ) || final.SigmaJ < 0 || !finitePos(MeanRate(final.MuJ, final.SigmaJ)) {
		return nil, nil, fmt.Errorf("model: invalid final junction parameters")
	}
	hasData := make([]bool, nClasses)
	classN := make([]int, nClasses)
	classNEff := make([]float64, nClasses)
	for c := 0; c < nClasses; c++ {
		hasData[c] = in.Acc.Classes[c].NEff > 0
		classN[c] = in.Acc.Classes[c].N
		classNEff[c] = in.Acc.Classes[c].NEff
	}

	// Grouped all-day parameters (fast, arterial, local) with pooled
	// effective counts over the member classes.
	groupMembers := GroupClasses(in.ClassNames)
	groupOrder := []string{"fast", "arterial", "local"}
	pools := make(map[string]GroupPoolReport, 3)
	groupMu := make(map[string]float64, 3)
	groupSigma := make(map[string]float64, 3)
	for _, g := range groupOrder {
		gi := GroupIndexForName(g)
		gs := final.Groups[gi]
		totalW := 0.0
		for _, name := range groupMembers[g] {
			c := classIdx[name]
			if w := in.Acc.Classes[c].NEff; w > 0 {
				totalW += w
			}
		}
		if !(totalW > 0) {
			return nil, nil, fmt.Errorf("model: road group %q has no fitting data", g)
		}
		groupMu[g] = gs.Mu
		groupSigma[g] = gs.Sigma
		pools[g] = GroupPoolReport{
			Classes:  append([]string(nil), groupMembers[g]...),
			NEff:     totalW,
			RawMu:    gs.Mu,
			RawSigma: gs.Sigma,
			RawKmh:   MedianSpeedKPH(gs.Mu),
		}
	}

	// Every named class inherits its road group's fitted parameters; thin
	// classes keep the existing n < 500 shrinkage flag/lambda semantics (with
	// grouped parameters the class raw value equals its group pool, so the
	// log-moment blend leaves the group value unchanged).
	adMu := make([]float64, nClasses)
	adSigma := make([]float64, nClasses)
	adKmh := make([]float64, nClasses)
	allDayClasses := make(map[string]ClassParams, nClasses)
	allDayClassReports := make(map[string]ClassReport, nClasses)
	for c, name := range in.ClassNames {
		g := GroupOf(name)
		gi := GroupIndexForName(g)
		rawMu := final.Groups[gi].Mu
		rawSigma := final.Groups[gi].Sigma
		n := classN[c]
		// Every named class reports exact group inheritance. The thin-class
		// shrinkage blend in log-moment space is the identity because the
		// class raw log-moments equal the pooled group log-moments; lambda and
		// shrunk still record the existing n < 500 shrinkage semantics.
		mu, sig := rawMu, rawSigma
		var lambda float64
		var shrunk bool
		switch {
		case n <= 0:
			lambda = 0
			shrunk = true
		case n < ThinThreshold:
			lambda = float64(n) / (float64(n) + PriorStrength)
			shrunk = true
		default:
			lambda = 1
			shrunk = false
		}
		spm := MeanRate(mu, sig)
		kmh := MedianSpeedKPH(mu)
		if !finitePos(spm) || !finitePos(kmh) || !finitePos(sig) {
			return nil, nil, fmt.Errorf("model: non-finite all-day parameters for class %q", name)
		}
		adMu[c], adSigma[c], adKmh[c] = mu, sig, kmh
		allDayClasses[name] = ClassParams{
			SecPerM: spm, Mu: mu, Sigma: sig, Kmh: kmh, N: n, Shrunk: shrunk,
		}
		allDayClassReports[name] = ClassReport{
			Class: name, Group: g, SecPerM: spm, Mu: mu, Sigma: sig, Kmh: kmh,
			N: n, NEff: classNEff[c], Shrunk: shrunk, HasData: hasData[c],
			RawMu: rawMu, RawSigma: rawSigma, RawKmh: MedianSpeedKPH(rawMu),
			ShrinkLambda: lambda,
		}
	}
	adJMU, adJSigma := final.MuJ, final.SigmaJ
	adJS := MeanRate(adJMU, adJSigma)
	if !finitePos(adJS) {
		return nil, nil, fmt.Errorf("model: non-finite all-day junction_s")
	}

	// Buckets: Q-maximizing grouped fit from fixed final-all-day
	// responsibilities, then bucket/class shrinkage.
	bucketKeys := BucketKeys()
	modelBuckets := make(map[string]Bucket, len(bucketKeys))
	bucketReports := make(map[string]BucketReport, len(bucketKeys))
	summary := BucketSummary{TotalBuckets: len(bucketKeys)}
	summary.ThinAllShrunk = true
	for b, key := range bucketKeys {
		braw := &in.Acc.Buckets[b]
		bn := braw.N
		bShrunk := bn < ThinThreshold
		bLambda := 1.0
		if bShrunk {
			bLambda = float64(bn) / (float64(bn) + PriorStrength)
		}
		bucketFit := MStepStats{Converged: true}
		bucketParams := final
		if bn > 0 && len(braw.Terms) > 0 {
			var err error
			bucketParams, bucketFit, err = maximizeQ(braw.Terms, final, bn)
			if err != nil {
				return nil, nil, fmt.Errorf("model: bucket %s Q fit: %w", key, err)
			}
			for gi := 0; gi < NumGroups; gi++ {
				gs := bucketParams.Groups[gi]
				if !finiteFloat(gs.Mu) || !finiteFloat(gs.Sigma) || gs.Sigma < 0 || !finitePos(MeanRate(gs.Mu, gs.Sigma)) {
					return nil, nil, fmt.Errorf("model: non-finite parameters in bucket %s group %s", key, GroupNames[gi])
				}
			}
			if !finiteFloat(bucketParams.MuJ) || !finiteFloat(bucketParams.SigmaJ) || bucketParams.SigmaJ < 0 || !finitePos(MeanRate(bucketParams.MuJ, bucketParams.SigmaJ)) {
				return nil, nil, fmt.Errorf("model: non-finite junction parameters in bucket %s", key)
			}
		}
		var bMu, bSig [NumGroups]float64
		for gi := 0; gi < NumGroups; gi++ {
			bMu[gi] = bucketParams.Groups[gi].Mu
			bSig[gi] = bucketParams.Groups[gi].Sigma
		}
		rJMU, rJSig := bucketParams.MuJ, bucketParams.SigmaJ
		br := BucketReport{
			N: bn, Shrunk: bShrunk, ShrinkLambda: bLambda,
			FitIterations:       bucketFit.Iterations,
			FitConverged:        bucketFit.Converged,
			FitLineSearchFailed: bucketFit.LineSearchFailed,
			FitGuardUsed:        bucketFit.GuardUsed,
			FitGradNorm:         bucketFit.GradNorm,
			FitQStart:           bucketFit.QStart,
			FitQEnd:             bucketFit.QEnd,
			FitQLift:            bucketFit.QEnd - bucketFit.QStart,
			Classes:             make(map[string]BucketClassReport, nClasses),
		}
		mb := Bucket{
			N: bn, Shrunk: bShrunk,
			Classes: make(map[string]ClassParams, nClasses),
		}
		for c, name := range in.ClassNames {
			st := &braw.Classes[c]
			rawN := st.N
			hasRaw := st.NEff > 0
			gi := GroupIndexForClass(name)
			rMu, rSig := bMu[gi], bSig[gi]
			var mu, sig, lambda float64
			var shrunk bool
			if bShrunk {
				shrunk = true
				if hasRaw {
					lambda = bLambda
					mu, sig = BlendLogMoments(rMu, rSig, adMu[c], adSigma[c], lambda)
				} else {
					mu, sig, lambda = adMu[c], adSigma[c], 0
				}
			} else {
				switch {
				case hasRaw && rawN >= ThinThreshold:
					mu, sig, lambda, shrunk = rMu, rSig, 1, false
				case hasRaw:
					lambda = float64(rawN) / (float64(rawN) + PriorStrength)
					mu, sig = BlendLogMoments(rMu, rSig, adMu[c], adSigma[c], lambda)
					shrunk = true
				default:
					mu, sig, lambda, shrunk = adMu[c], adSigma[c], 0, true
				}
			}
			spm := MeanRate(mu, sig)
			kmh := MedianSpeedKPH(mu)
			if !finitePos(spm) || !finitePos(kmh) || !finitePos(sig) {
				return nil, nil, fmt.Errorf("model: non-finite parameters for bucket %s class %q", key, name)
			}
			mb.Classes[name] = ClassParams{
				SecPerM: spm, Mu: mu, Sigma: sig, Kmh: kmh, N: rawN, Shrunk: shrunk,
			}
			br.Classes[name] = BucketClassReport{
				SecPerM: spm, Mu: mu, Sigma: sig, Kmh: kmh, N: rawN, NEff: st.NEff,
				Shrunk: shrunk, HasData: hasRaw, ShrinkLambda: lambda,
			}
		}
		jst := &braw.Junction
		hasJ := jst.NEff > 0
		var jmu, jsig, jlambda float64
		if bShrunk {
			if hasJ {
				jlambda = bLambda
				jmu, jsig = BlendLogMoments(rJMU, rJSig, adJMU, adJSigma, jlambda)
			} else {
				jmu, jsig, jlambda = adJMU, adJSigma, 0
			}
		} else {
			if hasJ {
				jmu, jsig, jlambda = rJMU, rJSig, 1
			} else {
				jmu, jsig, jlambda = adJMU, adJSigma, 0
			}
		}
		js := MeanRate(jmu, jsig)
		if !finitePos(js) {
			return nil, nil, fmt.Errorf("model: non-finite junction_s in bucket %s", key)
		}
		mb.JunctionS = js
		br.JunctionS = js
		br.JunctionMu = jmu
		br.JunctionSigma = jsig
		br.JunctionN = jst.N
		br.JunctionNEff = jst.NEff
		br.JunctionShrinkLambda = jlambda
		modelBuckets[key] = mb
		bucketReports[key] = br

		if bn > 0 {
			summary.NonEmpty++
		}
		if bn >= ThinThreshold {
			summary.AtLeast500++
		}
		if bn >= 1000 {
			summary.AtLeast1000++
		}
		if bn < ThinThreshold {
			summary.Thin++
			if !bShrunk {
				summary.ThinAllShrunk = false
			}
		}
		if bn > summary.MaxN {
			summary.MaxN = bn
		}
	}

	// Group median speed bands.
	band := BandCheck{
		Formula: GroupMedianDef,
		Groups:  make(map[string]BandGroup, 3),
		Pass:    true,
	}
	for _, g := range groupOrder {
		bg := BandGroup{
			Classes:    append([]string(nil), groupMembers[g]...),
			BandMinKmh: GroupBands[g][0],
			BandMaxKmh: GroupBands[g][1],
		}
		var members []BandMember
		totalN := 0
		for _, name := range groupMembers[g] {
			c := classIdx[name]
			if classN[c] > 0 {
				members = append(members, BandMember{Class: name, Kmh: adKmh[c], N: classN[c]})
				totalN += classN[c]
			}
		}
		sort.SliceStable(members, func(i, j int) bool {
			if members[i].Kmh != members[j].Kmh {
				return members[i].Kmh < members[j].Kmh
			}
			return members[i].Class < members[j].Class
		})
		bg.Members = members
		bg.TotalN = totalN
		if totalN > 0 {
			cum := 0
			for _, m := range members {
				cum += m.N
				if 2*cum >= totalN {
					bg.GroupMedianKmh = m.Kmh
					break
				}
			}
			bg.Pass = bg.GroupMedianKmh >= bg.BandMinKmh && bg.GroupMedianKmh <= bg.BandMaxKmh
		}
		if !bg.Pass {
			band.Pass = false
		}
		band.Groups[g] = bg
	}

	// Model document.
	meta := Meta{
		FittedOn:            in.FittedOn,
		SplitSeed:           in.SplitSeed,
		Vehicles:            in.Vehicles,
		TransitionsTotal:    in.Hygiene.TransitionsTotal,
		TeleportsDropped:    in.Hygiene.DroppedImpliedKPHGT90,
		TransitionsUsed:     in.Hygiene.FittingTransitions,
		EMIterations:        EMIters,
		SecPerMDefinition:   SecPerMDefinition,
		KmhDefinition:       KmhDefinition,
		JunctionDefinition:  JunctionDefinition,
		BucketDefinition:    BucketDefinition,
		BucketTimeSource:    "t0 in IST (UTC+05:30); weekday = Mon..Fri, weekend = Sat..Sun",
		ThinThreshold:       ThinThreshold,
		PriorStrength:       PriorStrength,
		ShrinkageDefinition: ShrinkageDef + " For buckets: " + BucketShrinkDef,
		CostFormula:         CostFormula,
	}
	m := &Model{
		Version:      Version,
		GraphVersion: GraphVersionPlaceholder,
		Method:       Method,
		AllDay: AllDay{
			JunctionS:    adJS,
			DefaultClass: defClass,
			Classes:      allDayClasses,
		},
		Buckets: modelBuckets,
		Meta:    meta,
	}
	if err := m.Validate(); err != nil {
		return nil, nil, err
	}

	// Report.
	llSeq := append([]float64(nil), in.Fit.LLSequence...)
	maxDec := 0.0
	for i := 0; i+1 < len(llSeq); i++ {
		if d := llSeq[i] - llSeq[i+1]; d > maxDec {
			maxDec = d
		}
	}
	nonDec := maxDec <= LLGateTol
	observations := 0
	for b := range in.Acc.Buckets {
		observations += in.Acc.Buckets[b].N
	}
	lockedPct, latentPct := 0.0, 0.0
	if observations > 0 {
		lockedPct = 100 * float64(in.Fit.LockedObs) / float64(observations)
		latentPct = 100 * float64(in.Fit.LatentObs) / float64(observations)
	}
	llPerObs := 0.0
	if observations > 0 {
		llPerObs = llSeq[len(llSeq)-1] / float64(observations)
	}
	emReport := EMReport{
		Iterations:                       len(in.Fit.Iterations),
		LogLikelihood:                    llSeq,
		InitialLogLikelihood:             llSeq[0],
		FinalLogLikelihood:               llSeq[len(llSeq)-1],
		FinalLogLikelihoodPerObservation: llPerObs,
		NonDecreasing:                    nonDec,
		MaxDecrease:                      maxDec,
		MonotonicityTolerance:            LLGateTol,
		Observations:                     observations,
		LockedObservations:               in.Fit.LockedObs,
		LatentObservations:               in.Fit.LatentObs,
		LockedObservationPct:             lockedPct,
		LatentObservationPct:             latentPct,
		LockedActivePathSlots:            in.Fit.LockedPathSlots,
		LatentActivePathSlots:            in.Fit.LatentPathSlots,
		TotalBacktrackSteps:              in.Fit.TotalBacktracks,
		BacktrackedIterations:            in.Fit.BacktrackedIters,
		TotalMStepIterations:             in.Fit.TotalMStepIters,
		AllMStepConverged:                in.Fit.AllMStepConverged,
		TotalMStepGuards:                 in.Fit.TotalMStepGuards,
		TotalMStepLineSearchFailures:     in.Fit.TotalMStepLineFail,
		PerIteration:                     append([]IterRecord(nil), in.Fit.Iterations...),
		LogLikelihoodDefinition:          PathLikelihoodDef,
		InitialState:                     InitialStateDef,
		LockRule:                         LockRuleDef,
		MStep:                            MStepDef,
		Backtracking:                     BacktrackDef,
		ShrinkageNote:                    "Reported per-iteration log-likelihood uses the unshrunk grouped EM parameters; class n/shrunk/lambda flags and the bucket grouped fits/shrinkage in model.json are produced after iteration 20 from the final grouped model and final-allocation responsibilities (see shrinkage_definition in model.json meta).",
	}
	allDayReport := AllDayReport{
		JunctionS:     adJS,
		JunctionMu:    adJMU,
		JunctionSigma: adJSigma,
		JunctionN:     in.Acc.Junction.N,
		JunctionNEff:  in.Acc.Junction.NEff,
		DefaultClass:  defClass,
		Classes:       allDayClassReports,
		Groups:        pools,
	}
	rep := &ModelReport{
		Version:               Version,
		GraphVersion:          GraphVersionPlaceholder,
		Method:                Method,
		FittedOn:              in.FittedOn,
		DataHygiene:           in.Hygiene,
		VehiclesInFitting:     in.Vehicles,
		Candidates:            in.Candidates,
		KShortestVerification: in.KShortest,
		EM:                    emReport,
		AllDay:                allDayReport,
		Buckets:               bucketReports,
		BucketSummary:         summary,
		BandCheck:             band,
	}

	allFiniteReport := finiteDeep(rep) && finiteDeep(m)
	checks := EstimateChecks{
		EMItersEquals20:               emReport.Iterations == EMIters && EMIters == 20,
		LogLikelihoodNonDecreasing:    nonDec,
		AllFinite:                     allFiniteReport,
		GroupMedianBands:              band.Pass,
		AtLeast4BucketsN1000:          summary.AtLeast1000 >= 4,
		BucketCountN1000:              summary.AtLeast1000,
		ThinBucketsAllShrunk:          summary.ThinAllShrunk,
		FittingTransitionsAtLeast100k: in.Hygiene.FittingTransitions >= 100000,
		FittingTransitions:            in.Hygiene.FittingTransitions,
	}
	checks.Pass = checks.EMItersEquals20 && checks.LogLikelihoodNonDecreasing && checks.AllFinite &&
		checks.GroupMedianBands && checks.AtLeast4BucketsN1000 && checks.ThinBucketsAllShrunk &&
		checks.FittingTransitionsAtLeast100k
	rep.Checks = checks
	return m, rep, nil
}

// finiteDeep reports whether every float in v (recursively) is finite.
func finiteDeep(v any) bool {
	return finiteValue(reflect.ValueOf(v))
}

func finiteValue(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return true
		}
		return finiteValue(v.Elem())
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		return !math.IsNaN(f) && !math.IsInf(f, 0)
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if !finiteValue(v.Index(i)) {
				return false
			}
		}
	case reflect.Map:
		iter := v.MapRange()
		for iter.Next() {
			if !finiteValue(iter.Value()) {
				return false
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !finiteValue(v.Field(i)) {
				return false
			}
		}
	}
	return true
}

// WriteJSONFile writes v as indented JSON with a trailing newline. Map keys
// are emitted in sorted order by encoding/json, so identical inputs produce
// byte-identical files.
func WriteJSONFile(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
