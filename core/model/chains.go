package model

import (
	"sort"
)

// Chain is a validation unit: a run of matched fixes of one vehicle.
type Chain struct {
	VehicleNo   string
	First, Last Fix
	NumFixes    int
	ObservedS   float64
	Transitions []Transition // populated for transition-linked chains
}

// FixCollapseRule documents the deterministic duplicate-fix collapse applied
// before building validation chains.
const FixCollapseRule = "Repeated rows with identical (vehicle_no, gps_time=t) are collapsed deterministically keeping the first row in the stable (vehicle_no, time)-sorted fixes order; applied only to validation chain building (observed duration remains t_last - t_first on the collapsed fixes); input.fixes stays the raw loaded row count."

// FixCollapseStats records the duplicate-fix collapse applied before chain
// building.
type FixCollapseStats struct {
	Rule                       string `json:"rule"`
	InputRows                  int    `json:"input_rows"`
	UniqueRows                 int    `json:"unique_rows"`
	RepeatedRowsCollapsed      int    `json:"repeated_rows_collapsed"`
	DuplicateVehicleTimeGroups int    `json:"duplicate_vehicle_time_groups"`
}

// CollapseDuplicateFixes deterministically collapses repeated rows with
// identical (vehicle_no, t) keeping the first row in the supplied fixes order
// (fixes are sorted stably by vehicle_no, time by LoadFixes/convertFixes).
func CollapseDuplicateFixes(fixes []Fix) ([]Fix, FixCollapseStats) {
	stats := FixCollapseStats{Rule: FixCollapseRule, InputRows: len(fixes)}
	out := make([]Fix, 0, len(fixes))
	haveKey := false
	inDupGroup := false
	var lastVeh, lastT string
	for i := range fixes {
		f := fixes[i]
		same := haveKey && f.VehicleNo == lastVeh && f.T == lastT
		if same {
			stats.RepeatedRowsCollapsed++
			if !inDupGroup {
				stats.DuplicateVehicleTimeGroups++
				inDupGroup = true
			}
			continue
		}
		out = append(out, f)
		lastVeh, lastT = f.VehicleNo, f.T
		haveKey = true
		inDupGroup = false
	}
	stats.UniqueRows = len(out)
	return out, stats
}

// ChainBuildStats counts what happened while building a chain type.
type ChainBuildStats struct {
	FixCollapse         FixCollapseStats `json:"fix_collapse"`
	MaxGapS             float64          `json:"max_gap_s"`
	MinFixes            int              `json:"min_fixes"`
	RunsAtLeastMinFixes int              `json:"runs_at_least_min_fixes"`
	ExcludedTeleport    int              `json:"excluded_containing_teleport_transition"`
	ExcludedNonPositive int              `json:"excluded_nonpositive_duration"`
	Chains              int              `json:"chains"`
	VehiclesWithChains  int              `json:"vehicles_with_chains"`
}

// BuildTransitionChains builds the primary validation unit: runs of
// consecutive matched fixes (sorted by vehicle, time) where every consecutive
// pair is an emitted non-teleport transition with dt_s <= 180 s, with at
// least 5 fixes. Teleport transitions (implied_kph > 90) are not emitted
// transitions for this purpose, so they break runs. Observed duration is
// t_last - t_first.
func BuildTransitionChains(fixes []Fix, transitions []Transition) ([]Chain, ChainBuildStats) {
	kept := make(map[PairKey]*Transition, len(transitions))
	for i := range transitions {
		t := &transitions[i]
		if t.ImpliedKPH > TeleportKPH {
			continue
		}
		kept[t.Key()] = t
	}
	stats := ChainBuildStats{MaxGapS: 180, MinFixes: 5}
	var out []Chain
	vehicles := make(map[string]struct{})
	i := 0
	for i < len(fixes) {
		j := i + 1
		for j < len(fixes) && fixes[j].VehicleNo == fixes[i].VehicleNo {
			j++
		}
		v := fixes[i].VehicleNo
		runStart := i
		var runTrans []Transition
		closeRun := func(end int) {
			nFixes := end - runStart
			if nFixes < 5 {
				return
			}
			stats.RunsAtLeastMinFixes++
			first, last := fixes[runStart], fixes[end-1]
			obs := last.Time.Sub(first.Time).Seconds()
			if !(obs > 0) {
				stats.ExcludedNonPositive++
				return
			}
			trs := make([]Transition, len(runTrans))
			copy(trs, runTrans)
			out = append(out, Chain{
				VehicleNo:   v,
				First:       first,
				Last:        last,
				NumFixes:    nFixes,
				ObservedS:   obs,
				Transitions: trs,
			})
			vehicles[v] = struct{}{}
		}
		for k := i; k < j; k++ {
			if k > i {
				a, b := fixes[k-1], fixes[k]
				key := KeyOf(v, a.Time, b.Time)
				tr, ok := kept[key]
				qualifies := ok && tr.DtS <= 180 && b.Time.After(a.Time)
				if qualifies {
					runTrans = append(runTrans, *tr)
				} else {
					closeRun(k)
					runStart = k
					runTrans = nil
				}
			}
		}
		closeRun(j)
		i = j
	}
	stats.Chains = len(out)
	stats.VehiclesWithChains = len(vehicles)
	return out, stats
}

// BuildLiteralChains builds the non-gating diagnostic chain type: runs of
// consecutive matched fixes with gap <= 180 s and at least 5 fixes, excluding
// runs containing any teleport transition (implied_kph > 90) between
// consecutive fixes. Observed duration is t_last - t_first, so dwell and
// stationary pairs (which have no emitted transition) remain inside.
func BuildLiteralChains(fixes []Fix, allTransitions []Transition) ([]Chain, ChainBuildStats) {
	tele := make(map[PairKey]struct{})
	for i := range allTransitions {
		t := &allTransitions[i]
		if t.ImpliedKPH > TeleportKPH {
			tele[t.Key()] = struct{}{}
		}
	}
	stats := ChainBuildStats{MaxGapS: 180, MinFixes: 5}
	var out []Chain
	vehicles := make(map[string]struct{})
	i := 0
	for i < len(fixes) {
		j := i + 1
		for j < len(fixes) && fixes[j].VehicleNo == fixes[i].VehicleNo {
			j++
		}
		v := fixes[i].VehicleNo
		runStart := i
		hasTeleport := false
		closeRun := func(end int) {
			nFixes := end - runStart
			if nFixes < 5 {
				return
			}
			stats.RunsAtLeastMinFixes++
			if hasTeleport {
				stats.ExcludedTeleport++
				return
			}
			first, last := fixes[runStart], fixes[end-1]
			obs := last.Time.Sub(first.Time).Seconds()
			if !(obs > 0) {
				stats.ExcludedNonPositive++
				return
			}
			out = append(out, Chain{
				VehicleNo: v,
				First:     first,
				Last:      last,
				NumFixes:  nFixes,
				ObservedS: obs,
			})
			vehicles[v] = struct{}{}
		}
		for k := i; k < j; k++ {
			if k > i {
				a, b := fixes[k-1], fixes[k]
				gap := b.Time.Sub(a.Time).Seconds()
				if gap <= 180 {
					if _, isTele := tele[KeyOf(v, a.Time, b.Time)]; isTele {
						hasTeleport = true
					}
				} else {
					closeRun(k)
					runStart = k
					hasTeleport = false
				}
			}
		}
		closeRun(j)
		i = j
	}
	stats.Chains = len(out)
	stats.VehiclesWithChains = len(vehicles)
	return out, stats
}

// ChainSetStats summarizes a subset of chains (e.g. test vehicles).
type ChainSetStats struct {
	Chains             int `json:"chains"`
	VehiclesWithChains int `json:"vehicles_with_chains"`
}

// ChainStatsOf counts chains and distinct vehicles in a chain slice.
func ChainStatsOf(chains []Chain) ChainSetStats {
	veh := make(map[string]struct{}, len(chains))
	for i := range chains {
		veh[chains[i].VehicleNo] = struct{}{}
	}
	return ChainSetStats{Chains: len(chains), VehiclesWithChains: len(veh)}
}

// FilterChainsByVehicles keeps chains whose vehicle is in set.
func FilterChainsByVehicles(chains []Chain, set map[string]struct{}) []Chain {
	out := make([]Chain, 0, len(chains))
	for i := range chains {
		if _, ok := set[chains[i].VehicleNo]; ok {
			out = append(out, chains[i])
		}
	}
	return out
}

// SortedUniqueVehicles returns sorted distinct vehicle numbers in fixes or
// transitions.
func SortedUniqueVehicles(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	for _, v := range items {
		seen[v] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}
