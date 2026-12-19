package model

import (
	"fmt"
	"math"
	"sort"
)

const (
	// MinSigma is the numerical floor applied to fitted lognormal sigmas.
	MinSigma = 1e-3
	// LLGateTol is the SPEC's log-likelihood monotonicity tolerance.
	LLGateTol = 1e-9
	// MaxBacktrackHalvings bounds the observed-LL safeguard line search.
	MaxBacktrackHalvings = 30

	// MStepMaxIterations bounds the BFGS iterations of one Q-maximizing
	// M-step.
	MStepMaxIterations = 100
	// MStepGradTol is the stopping tolerance on the infinity norm of the
	// gradient of Q/N, where N is the number of fitting observations.
	MStepGradTol = 1e-8
	// MStepRelTol is the relative Q/N stagnation tolerance used as a second
	// stopping criterion.
	MStepRelTol = 1e-14
	// MStepArmijo is the Armijo sufficient-decrease constant.
	MStepArmijo = 1e-4
	// MStepMaxBacktracks bounds the BFGS line-search halvings.
	MStepMaxBacktracks = 60
	// NumParams is the number of scalar parameters of the grouped model:
	// (mu, sigma) for fast/arterial/local rate groups plus junction (muJ,
	// sigmaJ).
	NumParams = 2*NumGroups + 2
)

// ClassState is the lognormal parameter pair of one road group (or, when used
// in reports for one named class, the class inherited group parameters).
type ClassState struct {
	Mu    float64
	Sigma float64
}

// Params is the complete grouped EM parameter vector: (mu, sigma) per road
// group in GroupNames order (fast, arterial, local) plus the junction
// pseudo-class (MuJ, SigmaJ). Every named graph class inherits the parameters
// of its group via GroupOf.
type Params struct {
	Groups [NumGroups]ClassState
	MuJ    float64
	SigmaJ float64
}

// Clone returns a copy of the parameter state.
func (p Params) Clone() Params { return p }

// InitialState returns the fixed initial grouped parameters: fast 45 /
// arterial 28 / local 15 km/h, junction 14 s, group sigma 0.35, junction
// sigma 0.6. These constants are never derived from data.
func InitialState() Params {
	var p Params
	for g := 0; g < NumGroups; g++ {
		kph := InitialSpeedKPH(GroupNames[g])
		p.Groups[g] = ClassState{Mu: math.Log(3.6 / kph), Sigma: InitSigma}
	}
	p.MuJ = math.Log(InitJunctionS)
	p.SigmaJ = InitJunctionSigma
	return p
}

// ObsCandidateInfo caches the per-candidate sufficient statistics needed by
// the E- and M-steps: the set of classes with positive traversed length in the
// candidate (sorted class indices) for integer sample counts, the total
// traversed length per road group (L), the sum of squared traversed portion
// lengths per road group (Sq), and the number of junction units M, which equals
// the number of traversed edge portions including partial first/last edges.
type ObsCandidateInfo struct {
	Classes []uint16
	L       [NumGroups]float64
	Sq      [NumGroups]float64
	M       int
}

// Observation is one fitting transition together with its candidate paths.
type Observation struct {
	T      *Transition
	Cands  []Candidate
	Infos  []ObsCandidateInfo
	Locked bool
	Bucket int
	DT     float64
	LogDT  float64
}

// BuildObservations pairs kept transitions with their candidates and
// precomputes per-candidate class sets, grouped length moments and
// junction-unit counts.
func BuildObservations(trans []Transition, cands [][]Candidate, classNames []string) ([]Observation, error) {
	if len(trans) != len(cands) {
		return nil, fmt.Errorf("model: %d transitions vs %d candidate sets", len(trans), len(cands))
	}
	if len(classNames) == 0 {
		return nil, fmt.Errorf("model: empty graph class list")
	}
	groupOfClass := make([]int, len(classNames))
	for i, name := range classNames {
		groupOfClass[i] = GroupIndexForClass(name)
	}
	obs := make([]Observation, len(trans))
	for i := range trans {
		t := &trans[i]
		if !(t.DtS > 0) || math.IsNaN(t.DtS) || math.IsInf(t.DtS, 0) {
			return nil, fmt.Errorf("model: transition %d has invalid dt_s %v", i, t.DtS)
		}
		cs := cands[i]
		if len(cs) == 0 || len(cs) > MaxCandidates {
			return nil, fmt.Errorf("model: transition %d has %d candidates", i, len(cs))
		}
		infos := make([]ObsCandidateInfo, len(cs))
		for j := range cs {
			info, err := buildCandidateInfo(&cs[j], groupOfClass)
			if err != nil {
				return nil, fmt.Errorf("model: transition %d candidate %d: %w", i, j, err)
			}
			infos[j] = info
		}
		b := BucketIndex(BucketKey(t.Time0))
		if b < 0 {
			return nil, fmt.Errorf("model: transition %d has invalid bucket", i)
		}
		obs[i] = Observation{
			T:      t,
			Cands:  cs,
			Infos:  infos,
			Locked: cs[0].Locked,
			Bucket: b,
			DT:     t.DtS,
			LogDT:  math.Log(t.DtS),
		}
	}
	return obs, nil
}

func buildCandidateInfo(c *Candidate, groupOfClass []int) (ObsCandidateInfo, error) {
	type classLen struct {
		c uint16
		l float64
	}
	agg := make([]classLen, 0, len(c.Portions))
	var info ObsCandidateInfo
	for i := range c.Portions {
		p := &c.Portions[i]
		if int(p.Class) >= len(groupOfClass) {
			return ObsCandidateInfo{}, fmt.Errorf("class index %d out of range", p.Class)
		}
		if math.IsNaN(p.Len) || math.IsInf(p.Len, 0) || p.Len < 0 {
			return ObsCandidateInfo{}, fmt.Errorf("invalid portion length %v", p.Len)
		}
		g := groupOfClass[p.Class]
		if p.Len > 0 {
			info.L[g] += p.Len
			info.Sq[g] += p.Len * p.Len
		}
		found := false
		for j := range agg {
			if agg[j].c == p.Class {
				agg[j].l += p.Len
				found = true
				break
			}
		}
		if !found {
			agg = append(agg, classLen{c: p.Class, l: p.Len})
		}
	}
	sort.Slice(agg, func(i, j int) bool { return agg[i].c < agg[j].c })
	classes := make([]uint16, 0, len(agg))
	for _, a := range agg {
		if a.l > 0 {
			classes = append(classes, a.c)
		}
	}
	info.Classes = classes
	info.M = len(c.Portions)
	return info, nil
}

type momentSet struct {
	groupMean [NumGroups]float64
	groupVar  [NumGroups]float64
	jMean     float64
	jVar      float64
}

func newMomentSet(p *Params) (momentSet, error) {
	var ms momentSet
	for g := 0; g < NumGroups; g++ {
		cs := p.Groups[g]
		if math.IsNaN(cs.Mu) || math.IsInf(cs.Mu, 0) || math.IsNaN(cs.Sigma) || math.IsInf(cs.Sigma, 0) || cs.Sigma < 0 {
			return momentSet{}, fmt.Errorf("model: invalid group %s state (%v, %v)", GroupNames[g], cs.Mu, cs.Sigma)
		}
		m := MeanRate(cs.Mu, cs.Sigma)
		v := math.Expm1(cs.Sigma*cs.Sigma) * m * m
		if !finitePos(m) || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return momentSet{}, fmt.Errorf("model: non-finite moments for group %s", GroupNames[g])
		}
		ms.groupMean[g] = m
		ms.groupVar[g] = v
	}
	if math.IsNaN(p.MuJ) || math.IsInf(p.MuJ, 0) || math.IsNaN(p.SigmaJ) || math.IsInf(p.SigmaJ, 0) || p.SigmaJ < 0 {
		return momentSet{}, fmt.Errorf("model: invalid junction state (%v, %v)", p.MuJ, p.SigmaJ)
	}
	mj := MeanRate(p.MuJ, p.SigmaJ)
	vj := math.Expm1(p.SigmaJ*p.SigmaJ) * mj * mj
	if !finitePos(mj) || math.IsNaN(vj) || math.IsInf(vj, 0) || vj < 0 {
		return momentSet{}, fmt.Errorf("model: non-finite junction moments")
	}
	ms.jMean = mj
	ms.jVar = vj
	return ms, nil
}

// candMoments returns the Fenton-Wilkinson input moments (mean, variance) of
// a candidate path's total travel time: every traversed edge portion
// contributes length * group rate plus one independent junction delay.
func candMoments(info *ObsCandidateInfo, ms *momentSet) (mean, variance float64) {
	for g := 0; g < NumGroups; g++ {
		mean += info.L[g] * ms.groupMean[g]
		variance += info.Sq[g] * ms.groupVar[g]
	}
	mf := float64(info.M)
	mean += mf * ms.jMean
	variance += mf * ms.jVar
	return mean, variance
}

// logDensityFW returns log f(t) for T ~ LogNormal(muFW, s2) moment-matched to
// (mean, variance) by Fenton-Wilkinson, evaluated at t (logT = ln t).
func logDensityFW(mean, variance, logT float64) (float64, error) {
	if !finitePos(mean) || variance < 0 || math.IsNaN(variance) || math.IsInf(variance, 0) {
		return 0, fmt.Errorf("model: invalid path moments mean=%v var=%v", mean, variance)
	}
	s2 := math.Log1p(variance / (mean * mean))
	if s2 < 1e-12 {
		s2 = 1e-12
	}
	s := math.Sqrt(s2)
	mu := math.Log(mean) - 0.5*s2
	z := (logT - mu) / s
	return -logT - math.Log(s) - 0.5*math.Log(2*math.Pi) - 0.5*z*z, nil
}

// evalObs fills means/logf/resp for the active candidates of o and returns
// the observation's contribution to the observed-data log-likelihood and the
// number of active candidates (1 when locked, K when latent).
func evalObs(o *Observation, ms *momentSet, means, logf, resp *[MaxCandidates]float64) (float64, int, error) {
	k := len(o.Cands)
	if o.Locked {
		mean, variance := candMoments(&o.Infos[0], ms)
		lf, err := logDensityFW(mean, variance, o.LogDT)
		if err != nil {
			return 0, 0, err
		}
		means[0] = mean
		logf[0] = lf
		resp[0] = 1
		return lf, 1, nil
	}
	maxLF := math.Inf(-1)
	for p := 0; p < k; p++ {
		mean, variance := candMoments(&o.Infos[p], ms)
		lf, err := logDensityFW(mean, variance, o.LogDT)
		if err != nil {
			return 0, 0, err
		}
		means[p] = mean
		logf[p] = lf
		if lf > maxLF {
			maxLF = lf
		}
	}
	if math.IsInf(maxLF, -1) || math.IsNaN(maxLF) {
		return 0, 0, fmt.Errorf("model: non-finite candidate log-density")
	}
	sum := 0.0
	for p := 0; p < k; p++ {
		sum += math.Exp(logf[p] - maxLF)
	}
	if !(sum > 0) || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return 0, 0, fmt.Errorf("model: invalid candidate density sum")
	}
	lse := maxLF + math.Log(sum)
	for p := 0; p < k; p++ {
		resp[p] = math.Exp(logf[p] - lse)
	}
	return lse - math.Log(float64(k)), k, nil
}

// logLikelihood evaluates the observed-data mixture log-likelihood under p.
func logLikelihood(obs []Observation, p *Params) (float64, error) {
	ms, err := newMomentSet(p)
	if err != nil {
		return 0, err
	}
	var means, logf, resp [MaxCandidates]float64
	total := 0.0
	for i := range obs {
		ll, _, err := evalObs(&obs[i], &ms, &means, &logf, &resp)
		if err != nil {
			return 0, fmt.Errorf("observation %d: %w", i, err)
		}
		total += ll
	}
	if math.IsNaN(total) || math.IsInf(total, 0) {
		return 0, fmt.Errorf("model: non-finite log-likelihood")
	}
	return total, nil
}

// IterRecord is one EM iteration's record in model_report.json.
type IterRecord struct {
	Iteration           int     `json:"iteration"`
	LogLikelihood       float64 `json:"log_likelihood"`
	LogLikelihoodDelta  float64 `json:"log_likelihood_delta"`
	LockedObservations  int     `json:"locked_observations"`
	LatentObservations  int     `json:"latent_observations"`
	LockedActivePaths   int     `json:"locked_active_paths"`
	LatentActivePaths   int     `json:"latent_active_paths"`
	BacktrackSteps      int     `json:"backtrack_steps"`
	AcceptedStep        float64 `json:"accepted_step"`
	Backtracked         bool    `json:"backtracked"`
	MStepIterations     int     `json:"mstep_iterations"`
	MStepConverged      bool    `json:"mstep_converged"`
	MStepLineSearchFail bool    `json:"mstep_line_search_failed"`
	MStepGuard          bool    `json:"mstep_guard_used"`
	MStepGradNorm       float64 `json:"mstep_final_grad_inf_norm"`
	MStepQStart         float64 `json:"mstep_q_start"`
	MStepQEnd           float64 `json:"mstep_q_end"`
	MStepQLift          float64 `json:"mstep_q_lift"`
}

// FitResult is the complete outcome of the 20-iteration EM fit.
type FitResult struct {
	Initial            Params
	Final              Params
	LLSequence         []float64
	Iterations         []IterRecord
	LockedObs          int
	LatentObs          int
	LockedPathSlots    int
	LatentPathSlots    int
	TotalBacktracks    int
	BacktrackedIters   int
	TotalMStepIters    int
	AllMStepConverged  bool
	TotalMStepGuards   int
	TotalMStepLineFail int
}

// mstepTerm is one active candidate contribution to the responsibility-
// weighted complete-data path log-likelihood Q: its grouped length moments,
// junction-unit count, observed log duration and current responsibility.
type mstepTerm struct {
	L  [NumGroups]float64
	Sq [NumGroups]float64
	M  float64
	Y  float64
	R  float64
}

// MStepStats records the outcome of one Q-maximizing M-step.
type MStepStats struct {
	Iterations       int
	Converged        bool
	LineSearchFailed bool
	GuardUsed        bool
	GradNorm         float64 // infinity norm of the gradient of Q (actual scale)
	QStart           float64
	QEnd             float64
}

func paramsToVector(p Params) [NumParams]float64 {
	var x [NumParams]float64
	for g := 0; g < NumGroups; g++ {
		x[2*g] = p.Groups[g].Mu
		x[2*g+1] = p.Groups[g].Sigma
	}
	x[2*NumGroups] = p.MuJ
	x[2*NumGroups+1] = p.SigmaJ
	return x
}

func paramsFromVector(x [NumParams]float64) Params {
	var p Params
	for g := 0; g < NumGroups; g++ {
		p.Groups[g] = ClassState{Mu: x[2*g], Sigma: x[2*g+1]}
	}
	p.MuJ = x[2*NumGroups]
	p.SigmaJ = x[2*NumGroups+1]
	return p
}

func finiteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// evalQ evaluates Q(theta) = sum over active candidate terms of r * log f_p(dt)
// and its analytic gradient with respect to the 8 grouped parameters. The
// additive mixture constants (uniform 1/K priors) are excluded because they do
// not depend on theta. ok is false if theta violates sigma >= MinSigma or any
// intermediate value is non-finite.
func evalQ(terms []mstepTerm, x [NumParams]float64) (q float64, grad [NumParams]float64, ok bool) {
	var mean, variance, dmDmu, dmDsig, dvDmu, dvDsig [NumGroups]float64
	for g := 0; g < NumGroups; g++ {
		mu, sig := x[2*g], x[2*g+1]
		if !finiteFloat(mu) || !finiteFloat(sig) || sig < MinSigma {
			return 0, grad, false
		}
		m := math.Exp(mu + 0.5*sig*sig)
		es2 := math.Exp(sig * sig)
		v := math.Expm1(sig*sig) * m * m
		if !finitePos(m) || !finitePos(es2) || !finiteFloat(v) || v < 0 {
			return 0, grad, false
		}
		mean[g] = m
		variance[g] = v
		dmDmu[g] = m
		dmDsig[g] = m * sig
		dvDmu[g] = 2 * v
		dvDsig[g] = 2 * sig * (2*v + m*m)
		if !finiteFloat(dvDsig[g]) {
			return 0, grad, false
		}
	}
	muJ, sigJ := x[2*NumGroups], x[2*NumGroups+1]
	if !finiteFloat(muJ) || !finiteFloat(sigJ) || sigJ < MinSigma {
		return 0, grad, false
	}
	jMean := math.Exp(muJ + 0.5*sigJ*sigJ)
	jEs2 := math.Exp(sigJ * sigJ)
	jVar := math.Expm1(sigJ*sigJ) * jMean * jMean
	if !finitePos(jMean) || !finitePos(jEs2) || !finiteFloat(jVar) || jVar < 0 {
		return 0, grad, false
	}
	dmJDmu := jMean
	dmJDsig := jMean * sigJ
	dvJDmu := 2 * jVar
	dvJDsig := 2 * sigJ * (2*jVar + jMean*jMean)
	if !finiteFloat(dvJDsig) {
		return 0, grad, false
	}
	const log2Pi = 1.8378770664093453 // ln(2*pi)
	for idx := range terms {
		t := &terms[idx]
		if !(t.R > 0) {
			continue
		}
		m := 0.0
		v := 0.0
		for g := 0; g < NumGroups; g++ {
			m += t.L[g] * mean[g]
			v += t.Sq[g] * variance[g]
		}
		m += t.M * jMean
		v += t.M * jVar
		if !finitePos(m) || !(v >= 0) || !finiteFloat(v) {
			return 0, grad, false
		}
		m2 := m * m
		if !finitePos(m2) {
			return 0, grad, false
		}
		a := v / m2
		s2 := math.Log1p(a)
		if !finiteFloat(s2) {
			return 0, grad, false
		}
		if s2 < 1e-12 {
			s2 = 1e-12
		}
		s := math.Sqrt(s2)
		muFW := math.Log(m) - 0.5*s2
		z := (t.Y - muFW) / s
		lf := -t.Y - math.Log(s) - 0.5*log2Pi - 0.5*z*z
		if !finiteFloat(lf) {
			return 0, grad, false
		}
		q += t.R * lf
		denom := m2 + v
		if !finitePos(denom) {
			return 0, grad, false
		}
		ds2dm := -2 * v / (m * denom)
		ds2dv := 1 / denom
		// A = d log f / d s2 = (z^2 - 1)/(2 s2) - z/(2 s).
		A := (z*z-1)/(2*s2) - z/(2*s)
		dldm := z/(m*s) + A*ds2dm
		dldv := A * ds2dv
		if !finiteFloat(dldm) || !finiteFloat(dldv) {
			return 0, grad, false
		}
		r := t.R
		for g := 0; g < NumGroups; g++ {
			if t.L[g] != 0 {
				grad[2*g] += r * dldm * t.L[g] * dmDmu[g]
				grad[2*g+1] += r * dldm * t.L[g] * dmDsig[g]
			}
			if t.Sq[g] != 0 {
				grad[2*g] += r * dldv * t.Sq[g] * dvDmu[g]
				grad[2*g+1] += r * dldv * t.Sq[g] * dvDsig[g]
			}
		}
		if t.M != 0 {
			grad[2*NumGroups] += r * (dldm*t.M*dmJDmu + dldv*t.M*dvJDmu)
			grad[2*NumGroups+1] += r * (dldm*t.M*dmJDsig + dldv*t.M*dvJDsig)
		}
	}
	if !finiteFloat(q) {
		return 0, grad, false
	}
	for i := 0; i < NumParams; i++ {
		if !finiteFloat(grad[i]) {
			return 0, grad, false
		}
	}
	return q, grad, true
}

func dot8(a, b *[NumParams]float64) float64 {
	s := 0.0
	for i := 0; i < NumParams; i++ {
		s += a[i] * b[i]
	}
	return s
}

func maxAbs8(a *[NumParams]float64) float64 {
	m := 0.0
	for i := 0; i < NumParams; i++ {
		v := math.Abs(a[i])
		if v > m {
			m = v
		}
	}
	return m
}

// maximizeQ deterministically maximizes Q(theta) over the 8 grouped
// parameters starting from start, using BFGS with analytic gradient and an
// Armijo backtracking line search. The objective is scaled by 1/nObs only for
// numerical conditioning (the argmax is unchanged). The returned Q values are
// on the actual Q scale. Starting at start guarantees QEnd >= QStart.
func maximizeQ(terms []mstepTerm, start Params, nObs int) (Params, MStepStats, error) {
	scale := 1.0
	if nObs > 0 {
		scale = 1.0 / float64(nObs)
	}
	x0 := paramsToVector(start)
	q0Raw, g0Raw, ok := evalQ(terms, x0)
	if !ok {
		return Params{}, MStepStats{}, fmt.Errorf("model: Q evaluation failed at start state")
	}
	stats := MStepStats{
		Converged: false,
		GradNorm:  maxAbs8(&g0Raw),
		QStart:    q0Raw,
		QEnd:      q0Raw,
	}
	q := q0Raw * scale
	var g [NumParams]float64
	for i := 0; i < NumParams; i++ {
		g[i] = g0Raw[i] * scale
	}
	if maxAbs8(&g) <= MStepGradTol {
		stats.Converged = true
		return start, stats, nil
	}
	var H [NumParams][NumParams]float64
	h0 := 1.0
	if gi := maxAbs8(&g); gi > 1 {
		h0 = 0.25 / gi
	}
	for i := 0; i < NumParams; i++ {
		H[i][i] = h0
	}
	x := x0
	bestQ := q0Raw
	bestX := x0
	bestGRaw := g0Raw
	for iter := 1; iter <= MStepMaxIterations; iter++ {
		stats.Iterations = iter
		// Ascent direction d = H g for maximizing Q; reset H to identity if
		// not an ascent direction.
		var d [NumParams]float64
		gd := 0.0
		for attempt := 0; attempt < 2; attempt++ {
			for i := 0; i < NumParams; i++ {
				s := 0.0
				for j := 0; j < NumParams; j++ {
					s += H[i][j] * g[j]
				}
				d[i] = s
			}
			gd = dot8(&g, &d)
			if gd > 0 && finiteFloat(gd) {
				break
			}
			for i := 0; i < NumParams; i++ {
				for j := 0; j < NumParams; j++ {
					H[i][j] = 0
				}
				H[i][i] = 1
			}
			for i := 0; i < NumParams; i++ {
				d[i] = g[i]
			}
			gd = dot8(&g, &d)
			if gd > 0 && finiteFloat(gd) {
				break
			}
			// Gradient is zero.
			stats.Converged = true
			stats.GradNorm = maxAbs8(&bestGRaw)
			stats.QEnd = bestQ
			return paramsFromVector(bestX), stats, nil
		}
		// Armijo backtracking line search.
		alpha := 1.0
		accepted := false
		var xNew [NumParams]float64
		var qNew float64
		var gNew [NumParams]float64
		var qNewRaw float64
		var gNewRaw [NumParams]float64
		for bt := 0; bt <= MStepMaxBacktracks; bt++ {
			for i := 0; i < NumParams; i++ {
				xNew[i] = x[i] + alpha*d[i]
			}
			// Enforce sigma >= MinSigma and finiteness by rejecting the trial.
			valid := true
			for i := 0; i < NumParams; i++ {
				if !finiteFloat(xNew[i]) {
					valid = false
					break
				}
			}
			if valid {
				for gidx := 0; gidx < NumGroups+1; gidx++ {
					if xNew[2*gidx+1] < MinSigma {
						valid = false
						break
					}
				}
			}
			if valid {
				qr, gr, okq := evalQ(terms, xNew)
				if okq && finiteFloat(qr) {
					qn := qr * scale
					if qn >= q+MStepArmijo*alpha*gd {
						qNewRaw = qr
						gNewRaw = gr
						qNew = qn
						for i := 0; i < NumParams; i++ {
							gNew[i] = gr[i] * scale
						}
						accepted = true
						break
					}
				}
			}
			alpha *= 0.5
		}
		if !accepted {
			stats.LineSearchFailed = true
			stats.Converged = false
			break
		}
		// BFGS update using s = xNew - x and yv = gNew - g.
		var svec, yvec [NumParams]float64
		s2 := 0.0
		y2 := 0.0
		sy := 0.0
		for i := 0; i < NumParams; i++ {
			svec[i] = xNew[i] - x[i]
			yvec[i] = gNew[i] - g[i]
			s2 += svec[i] * svec[i]
			y2 += yvec[i] * yvec[i]
			sy += svec[i] * yvec[i]
		}
		// H approximates the inverse Hessian of -Q (positive definite for a
		// concave Q); yvec is the gradient change of Q, so the BFGS curvature
		// condition requires s^T yvec < 0.
		if sy < -1e-12*math.Sqrt(s2*y2) && finiteFloat(sy) {
			var Hy [NumParams]float64
			yHy := 0.0
			for i := 0; i < NumParams; i++ {
				sum := 0.0
				for j := 0; j < NumParams; j++ {
					sum += H[i][j] * yvec[j]
				}
				Hy[i] = sum
				yHy += yvec[i] * sum
			}
			coef := (yHy/sy - 1) / sy
			if finiteFloat(coef) {
				var Hnew [NumParams][NumParams]float64
				hok := true
				for i := 0; i < NumParams; i++ {
					for j := 0; j < NumParams; j++ {
						val := H[i][j] - (Hy[i]*svec[j]+svec[i]*Hy[j])/sy + coef*svec[i]*svec[j]
						if !finiteFloat(val) {
							hok = false
							break
						}
						Hnew[i][j] = val
					}
					if !hok {
						break
					}
				}
				if hok {
					H = Hnew
				} else {
					for i := 0; i < NumParams; i++ {
						for j := 0; j < NumParams; j++ {
							H[i][j] = 0
						}
						H[i][i] = 1
					}
				}
			}
		}
		qPrev := q
		x = xNew
		q = qNew
		g = gNew
		qRaw := qNewRaw
		gRaw := gNewRaw
		if qRaw > bestQ {
			bestQ = qRaw
			bestX = x
			bestGRaw = gRaw
		} else if qRaw == bestQ {
			bestX = x
			bestGRaw = gRaw
		}
		gradInf := maxAbs8(&g)
		if gradInf <= MStepGradTol {
			stats.Converged = true
			break
		}
		if q-qPrev <= MStepRelTol*math.Max(1, math.Abs(q)) {
			stats.Converged = true
			break
		}
	}
	stats.QEnd = bestQ
	stats.GradNorm = maxAbs8(&bestGRaw)
	if bestQ < stats.QStart {
		// Numerical safeguard: never return a state with lower Q than start.
		stats.GuardUsed = true
		stats.QEnd = stats.QStart
		stats.GradNorm = maxAbs8(&g0Raw)
		return start, stats, nil
	}
	return paramsFromVector(bestX), stats, nil
}

// emStep performs the E-step under prev and returns responsibility-weighted
// M-step terms plus locked/latent observation counts.
func emStep(obs []Observation, prev *Params, capTerms int) ([]mstepTerm, int, int, error) {
	ms, err := newMomentSet(prev)
	if err != nil {
		return nil, 0, 0, err
	}
	terms := make([]mstepTerm, 0, capTerms)
	lockedCnt, latentCnt := 0, 0
	var means, logf, resp [MaxCandidates]float64
	for i := range obs {
		o := &obs[i]
		if o.Locked {
			lockedCnt++
		} else {
			latentCnt++
		}
		_, kActive, err := evalObs(o, &ms, &means, &logf, &resp)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("observation %d: %w", i, err)
		}
		for p := 0; p < kActive; p++ {
			r := resp[p]
			if !(r > 0) || !finiteFloat(r) {
				continue
			}
			info := &o.Infos[p]
			terms = append(terms, mstepTerm{
				L: info.L, Sq: info.Sq, M: float64(info.M), Y: o.LogDT, R: r,
			})
		}
	}
	return terms, lockedCnt, latentCnt, nil
}

// Fit runs the fixed 20-iteration EM. Candidates and their 50% lock flags are
// fixed before the first iteration. Each iteration performs an E-step under
// the current grouped parameters followed by a deterministic BFGS M-step that
// maximizes the responsibility-weighted Q over the 8 grouped parameters
// starting at the previous parameters. The observed-data log-likelihood is
// evaluated after every M-step; if it ever decreases beyond tolerance, a
// geometric backtracking safeguard in (mu, log sigma) space toward the
// previous parameters is applied (recorded in the iteration record).
func Fit(obs []Observation, initial Params) (*FitResult, error) {
	ll, err := logLikelihood(obs, &initial)
	if err != nil {
		return nil, err
	}
	res := &FitResult{
		Initial:           initial.Clone(),
		LLSequence:        make([]float64, 0, EMIters+1),
		Iterations:        make([]IterRecord, 0, EMIters),
		AllMStepConverged: true,
	}
	res.LLSequence = append(res.LLSequence, ll)
	prev := initial.Clone()
	for i := range obs {
		if obs[i].Locked {
			res.LockedObs++
			res.LockedPathSlots++
		} else {
			res.LatentObs++
			res.LatentPathSlots += len(obs[i].Cands)
		}
	}
	capTerms := res.LockedPathSlots + res.LatentPathSlots
	for iter := 1; iter <= EMIters; iter++ {
		prevLL := res.LLSequence[len(res.LLSequence)-1]
		terms, locked, latent, err := emStep(obs, &prev, capTerms)
		if err != nil {
			return nil, fmt.Errorf("EM iteration %d E-step: %w", iter, err)
		}
		next, mstats, err := maximizeQ(terms, prev, len(obs))
		if err != nil {
			return nil, fmt.Errorf("EM iteration %d M-step: %w", iter, err)
		}
		res.TotalMStepIters += mstats.Iterations
		if !mstats.Converged {
			res.AllMStepConverged = false
		}
		if mstats.LineSearchFailed {
			res.TotalMStepLineFail++
		}
		if mstats.GuardUsed {
			res.TotalMStepGuards++
		}
		llNext, err := logLikelihood(obs, &next)
		if err != nil {
			return nil, fmt.Errorf("EM iteration %d likelihood: %w", iter, err)
		}
		accepted := next
		acceptedLL := llNext
		alpha := 1.0
		steps := 0
		backtracked := false
		if acceptedLL < prevLL {
			backtracked = true
			ok := false
			for s := 1; s <= MaxBacktrackHalvings; s++ {
				a := math.Ldexp(1, -s)
				cand := blendParams(&prev, &next, a)
				candLL, err := logLikelihood(obs, &cand)
				if err != nil {
					return nil, fmt.Errorf("EM iteration %d safeguard: %w", iter, err)
				}
				steps = s
				if candLL >= prevLL {
					accepted = cand
					acceptedLL = candLL
					alpha = a
					ok = true
					break
				}
			}
			if !ok {
				accepted = prev.Clone()
				acceptedLL = prevLL
				alpha = 0
			}
			res.TotalBacktracks += steps
			res.BacktrackedIters++
		}
		if acceptedLL < prevLL-LLGateTol {
			return nil, fmt.Errorf("EM iteration %d: log-likelihood decreased by %.3g", iter, prevLL-acceptedLL)
		}
		prev = accepted
		res.LLSequence = append(res.LLSequence, acceptedLL)
		res.Iterations = append(res.Iterations, IterRecord{
			Iteration:           iter,
			LogLikelihood:       acceptedLL,
			LogLikelihoodDelta:  acceptedLL - prevLL,
			LockedObservations:  locked,
			LatentObservations:  latent,
			LockedActivePaths:   locked,
			LatentActivePaths:   res.LatentPathSlots,
			BacktrackSteps:      steps,
			AcceptedStep:        alpha,
			Backtracked:         backtracked,
			MStepIterations:     mstats.Iterations,
			MStepConverged:      mstats.Converged,
			MStepLineSearchFail: mstats.LineSearchFailed,
			MStepGuard:          mstats.GuardUsed,
			MStepGradNorm:       mstats.GradNorm,
			MStepQStart:         mstats.QStart,
			MStepQEnd:           mstats.QEnd,
			MStepQLift:          mstats.QEnd - mstats.QStart,
		})
	}
	res.Final = prev
	return res, nil
}

// blendParams interpolates between two parameter states in (mu, log sigma)
// space by alpha in [0,1].
func blendParams(a, b *Params, alpha float64) Params {
	var out Params
	for i := 0; i < NumGroups; i++ {
		ca, cb := a.Groups[i], b.Groups[i]
		out.Groups[i] = ClassState{
			Mu:    ca.Mu + alpha*(cb.Mu-ca.Mu),
			Sigma: math.Exp(math.Log(ca.Sigma) + alpha*(math.Log(cb.Sigma)-math.Log(ca.Sigma))),
		}
	}
	out.MuJ = a.MuJ + alpha*(b.MuJ-a.MuJ)
	out.SigmaJ = math.Exp(math.Log(a.SigmaJ) + alpha*(math.Log(b.SigmaJ)-math.Log(a.SigmaJ)))
	return out
}

// ElementStats holds the final-allocation counts of one class or the junction
// pseudo-class. N is the integer count of fitting transitions with at least
// one active candidate (positive responsibility) containing the element; NEff
// is the sum of candidate responsibilities over those active candidates.
type ElementStats struct {
	N    int
	NEff float64
}

func (e *ElementStats) add(r float64) {
	e.NEff += r
}

// BucketRaw holds the final-allocation counts and responsibility-weighted
// M-step terms of one hour bucket, plus the diagnostics of the bucket grouped
// Q-maximization.
type BucketRaw struct {
	N        int
	Classes  []ElementStats
	Junction ElementStats
	Terms    []mstepTerm
}

// FinalAccum holds the final-allocation counts and per-bucket terms used to
// report sample counts and fit bucket parameters.
type FinalAccum struct {
	Classes  []ElementStats
	Junction ElementStats
	Buckets  []BucketRaw
}

// AccumulateFinal recomputes candidate responsibilities under the final
// grouped parameters and accumulates all-day and per-bucket counts and
// bucket M-step terms.
func AccumulateFinal(obs []Observation, p *Params, nClasses int) (*FinalAccum, error) {
	ms, err := newMomentSet(p)
	if err != nil {
		return nil, err
	}
	acc := &FinalAccum{
		Classes: make([]ElementStats, nClasses),
		Buckets: make([]BucketRaw, len(BucketKeys())),
	}
	for b := range acc.Buckets {
		acc.Buckets[b].Classes = make([]ElementStats, nClasses)
	}
	seen := make([]bool, nClasses)
	var means, logf, resp [MaxCandidates]float64
	for i := range obs {
		o := &obs[i]
		if o.Bucket < 0 || o.Bucket >= len(acc.Buckets) {
			return nil, fmt.Errorf("model: observation %d invalid bucket %d", i, o.Bucket)
		}
		bacc := &acc.Buckets[o.Bucket]
		bacc.N++
		_, kActive, err := evalObs(o, &ms, &means, &logf, &resp)
		if err != nil {
			return nil, fmt.Errorf("observation %d: %w", i, err)
		}
		for c := range seen {
			seen[c] = false
		}
		junctionSeen := false
		for p := 0; p < kActive; p++ {
			r := resp[p]
			if !(r > 0) || !finiteFloat(r) {
				continue
			}
			info := &o.Infos[p]
			bacc.Terms = append(bacc.Terms, mstepTerm{
				L: info.L, Sq: info.Sq, M: float64(info.M), Y: o.LogDT, R: r,
			})
			for _, ci := range info.Classes {
				if int(ci) >= nClasses {
					return nil, fmt.Errorf("model: class index %d out of range", ci)
				}
				acc.Classes[ci].add(r)
				bacc.Classes[ci].add(r)
				if !seen[ci] {
					seen[ci] = true
					acc.Classes[ci].N++
					bacc.Classes[ci].N++
				}
			}
			acc.Junction.add(r)
			bacc.Junction.add(r)
			if !junctionSeen {
				junctionSeen = true
				acc.Junction.N++
				bacc.Junction.N++
			}
		}
	}
	return acc, nil
}

// BlendLogMoments blends two lognormal parameter pairs in log-moment space:
// mean and second moment of ln X are interpolated with weight lambda on raw.
func BlendLogMoments(muRaw, sigmaRaw, muParent, sigmaParent, lambda float64) (mu, sigma float64) {
	mu = lambda*muRaw + (1-lambda)*muParent
	sec := lambda*(sigmaRaw*sigmaRaw+muRaw*muRaw) + (1-lambda)*(sigmaParent*sigmaParent+muParent*muParent)
	v := sec - mu*mu
	if v < MinSigma*MinSigma {
		v = MinSigma * MinSigma
	}
	return mu, math.Sqrt(v)
}
