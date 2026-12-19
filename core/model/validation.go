package model

// The types in this file are the schema of data/validation.json and the
// helpers shared by cmd/validate. They are deterministic: no wall-clock fields
// and no map-iteration-dependent slices.

// ValidationInput records where cmd/validate got its graph, transitions and
// fixes. Exactly one of the matched-files path and the in-memory release
// matcher fallback is used per run.
type ValidationInput struct {
	Mode             string `json:"mode"` // "matched_files" or "release_fallback_in_memory"
	MatchedDir       string `json:"matched_dir,omitempty"`
	TransitionsFile  string `json:"transitions_file,omitempty"`
	FixesFile        string `json:"fixes_file,omitempty"`
	GraphSource      string `json:"graph_source"`
	PingsSource      string `json:"pings_source,omitempty"`
	FallbackMatcher  string `json:"fallback_matcher,omitempty"`
	TransitionsTotal int    `json:"transitions_total"`
	TransitionsFit   int    `json:"fitting_transitions_after_teleport_filter"`
	Fixes            int    `json:"fixes"`
	VehiclesFixes    int    `json:"vehicles_with_fixes"`
	VehiclesTransFit int    `json:"vehicles_with_fitting_transitions"`
}

// TrainFitSummary summarizes the refit performed on the train split.
type TrainFitSummary struct {
	FittedOn             string                 `json:"fitted_on"`
	Observations         int                    `json:"observations"`
	EMIterations         int                    `json:"em_iterations"`
	InitialLogLikelihood float64                `json:"initial_log_likelihood"`
	FinalLogLikelihood   float64                `json:"final_log_likelihood"`
	MaxLogLikelihoodDecr float64                `json:"max_log_likelihood_decrease"`
	LogLikelihoodNonDecr bool                   `json:"log_likelihood_non_decreasing_within_1e-9"`
	AllNumbersFinite     bool                   `json:"all_numbers_finite"`
	Candidates           CandidateStats         `json:"candidates"`
	AllDayJunctionS      float64                `json:"all_day_junction_s"`
	AllDayDefaultClass   string                 `json:"all_day_default_class"`
	AllDayClasses        map[string]ClassParams `json:"all_day_classes"`
}

// ChainTypeReport is one evaluated chain definition (primary transition-linked
// or non-gating literal fixes-only diagnostic).
type ChainTypeReport struct {
	Gating     bool            `json:"gating"`
	Definition string          `json:"definition"`
	BuildStats ChainBuildStats `json:"build_stats_all_fixes"`
	Train      ChainSetStats   `json:"train_vehicles"`
	Test       ChainSetStats   `json:"test_vehicles"`
	Evaluation EvalSet         `json:"evaluation"`
	// ShortestPathDiagnostic is the non-gating site-routing view of the same
	// primary test chains: re-route from the first to the last snapped fix
	// under each cost table. It is reported for transparency and never used
	// in the T07 gate.
	ShortestPathDiagnostic *EvalSet `json:"shortest_path_diagnostic,omitempty"`
}

// ValidationChains holds both chain definitions.
type ValidationChains struct {
	TransitionLinked ChainTypeReport `json:"transition_linked_primary"`
	LiteralFixesOnly ChainTypeReport `json:"literal_fixes_only_diagnostic"`
}

// ValidationGates records the T07 gate results.
type ValidationGates struct {
	OverlapEqZero             bool    `json:"overlap_eq_0"`
	Overlap                   int     `json:"overlap"`
	TestChainsAtLeast500      bool    `json:"test_chains_ge_500"`
	TestChains                int     `json:"test_chains"`
	MAPEAtMost25Pct           bool    `json:"test_mape_le_25_pct"`
	TestMAPEPct               float64 `json:"test_mape_pct"`
	MAEAtMost3p5Min           bool    `json:"test_mae_le_3_5_min"`
	TestMAEMin                float64 `json:"test_mae_min"`
	AbsBiasAtMost10Pct        bool    `json:"test_abs_bias_le_10_pct"`
	TestBiasPct               float64 `json:"test_bias_pct"`
	TestAbsBiasPct            float64 `json:"test_abs_bias_pct"`
	BaselineRelWorseAtLeast10 bool    `json:"baseline_mape_at_least_10pct_relatively_worse"`
	BaselineRelativeWorsePct  float64 `json:"baseline_relative_worse_pct"`
	AllNumbersFinite          bool    `json:"all_numbers_finite"`
	Pass                      bool    `json:"pass"`
}

// ValidationReport is the data/validation.json document.
type ValidationReport struct {
	Version       int              `json:"version"`
	GraphVersion  string           `json:"graphVersion"`
	Input         ValidationInput  `json:"input"`
	Split         VehicleSplit     `json:"split"`
	SplitAsserted bool             `json:"split_overlap_asserted_zero"`
	TrainFit      TrainFitSummary  `json:"train_fit"`
	Chains        ValidationChains `json:"chains"`
	PrimaryDef    string           `json:"primary_chain_definition"`
	LiteralDef    string           `json:"literal_chain_definition"`
	BaselineDef   string           `json:"baseline_definition"`
	Gates         ValidationGates  `json:"gates"`
	Pass          bool             `json:"pass"`
}

// AllFinite reports whether every floating-point value inside v (recursively,
// including struct fields, slice elements and map values) is finite.
func AllFinite(v any) bool { return finiteDeep(v) }

// Definitions recorded in validation.json.
const (
	PrimaryChainDef       = "Transition-linked chain (primary, gating). Duplicate-fix collapse before chain building: fixes are sorted stably by (vehicle_no, time) and repeated rows with identical (vehicle_no, gps_time) are collapsed deterministically keeping the first row in fixes order (input.fixes remains the raw loaded row count; counts are reported in fix_collapse in build_stats). Chains are built on the collapsed fixes: a maximal run of >=5 consecutive fixes of one vehicle where every consecutive pair is an emitted transition with implied_kph <= 90 (non-teleport) and dt_s <= 180 s. Teleports and gaps >180 s or non-emitted pairs break runs. Observed duration = t_last - t_first on the collapsed fixes; predicted duration = model all-day travel time along the chain's own matched path, i.e. the sum over the chain's emitted transitions of every traversed edge portion's length_m * sec_per_m[class] + junction_s (one junction per traversed edge portion, including partial first/last edges). Both the train-fit model and the baseline are evaluated on exactly the same chains and the same matched path. A non-gating shortest-path re-route diagnostic (shortest path between the snapped first and last fix positions under each cost table) is reported separately in shortest_path_diagnostic."
	LiteralChainDef       = "Literal fixes-only chain (non-gating diagnostic), built after the same duplicate-fix collapse as the primary chains (repeated rows with identical (vehicle_no, gps_time) collapsed keeping the first row in the stable (vehicle_no, time)-sorted fixes order; see fix_collapse in build_stats): a maximal run of >=5 consecutive collapsed fixes of one vehicle where consecutive fixes are <=180 s apart, excluding any run that contains a teleport transition (implied_kph > 90) between consecutive fixes. Observed duration = t_last - t_first, so stationary/dwell pairs with no emitted moving transition remain inside the run. A literal chain has no transition path, so it is evaluated with the shortest-path re-route between the snapped first and last fix positions under each cost table; reported for transparency only and never used in the T07 gate."
	ValidationBaselineDef = "Old ad-hoc table: fast 45 / arterial 36 / local 10 km/h + 14 s per traversed edge portion (including partial first/last edges). The primary matched-path evaluation applies those rates to each chain's own matched transitions; the non-gating shortest-path diagnostic and the literal fixes-only chains use suffix+middle+prefix position routing between the snapped first and last fix positions. No car scale and no train/test fitting."
)
