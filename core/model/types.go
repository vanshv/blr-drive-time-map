// Package model implements the Hunter, Herring, Abbeel & Bayen (2009)
// travel-time model adapted to road-class level, together with the routing
// cost, candidate-path, data-hygiene and evaluation helpers shared by
// cmd/estimate, cmd/validate and cmd/carcheck.
//
// Standard library only. The Model type, its loader (Load/LoadBytes) and the
// routing cost table are pure Go and safe to compile to WebAssembly.
package model

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"time"
)

const (
	// Version is the model.json schema version.
	Version = 1
	// GraphVersionPlaceholder is written to model.json; the site build
	// overwrites it with the real graph hash.
	GraphVersionPlaceholder = "1"
	// DefaultClass is used by the routing formula for unknown class names.
	DefaultClass = "residential"
	// ThinThreshold is the sample-count threshold below which a class (within
	// its road group) or an hour bucket is shrunk toward its parent estimate.
	ThinThreshold = 500
	// PriorStrength is the empirical-Bayes prior pseudo-count used when
	// blending a thin class or bucket toward its parent.
	PriorStrength = 500.0
	// EMIters is the fixed number of EM iterations.
	EMIters = 20
	// MaxCandidates is the maximum number of candidate paths per transition.
	MaxCandidates = 4
	// LockGapFraction implements the paper's 50% gap rule: the shortest
	// candidate is locked (probability one) when its cost is at most 50% of
	// the second-shortest candidate's cost.
	LockGapFraction = 0.5
	// TeleportKPH is the implied-speed threshold above which a transition is
	// treated as a GPS teleport and dropped from fitting and validation chains.
	TeleportKPH = 90.0
	// SplitSeed is the fixed seed for the 90/10 vehicle split.
	SplitSeed = 42
)

// Fixed initial parameters used for the first E-step and for candidate-path
// generation. They are constants so candidate sets never depend on the data
// being fitted (no leakage in held-out validation).
const (
	InitSpeedFastKPH     = 45.0
	InitSpeedArterialKPH = 28.0
	InitSpeedLocalKPH    = 15.0
	InitJunctionS        = 14.0
	InitSigma            = 0.35
	InitJunctionSigma    = 0.6
)

// Method describes the fitting procedure stored in model.json.
const Method = "Hunter et al. (2009) EM adapted to road-class groups: 8 grouped lognormal parameters (fast/arterial/local per-metre rate groups R_g ~ LogNormal(mu_g, sigma_g^2) in seconds per metre, with every named graph class inheriting its group's parameters; junction-delay pseudo-class J ~ LogNormal(mu_J, sigma_J^2) per traversed edge portion), up to 4 candidate paths (k-shortest) fixed under the initial cost table with the 50% gap lock, observed-data Fenton-Wilkinson lognormal mixture path likelihood, and a generalized M-step that maximizes the responsibility-weighted Q over the 8 grouped parameters by deterministic BFGS with analytic gradient starting from the previous parameters, exactly 20 outer iterations; weekday/weekend x IST hour buckets fitted with grouped Q-maximization under fixed final-all-day responsibilities and shrunk toward all-day when n < 500."

// Road-group indexing shared by the grouped model. GroupNames is the fixed
// parameter-vector order (fast, arterial, local).
const (
	GroupFast = iota
	GroupArterial
	GroupLocal
	NumGroups = 3
)

// GroupNames lists the road groups in parameter-vector order.
var GroupNames = [NumGroups]string{"fast", "arterial", "local"}

// GroupIndexForName maps a road-group name to its parameter-vector index.
func GroupIndexForName(name string) int {
	switch name {
	case "fast":
		return GroupFast
	case "arterial":
		return GroupArterial
	default:
		return GroupLocal
	}
}

// GroupIndexForClass maps a normalized graph highway class to its road-group
// index using the same grouping as GroupOf.
func GroupIndexForClass(class string) int {
	return GroupIndexForName(GroupOf(class))
}

// ClassParams is one road class's reported parameters (inherited from its
// fitted road group in the all-day model). SecPerM is the mean rate
// exp(mu + sigma^2/2) used by the deterministic routing formula;
// kmh = 3.6 * exp(-mu) is the median speed.
type ClassParams struct {
	SecPerM float64 `json:"sec_per_m"`
	Mu      float64 `json:"mu"`
	Sigma   float64 `json:"sigma"`
	Kmh     float64 `json:"kmh"`
	N       int     `json:"n"`
	Shrunk  bool    `json:"shrunk"`
}

// AllDay holds the all-day model used for routing by the site and checks.
type AllDay struct {
	JunctionS    float64                `json:"junction_s"`
	DefaultClass string                 `json:"default_class"`
	Classes      map[string]ClassParams `json:"classes"`
}

// Bucket holds one weekday/weekend x hour bucket. Shrunk is true when the
// bucket has fewer than ThinThreshold fitting transitions.
type Bucket struct {
	N         int                    `json:"n"`
	Shrunk    bool                   `json:"shrunk"`
	JunctionS float64                `json:"junction_s"`
	Classes   map[string]ClassParams `json:"classes"`
}

// Meta carries provenance and definitions for readers of model.json.
type Meta struct {
	FittedOn            string  `json:"fitted_on"`
	SplitSeed           int     `json:"split_seed,omitempty"`
	Vehicles            int     `json:"vehicles"`
	TransitionsTotal    int     `json:"transitions_total"`
	TeleportsDropped    int     `json:"transitions_dropped_implied_kph_gt_90"`
	TransitionsUsed     int     `json:"transitions_used"`
	EMIterations        int     `json:"em_iterations"`
	SecPerMDefinition   string  `json:"sec_per_m_definition"`
	KmhDefinition       string  `json:"kmh_definition"`
	JunctionDefinition  string  `json:"junction_s_definition"`
	BucketDefinition    string  `json:"bucket_definition"`
	BucketTimeSource    string  `json:"bucket_time_source"`
	ThinThreshold       int     `json:"thin_threshold"`
	PriorStrength       float64 `json:"prior_strength"`
	ShrinkageDefinition string  `json:"shrinkage_definition"`
	CostFormula         string  `json:"routing_cost_formula"`
}

// Model is the data/model.json document.
type Model struct {
	Version      int               `json:"version"`
	GraphVersion string            `json:"graphVersion"`
	Method       string            `json:"method"`
	AllDay       AllDay            `json:"all_day"`
	Buckets      map[string]Bucket `json:"buckets"`
	Meta         Meta              `json:"meta"`
}

// Definitions shared by meta and reports.
const (
	SecPerMDefinition  = "sec_per_m = exp(mu_g + sigma_g^2/2): mean seconds per metre of the road-group lognormal rate R_g ~ LogNormal(mu_g, sigma_g^2) (seconds per metre); every named class in the group reports the same group parameters. Groups: fast={motorway,motorway_link,trunk,trunk_link}, arterial={primary,primary_link,secondary,secondary_link}, local=all other graph classes."
	KmhDefinition      = "kmh = 3.6 * exp(-mu_g): median speed of the class's road group in km/h (the rate median is exp(mu_g) s/m); all classes in a group share the same median speed."
	JunctionDefinition = "junction_s = exp(mu_J + sigma_J^2/2): mean delay of the junction pseudo-class J ~ LogNormal(mu_J, sigma_J^2), one independent delay per traversed edge portion (including partial first/last edges)."
	CostFormula        = "edge_time_s = length_m * all_day.classes[class].sec_per_m + all_day.junction_s; unknown class names use all_day.default_class. A path sums this over its traversed edge portions; all classes in a road group share the same sec_per_m."
	BucketDefinition   = "key = <weekday|weekend>_<HH> from t0 in IST (UTC+05:30), HH zero-padded 00..23; weekday = Mon..Fri, weekend = Sat..Sun. Bucket raw parameters are the grouped (mu_g, sigma_g per road group and mu_J, sigma_J) parameters that maximize the responsibility-weighted path Q under the fixed final all-day responsibilities of the bucket's transitions (deterministic BFGS initialized at the all-day parameters); buckets with n < 500 are shrunk toward all-day with lambda = n/(n+500) (log-moment blend) and marked shrunk=true; in thick buckets (n >= 500) a class with n_c < 500 is shrunk toward its all-day class with lambda = n_c/(n_c+500) and marked shrunk=true."
	ShrinkageDef       = "Every named class inherits its road group's fitted all-day (mu_g, sigma_g). A class with n < 500 is marked shrunk=true and reported with lambda = n/(n+500) (lambda = 0 when n = 0) blending its raw class log-moments (= its group's) toward the pooled group log-moments (the same fitted group parameters) in log-moment space, so the reported class value remains the fitted group value; classes with n >= 500 are unshrunk (lambda = 1) and also report the group value. Groups: fast={motorway,motorway_link,trunk,trunk_link}, arterial={primary,primary_link,secondary,secondary_link}, local=all other graph classes."
	GroupMedianDef     = "group median speed = weighted median of the reported member-class median speeds kmh = 3.6*exp(-mu_g) over the group's classes with n > 0, weights = class n (number of fitting transitions contributing to the class); all member classes share the group's 3.6*exp(-mu_g), so the reported median equals the group median speed and the smallest kmh whose cumulative weight reaches at least half the group's total weight is reported."
)

// GroupOf returns the road group ("fast", "arterial", "local") of a normalized
// graph highway class, using the same grouping as the v1 fit script.
func GroupOf(class string) string {
	switch class {
	case "motorway", "motorway_link", "trunk", "trunk_link":
		return "fast"
	case "primary", "primary_link", "secondary", "secondary_link":
		return "arterial"
	default:
		return "local"
	}
}

// GroupClasses returns the member classes of each group among graphClasses.
func GroupClasses(graphClasses []string) map[string][]string {
	out := map[string][]string{"fast": {}, "arterial": {}, "local": {}}
	for _, c := range graphClasses {
		g := GroupOf(c)
		out[g] = append(out[g], c)
	}
	for g := range out {
		sort.Strings(out[g])
	}
	return out
}

// GroupBands are the SPEC sanity bands (km/h) for the group median speeds.
var GroupBands = map[string][2]float64{
	"fast":     {30, 80},
	"arterial": {15, 50},
	"local":    {8, 30},
}

// InitParams returns the fixed initial (mu, sigma) per class name and for the
// junction pseudo-class.
func InitParams(classes []string) (mu, sigma map[string]float64, muJ, sigmaJ float64) {
	mu = make(map[string]float64, len(classes))
	sigma = make(map[string]float64, len(classes))
	for _, c := range classes {
		kph := InitSpeedLocalKPH
		switch GroupOf(c) {
		case "fast":
			kph = InitSpeedFastKPH
		case "arterial":
			kph = InitSpeedArterialKPH
		}
		mu[c] = math.Log(3.6 / kph)
		sigma[c] = InitSigma
	}
	return mu, sigma, math.Log(InitJunctionS), InitJunctionSigma
}

// InitialSpeedKPH returns the fixed initial speed of a group for reports.
func InitialSpeedKPH(group string) float64 {
	switch group {
	case "fast":
		return InitSpeedFastKPH
	case "arterial":
		return InitSpeedArterialKPH
	default:
		return InitSpeedLocalKPH
	}
}

// MeanRate returns exp(mu + sigma^2/2), the mean seconds per metre.
func MeanRate(mu, sigma float64) float64 { return math.Exp(mu + 0.5*sigma*sigma) }

// MedianSpeedKPH returns 3.6 * exp(-mu), the median speed in km/h.
func MedianSpeedKPH(mu float64) float64 { return 3.6 * math.Exp(-mu) }

// Load reads and validates model.json from disk.
func Load(path string) (*Model, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m, err := LoadBytes(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// LoadBytes parses and validates an in-memory model.json image.
func LoadBytes(data []byte) (*Model, error) {
	var m Model
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("model: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Validate checks the structural and numerical invariants of a model.
func (m *Model) Validate() error {
	if m.Version != Version {
		return fmt.Errorf("model: unsupported version %d", m.Version)
	}
	if m.Method == "" {
		return fmt.Errorf("model: missing method")
	}
	if m.AllDay.DefaultClass == "" {
		return fmt.Errorf("model: missing all_day.default_class")
	}
	if !finitePos(m.AllDay.JunctionS) {
		return fmt.Errorf("model: invalid all_day.junction_s %v", m.AllDay.JunctionS)
	}
	if len(m.AllDay.Classes) == 0 {
		return fmt.Errorf("model: all_day.classes is empty")
	}
	for name, c := range m.AllDay.Classes {
		if err := validateClass(name, c, false); err != nil {
			return err
		}
	}
	if m.Buckets == nil {
		return fmt.Errorf("model: buckets is missing")
	}
	for key, b := range m.Buckets {
		if !finitePos(b.JunctionS) {
			return fmt.Errorf("model: bucket %s invalid junction_s %v", key, b.JunctionS)
		}
		if b.N < 0 {
			return fmt.Errorf("model: bucket %s negative n", key)
		}
		if len(b.Classes) == 0 {
			return fmt.Errorf("model: bucket %s has no classes", key)
		}
		for name, c := range b.Classes {
			if err := validateClass(key+"/"+name, c, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateClass(where string, c ClassParams, bucket bool) error {
	for _, v := range []float64{c.SecPerM, c.Mu, c.Sigma, c.Kmh} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("model: %s has non-finite parameter", where)
		}
	}
	if c.SecPerM <= 0 || c.Kmh <= 0 || c.Sigma < 0 {
		return fmt.Errorf("model: %s has non-positive parameter", where)
	}
	if c.N < 0 {
		return fmt.Errorf("model: %s has negative n", where)
	}
	_ = bucket
	return nil
}

func finitePos(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}

// AllClassParams returns the set of all-day class parameters and junction
// delay as flat maps keyed by class name, used to build a CostTable.
func (m *Model) AllClassParams() (secPerM map[string]float64, junctionS float64) {
	secPerM = make(map[string]float64, len(m.AllDay.Classes))
	for name, c := range m.AllDay.Classes {
		secPerM[name] = c.SecPerM
	}
	return secPerM, m.AllDay.JunctionS
}

// BucketClassParams returns the parameters of one bucket (or false if the
// bucket does not exist).
func (m *Model) BucketClassParams(key string) (secPerM map[string]float64, junctionS float64, ok bool) {
	b, found := m.Buckets[key]
	if !found {
		return nil, 0, false
	}
	secPerM = make(map[string]float64, len(b.Classes))
	for name, c := range b.Classes {
		secPerM[name] = c.SecPerM
	}
	return secPerM, b.JunctionS, true
}

// IST is Indian Standard Time (UTC+05:30), used for all hour buckets.
var IST = time.FixedZone("IST", 5*3600+30*60)

// BucketKeys lists all 48 bucket keys in a fixed order.
func BucketKeys() []string {
	keys := make([]string, 0, 48)
	for _, day := range []string{"weekday", "weekend"} {
		for h := 0; h < 24; h++ {
			keys = append(keys, bucketKeyName(day, h))
		}
	}
	return keys
}

func bucketKeyName(day string, hour int) string {
	return day + "_" + string([]byte{'0' + byte(hour/10), '0' + byte(hour%10)})
}

// BucketKey returns the weekday/weekend x hour key of t in IST (UTC+05:30).
// Weekday is Monday..Friday; weekend is Saturday..Sunday.
func BucketKey(t time.Time) string {
	ist := t.In(IST)
	day := "weekday"
	if wd := ist.Weekday(); wd == time.Saturday || wd == time.Sunday {
		day = "weekend"
	}
	return bucketKeyName(day, ist.Hour())
}

// BucketIndex maps a bucket key to 0..47 in BucketKeys order.
func BucketIndex(key string) int {
	for i, k := range BucketKeys() {
		if k == key {
			return i
		}
	}
	return -1
}
