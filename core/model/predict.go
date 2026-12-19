package model

import (
	"fmt"
	"math"
	"sort"
)

// PositionCost returns the predicted travel time in seconds between two
// snapped positions on edges (e0, f0) and (e1, f1), where frac is the
// fraction along the edge from its source node. It mirrors the candidate
// construction and the site routing contract: suffix of the first edge,
// shortest middle path target(e0)->source(e1), prefix of the last edge, with
// one junction_s per traversed edge portion (including partial first/last
// edges); a same-edge forward move is the direct portion.
func (ws *Workspace) PositionCost(c *GraphCache, cost *CostTable, e0 int, f0 float64, e1 int, f1 float64) (float64, bool) {
	if e0 < 0 || e0 >= c.M || e1 < 0 || e1 >= c.M {
		return 0, false
	}
	f0, f1 = clampFrac(f0), clampFrac(f1)
	if math.IsNaN(f0) || math.IsNaN(f1) {
		return 0, false
	}
	if e0 == e1 && f1 >= f0 {
		total := (f1-f0)*c.EdgeLen[e0]*cost.SecPerM[c.EdgeClass[e0]] + cost.JunctionS
		if math.IsNaN(total) || math.IsInf(total, 0) || total < 0 {
			return 0, false
		}
		return total, true
	}
	mid, ok := ws.ShortestCost(int(c.Targets[e0]), int(c.EdgeSource[e1]), cost)
	if !ok {
		return 0, false
	}
	first := (1-f0)*c.EdgeLen[e0]*cost.SecPerM[c.EdgeClass[e0]] + cost.JunctionS
	last := f1*c.EdgeLen[e1]*cost.SecPerM[c.EdgeClass[e1]] + cost.JunctionS
	total := first + mid + last
	if math.IsNaN(total) || math.IsInf(total, 0) || total < 0 {
		return 0, false
	}
	return total, true
}

// Metrics are chain-level evaluation metrics. MAPE and bias are percentages
// (e.g. 12.3 means 12.3%); MAE and median error are minutes.
type Metrics struct {
	Chains            int     `json:"chains"`
	MAPEPct           float64 `json:"mape_pct"`
	MAEMin            float64 `json:"mae_min"`
	BiasPct           float64 `json:"bias_pct"`
	MedianAbsErrorMin float64 `json:"median_abs_error_min"`
	TotalObservedMin  float64 `json:"total_observed_min"`
	TotalPredictedMin float64 `json:"total_predicted_min"`
	MeanObservedMin   float64 `json:"mean_observed_min"`
	MeanPredictedMin  float64 `json:"mean_predicted_min"`
}

// ChainEval is one paired evaluation (observed, model, baseline) of a chain.
type ChainEval struct {
	VehicleNo string
	ObservedS float64
	NewS      float64
	BaseS     float64
}

// EvalSet is the outcome of evaluating a chain set with both the new model
// and the baseline.
type EvalSet struct {
	ChainsInput            int        `json:"chains_input"`
	DroppedNoRouteNew      int        `json:"dropped_no_route_new_model"`
	DroppedNoRouteBaseline int        `json:"dropped_no_route_baseline"`
	Evaluated              int        `json:"chains_evaluated"`
	Prediction             string     `json:"prediction"`
	New                    Metrics    `json:"new_model"`
	Baseline               Metrics    `json:"baseline"`
	Comparison             Comparison `json:"comparison"`
}

// Comparison compares the new model's metrics to the baseline's.
type Comparison struct {
	BaselineRelativeWorsePct  float64 `json:"baseline_relative_worse_pct"`
	MAPEDifferencePctPoints   float64 `json:"mape_difference_pct_points"`
	MAEDifferenceMin          float64 `json:"mae_difference_min"`
	BiasDifferencePctPoints   float64 `json:"bias_difference_pct_points"`
	BaselineAtLeast10PctWorse bool    `json:"baseline_mape_at_least_10pct_relatively_worse"`
}

// ComputeMetrics computes MAPE, MAE, signed bias, and median absolute error
// for a slice of (observed, predicted) pairs. mapes are in percent.
func ComputeMetrics(obs, pred []float64) (Metrics, error) {
	n := len(obs)
	m := Metrics{Chains: n}
	if n == 0 {
		return m, nil
	}
	if len(pred) != n {
		return m, fmt.Errorf("model: ComputeMetrics length mismatch: %d observed, %d predicted", n, len(pred))
	}
	var sumAbsPct, sumAbsS, sumObs, sumPred float64
	absErrs := make([]float64, n)
	for i := 0; i < n; i++ {
		o, p := obs[i], pred[i]
		if !(o > 0) || math.IsNaN(p) || math.IsInf(p, 0) || math.IsNaN(o) || math.IsInf(o, 0) {
			return m, errNonFiniteMetric
		}
		diff := math.Abs(p - o)
		sumAbsPct += diff / o
		sumAbsS += diff
		sumObs += o
		sumPred += p
		absErrs[i] = diff
	}
	sort.Float64s(absErrs)
	med := absErrs[n/2]
	if n%2 == 0 {
		med = 0.5 * (absErrs[n/2-1] + absErrs[n/2])
	}
	m.MAPEPct = 100 * sumAbsPct / float64(n)
	m.MAEMin = sumAbsS / float64(n) / 60
	m.BiasPct = 0
	if sumObs > 0 {
		m.BiasPct = 100 * (sumPred - sumObs) / sumObs
	}
	m.MedianAbsErrorMin = med / 60
	m.TotalObservedMin = sumObs / 60
	m.TotalPredictedMin = sumPred / 60
	m.MeanObservedMin = sumObs / float64(n) / 60
	m.MeanPredictedMin = sumPred / float64(n) / 60
	return m, nil
}

type metricError string

func (e metricError) Error() string { return string(e) }

const errNonFiniteMetric = metricError("model: non-finite metric input")

// EvaluateChains predicts every chain by shortest-path re-routing between the
// snapped first and last fixes with the new model cost table and the baseline
// cost table. Chains where either prediction has no route are dropped and
// counted; both metric sets use the same evaluated chains. This is the
// shortest-path (site routing) diagnostic.
func EvaluateChains(chains []Chain, c *GraphCache, ws *Workspace, newCost, baseCost *CostTable) (EvalSet, []ChainEval, error) {
	res := EvalSet{ChainsInput: len(chains), Prediction: "shortest_path"}
	var evals []ChainEval
	for i := range chains {
		ch := &chains[i]
		newS, okNew := ws.PositionCost(c, newCost, ch.First.Edge, ch.First.Frac, ch.Last.Edge, ch.Last.Frac)
		if !okNew {
			res.DroppedNoRouteNew++
			continue
		}
		baseS, okBase := ws.PositionCost(c, baseCost, ch.First.Edge, ch.First.Frac, ch.Last.Edge, ch.Last.Frac)
		if !okBase {
			res.DroppedNoRouteBaseline++
			continue
		}
		evals = append(evals, ChainEval{
			VehicleNo: ch.VehicleNo,
			ObservedS: ch.ObservedS,
			NewS:      newS,
			BaseS:     baseS,
		})
	}
	return finalizeEval(res, evals)
}

// EvaluateChainsMatchedPath predicts every transition-linked chain along its
// own matched path: the sum of every emitted transition's traversed edge
// portions, each edge costing length_m*sec_per_m[class] + junction_s under the
// supplied cost table. The observed duration is the same t_last - t_first
// chain duration. Both the new model and the baseline are evaluated on the
// same chains and the same matched path. This is the primary (gating)
// travel-time evaluation: it does not re-route the chain between endpoints.
func EvaluateChainsMatchedPath(chains []Chain, c *GraphCache, newCost, baseCost *CostTable) (EvalSet, []ChainEval, error) {
	res := EvalSet{ChainsInput: len(chains), Prediction: "matched_path"}
	var evals []ChainEval
	for i := range chains {
		ch := &chains[i]
		newS, okNew := matchedPathSeconds(ch, c, newCost)
		if !okNew {
			res.DroppedNoRouteNew++
			continue
		}
		baseS, okBase := matchedPathSeconds(ch, c, baseCost)
		if !okBase {
			res.DroppedNoRouteBaseline++
			continue
		}
		evals = append(evals, ChainEval{
			VehicleNo: ch.VehicleNo,
			ObservedS: ch.ObservedS,
			NewS:      newS,
			BaseS:     baseS,
		})
	}
	return finalizeEval(res, evals)
}

// matchedPathSeconds sums the model cost of the chain's matched transitions.
func matchedPathSeconds(ch *Chain, c *GraphCache, cost *CostTable) (float64, bool) {
	if ch == nil || c == nil || cost == nil || len(ch.Transitions) == 0 {
		return 0, false
	}
	total := 0.0
	for i := range ch.Transitions {
		tr := &ch.Transitions[i]
		if len(tr.Edges) == 0 {
			return 0, false
		}
		for _, e := range tr.Edges {
			ci, ok := c.ClassIdx[e.Class]
			if !ok || ci < 0 || ci >= len(cost.SecPerM) {
				return 0, false
			}
			total += e.LengthM*cost.SecPerM[ci] + cost.JunctionS
		}
	}
	if math.IsNaN(total) || math.IsInf(total, 0) || total < 0 {
		return 0, false
	}
	return total, true
}

// finalizeEval computes the new-model, baseline and comparison metrics from a
// shared evaluated-chain slice.
func finalizeEval(res EvalSet, evals []ChainEval) (EvalSet, []ChainEval, error) {
	res.Evaluated = len(evals)
	obs := make([]float64, len(evals))
	predNew := make([]float64, len(evals))
	predBase := make([]float64, len(evals))
	for i := range evals {
		obs[i] = evals[i].ObservedS
		predNew[i] = evals[i].NewS
		predBase[i] = evals[i].BaseS
	}
	mNew, err := ComputeMetrics(obs, predNew)
	if err != nil {
		return res, nil, err
	}
	mBase, err := ComputeMetrics(obs, predBase)
	if err != nil {
		return res, nil, err
	}
	res.New = mNew
	res.Baseline = mBase
	cmp := Comparison{
		MAPEDifferencePctPoints: mBase.MAPEPct - mNew.MAPEPct,
		MAEDifferenceMin:        mBase.MAEMin - mNew.MAEMin,
		BiasDifferencePctPoints: mBase.BiasPct - mNew.BiasPct,
	}
	if mNew.MAPEPct > 0 {
		cmp.BaselineRelativeWorsePct = 100 * (mBase.MAPEPct/mNew.MAPEPct - 1)
	}
	cmp.BaselineAtLeast10PctWorse = mNew.MAPEPct > 0 && mBase.MAPEPct >= 1.10*mNew.MAPEPct
	res.Comparison = cmp
	return res, evals, nil
}
