package model

import (
	"fmt"
	"math"
	"sort"
)

// CarTrip is one of the five Google Maps car trips hard-coded below (the v1 fit script was removed).
// These are an external check only and are never used for fitting.
type CarTrip struct {
	Name      string
	StartLat  float64
	StartLon  float64
	EndLat    float64
	EndLon    float64
	GoogleMin float64
}

// CarTrips is the fixed list of five Google Maps trips; they are never used for fitting.
var CarTrips = []CarTrip{
	{Name: "Bookshop -> Phoenix Whitefield", StartLat: 12.9742, StartLon: 77.6070, EndLat: 12.9977, EndLon: 77.6966, GoogleMin: 60},
	{Name: "Forum -> Infosys E City", StartLat: 12.9348, StartLon: 77.6113, EndLat: 12.8503, EndLon: 77.6664, GoogleMin: 42},
	{Name: "Orion Mall -> Airport T1", StartLat: 13.0110, StartLon: 77.5552, EndLat: 13.1976, EndLon: 77.7075, GoogleMin: 62},
	{Name: "Esteem Hebbal -> Prestige TP", StartLat: 13.0491, StartLon: 77.5934, EndLat: 12.9423, EndLon: 77.6936, GoogleMin: 61},
	{Name: "Jayanagar 4th B -> Manyata TP", StartLat: 12.9266, StartLon: 77.5835, EndLat: 13.0483, EndLon: 77.6211, GoogleMin: 35},
}

// CarTripResult is one LOOCV row in data/car_check.json.
type CarTripResult struct {
	Name                   string  `json:"name"`
	StartLat               float64 `json:"start_lat"`
	StartLon               float64 `json:"start_lon"`
	EndLat                 float64 `json:"end_lat"`
	EndLon                 float64 `json:"end_lon"`
	GoogleMin              float64 `json:"google_min"`
	StartNode              int     `json:"start_node"`
	EndNode                int     `json:"end_node"`
	StartSnapM             float64 `json:"start_snap_m"`
	EndSnapM               float64 `json:"end_snap_m"`
	ModelRawMin            float64 `json:"model_raw_min"`
	FoldCarScale           float64 `json:"fold_car_scale"`
	PredictedMin           float64 `json:"predicted_min"`
	SignedErrorMin         float64 `json:"signed_error_min"`
	AbsErrorMin            float64 `json:"abs_error_min"`
	AbsErrorPct            float64 `json:"abs_error_pct"`
	OldTableMin            float64 `json:"old_table_min"`
	OldTableSignedErrorMin float64 `json:"old_table_signed_error_min"`
	OldTableAbsErrorMin    float64 `json:"old_table_abs_error_min"`
	OldTableAbsErrorPct    float64 `json:"old_table_abs_error_pct"`
	NewNotWorse            bool    `json:"new_not_worse_than_old"`
	ModelPathEdges         int     `json:"model_path_edges"`
	OldTablePathEdges      int     `json:"old_table_path_edges"`
}

// CarSummary aggregates the LOOCV car check.
type CarSummary struct {
	Trips                    int     `json:"trips"`
	LOOCVMAPEPct             float64 `json:"loocv_mape_pct"`
	WorstAbsErrorMin         float64 `json:"worst_abs_error_min"`
	NewNotWorseCount         int     `json:"new_not_worse_count"`
	NewWorseCount            int     `json:"new_worse_count"`
	OldTableMAPEPct          float64 `json:"old_table_mape_pct"`
	OldTableWorstAbsErrorMin float64 `json:"old_table_worst_abs_error_min"`
	FullFitCarScale          float64 `json:"full_fit_car_scale_informational"`
	ScaleModel               string  `json:"scale_model"`
	ScaleFitMethod           string  `json:"scale_fit_method"`
}

// CarChecks are the T08 gate results.
type CarChecks struct {
	LOOCVMAPEAtMost25     bool    `json:"loocv_mape_le_25_pct"`
	LOOCVMAPEPct          float64 `json:"loocv_mape_pct"`
	WorstAbsErrorAtMost20 bool    `json:"worst_abs_error_le_20_min"`
	WorstAbsErrorMin      float64 `json:"worst_abs_error_min"`
	NotWorseAtLeast3Of5   bool    `json:"new_not_worse_on_at_least_3_of_5"`
	NewNotWorseCount      int     `json:"new_not_worse_count"`
	AllFinite             bool    `json:"all_numbers_finite"`
	Pass                  bool    `json:"pass"`
}

// CarCheckReport is the data/car_check.json document.
type CarCheckReport struct {
	Version     int             `json:"version"`
	ModelFile   string          `json:"model_file"`
	Trips       []CarTripResult `json:"trips"`
	Summary     CarSummary      `json:"summary"`
	Checks      CarChecks       `json:"checks"`
	Pass        bool            `json:"pass"`
	ModelDef    string          `json:"scale_model_definition"`
	BaselineDef string          `json:"baseline_definition"`
	Procedure   string          `json:"procedure"`
}

// RunCarCheck performs the leave-one-out car-speed sanity check with a
// 1-parameter multiplicative scale on the full-data all-day model.
func RunCarCheck(c *GraphCache, ws *Workspace, m *Model) (*CarCheckReport, error) {
	modelCost, err := c.ModelCostTable(m)
	if err != nil {
		return nil, err
	}
	baseCost, err := c.BaselineCostTable()
	if err != nil {
		return nil, err
	}
	n := len(CarTrips)
	results := make([]CarTripResult, n)
	modelMin := make([]float64, n)
	oldMin := make([]float64, n)
	for i, tr := range CarTrips {
		sn, sd := c.G.NearestNode(tr.StartLat, tr.StartLon)
		en, ed := c.G.NearestNode(tr.EndLat, tr.EndLon)
		mEdges, ms, okM := ws.ShortestPath(sn, en, modelCost)
		if !okM || !finitePos(ms) {
			return nil, fmt.Errorf("carcheck: no model route for trip %q", tr.Name)
		}
		oEdges, os, okO := ws.ShortestPath(sn, en, baseCost)
		if !okO || !finitePos(os) {
			return nil, fmt.Errorf("carcheck: no baseline route for trip %q", tr.Name)
		}
		modelMin[i] = ms / 60
		oldMin[i] = os / 60
		results[i] = CarTripResult{
			Name: tr.Name, StartLat: tr.StartLat, StartLon: tr.StartLon, EndLat: tr.EndLat, EndLon: tr.EndLon,
			GoogleMin: tr.GoogleMin, StartNode: sn, EndNode: en, StartSnapM: sd, EndSnapM: ed,
			ModelRawMin: modelMin[i], OldTableMin: oldMin[i],
			ModelPathEdges: len(mEdges), OldTablePathEdges: len(oEdges),
		}
	}
	// LOOCV 1-parameter multiplicative scale fitted by least squares in log
	// space: ln s = mean_j ln(google_j / model_raw_j) over the 4 training trips.
	for i := 0; i < n; i++ {
		sumLog := 0.0
		cnt := 0
		for j := 0; j < n; j++ {
			if j == i {
				continue
			}
			sumLog += math.Log(CarTrips[j].GoogleMin / modelMin[j])
			cnt++
		}
		s := math.Exp(sumLog / float64(cnt))
		pred := s * modelMin[i]
		g := CarTrips[i].GoogleMin
		oldErr := oldMin[i] - g
		errMin := pred - g
		r := &results[i]
		r.FoldCarScale = s
		r.PredictedMin = pred
		r.SignedErrorMin = errMin
		r.AbsErrorMin = math.Abs(errMin)
		r.AbsErrorPct = 100 * math.Abs(errMin) / g
		r.OldTableSignedErrorMin = oldErr
		r.OldTableAbsErrorMin = math.Abs(oldErr)
		r.OldTableAbsErrorPct = 100 * math.Abs(oldErr) / g
		r.NewNotWorse = r.AbsErrorMin <= r.OldTableAbsErrorMin
	}
	sumLogAll := 0.0
	sumPctNew, sumPctOld := 0.0, 0.0
	worstNew, worstOld := 0.0, 0.0
	notWorse := 0
	for i := 0; i < n; i++ {
		sumLogAll += math.Log(CarTrips[i].GoogleMin / modelMin[i])
		r := &results[i]
		sumPctNew += r.AbsErrorPct
		sumPctOld += r.OldTableAbsErrorPct
		if r.AbsErrorMin > worstNew {
			worstNew = r.AbsErrorMin
		}
		if r.OldTableAbsErrorMin > worstOld {
			worstOld = r.OldTableAbsErrorMin
		}
		if r.NewNotWorse {
			notWorse++
		}
	}
	summary := CarSummary{
		Trips:                    n,
		LOOCVMAPEPct:             sumPctNew / float64(n),
		WorstAbsErrorMin:         worstNew,
		NewNotWorseCount:         notWorse,
		NewWorseCount:            n - notWorse,
		OldTableMAPEPct:          sumPctOld / float64(n),
		OldTableWorstAbsErrorMin: worstOld,
		FullFitCarScale:          math.Exp(sumLogAll / float64(n)),
		ScaleModel:               "predicted_min(i) = car_scale * model_raw_min(i); one multiplicative scale per fold",
		ScaleFitMethod:           "least squares in log space on the other 4 trips: ln(scale) = mean_j ln(google_min_j / model_raw_min_j); scale = geometric mean of Google/model ratios",
	}
	rep := &CarCheckReport{
		Version:     Version,
		ModelFile:   "data/model.json",
		Trips:       results,
		Summary:     summary,
		ModelDef:    "predicted_min(i) = car_scale * model_raw_min(i); one multiplicative scale per fold",
		BaselineDef: "old ad-hoc table: shortest path under fast 45 / arterial 36 / local 10 km/h + 14 s junction, from nearest node to nearest node; no car scale applied (baseline compared as-is)",
		Procedure:   "5 Google trips (the fixed CarTrips list in core/model/carcheck.go), never used for fitting. For each held-out trip i, one multiplicative car scale is fitted on the other 4 trips by least squares in log space (geometric mean of Google/model ratios), applied to the model's all-day shortest-path time for trip i, and compared with the old-table shortest-path time and Google minutes. new_not_worse = |err_new| <= |err_old| (ties count as not worse).",
	}
	checks := CarChecks{
		LOOCVMAPEAtMost25:     summary.LOOCVMAPEPct <= 25,
		LOOCVMAPEPct:          summary.LOOCVMAPEPct,
		WorstAbsErrorAtMost20: summary.WorstAbsErrorMin <= 20,
		WorstAbsErrorMin:      summary.WorstAbsErrorMin,
		NotWorseAtLeast3Of5:   notWorse >= 3,
		NewNotWorseCount:      notWorse,
	}
	checks.AllFinite = finiteDeep(rep) && finiteDeep(checks)
	checks.Pass = checks.LOOCVMAPEAtMost25 && checks.WorstAbsErrorAtMost20 && checks.NotWorseAtLeast3Of5 && checks.AllFinite
	rep.Checks = checks
	rep.Pass = checks.Pass
	return rep, nil
}

// SortedTripNames is a deterministic helper for printing checks/tests.
func SortedTripNames() []string {
	out := make([]string, len(CarTrips))
	for i, t := range CarTrips {
		out[i] = t.Name
	}
	sort.Strings(out)
	return out
}
