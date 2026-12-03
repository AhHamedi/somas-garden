package main

// Experiments edit only this file (plan.md §11). Package-level variables are
// not allowed in uploaded strategies, so every table is returned by a function.

// Personality holds the parameters drawn for each copy at the start of a run.
type Personality struct {
	Gluttony   float64 `json:"gf"` // g_food: weight on food utility in V
	Engagement float64 `json:"gm"` // g_mind: weight on mind utility in V
	Gamma      int     `json:"ga"` // γ: branching factor of the lookahead
	L          int     `json:"l"`  // lookahead depth
	K          float64 `json:"k"`  // selfishness: weight on our own value
	Empathy    float64 `json:"e"`  // e: weight on the mean of the other residents' values (1 = they count as much as us, together)
	Universal  float64 `json:"u"`  // u: how far we assume the others follow the rule we choose (1 = everyone, 0 = nobody: free-riding)
}

// Spread is the standard deviation of each per-copy draw.
type Spread struct {
	Gluttony, Engagement, Gamma, L, K, Empathy, Universal float64
}

// Profile is one named sub-population of our team.
type Profile struct {
	Name  string
	Share float64
	Mean  Personality
	Sigma Spread
}

// profiles lists the sub-populations. Shares are normalised when drawing.
func profiles() []Profile {
	return []Profile{{
		Name:  "baseline",
		Share: 1,
		Mean:  Personality{Gluttony: 1, Engagement: 1, Gamma: 3, L: 2, K: 1, Empathy: 1, Universal: 1},
		Sigma: Spread{Gluttony: 0.1, Engagement: 0.1, Gamma: 0, L: 0, K: 0.1, Empathy: 0.1},
	}}
}

// Params holds every system tunable from plan.md §12.
type Params struct {
	// Memory bank.
	CM, KM  int
	RhoPrun float64
	// Similarity and transitions.
	Kernel        string // "cosine" or "rbf"
	H             float64
	WS, WA        float64
	ProbMode      string // "softmax" or "normalised"
	Tau           float64
	Kappa         float64
	MemMode       string  // "local": weight state neighbours by action similarity; "level": ignore the action
	KRoot         int     // state neighbours retrieved at the root
	HA            float64 // action-similarity bandwidth in "local" mode
	NA            float64 // action-matched memories needed before the action-local estimate gets half weight
	DayWin        float64 // memories are only matched within this many days of the month of today
	N0            float64 // scored predictions before memory gets half its accuracy weight
	KCand         int     // D2 and D13: residents fully evaluated, chosen by a cheap score
	ECapExtra     int
	PExclSelf     float64 // value we place on our own survival: penalty in V if we are (projected to be) excluded
	PExclOthers   float64 // value we place on each other resident's survival (weighted by e, inside their value)
	BodyRisk      float64
	DiscD         float64 // daily discount on future utility in Ĝ_model (1 = none)
	SancP         float64 // prior chance a quota breach is sanctioned when Justice is held
	WRel          float64
	BetaH, TauAct float64
	BFood, EMax   int
	// Ledger and credit.
	LendDays             float64
	LendRate             float64
	Phi0, Alpha          float64
	WTo, WOut, WDue      float64
	Lambda, WRec, WV     float64
	LambdaS              float64
	ReliefProb           float64
	// D1 placement.
	WSun, WFood, WSoc, WSim, WGreed, TauPlace float64
	PlaceSlack                                float64 // how far over carrying capacity a plot may be expected to be and still be joined
	// D3 harvest.
	WQ    float64
	HMult []float64
	// D6 proposals.
	GateB, GateA, GateBm, GateC, GateTheta, LambdaM float64
	NSim, MMax                                     int
	EtaRel                                         float64
	// D8, D9, D13 transfers.
	EtaDon, EtaGift, EtaExt, EtaPeer, Rho float64
	InsPrior                              float64 // carrots per resident per day assumed paid into relief pools once a plot has Trade
	ReliefMargin                          float64 // each Trade holder sends this × (need ÷ helpers) to a blighted plot
	FeasMargin                            float64 // collective survival guard: meals projected with this extra share
	// D10 sanctions.
	EtaDet float64
	// Empathy.
	WEmp float64
}

func defaultParams() Params {
	return Params{
		CM: 2000, KM: 20, RhoPrun: 0.5,
		Kernel: "rbf", H: 0.7, WS: 1, WA: 3, ProbMode: "softmax", Tau: 0.2,
		Kappa: 2, MemMode: "local", KRoot: 20, HA: 0.15, NA: 3, DayWin: 3, N0: 50, KCand: 8, ECapExtra: 2, PExclSelf: 30, PExclOthers: 100, BodyRisk: 0.25, DiscD: 1, SancP: 0.5, WRel: 1, BetaH: 1, TauAct: 0,
		BFood: 2, EMax: 2,
		LendDays: 60, LendRate: 0.15, Phi0: 0.5, Alpha: 2,
		WTo: 0.5, WOut: 0.4, WDue: 0.4, Lambda: 0.97, WRec: 0.5, WV: 0.5, LambdaS: 0.9,
		ReliefProb: 0.8,
		WSun: 1, WFood: 1, WSoc: 1, WSim: 1, WGreed: 1, TauPlace: 0, PlaceSlack: 0,
		WQ: 0.5, HMult: []float64{0.5, 0.75, 1, 1.25, 1.5, 2},
		GateB: 0, GateA: 1, GateBm: 1, GateC: 1, GateTheta: 0.5, LambdaM: 0.8,
		NSim: 3, MMax: 1, EtaRel: 1,
		EtaDon: 1, EtaGift: 1, EtaExt: 0.5, EtaPeer: 1, Rho: 2, InsPrior: 0.2, ReliefMargin: 1.5, FeasMargin: 0.1,
		EtaDet: 0.5,
		WEmp: 5,
	}
}

// drawPersonality picks a profile by share and draws each parameter from a
// normal distribution around its mean, truncated to a sensible range.
func drawPersonality(seed int64) Personality {
	r := NewRandom(seed)
	ps := profiles()
	total := 0.0
	for _, p := range ps {
		total += p.Share
	}
	u, pick := r.Float64()*total, ps[len(ps)-1]
	for _, p := range ps {
		if u < p.Share {
			pick = p
			break
		}
		u -= p.Share
	}
	norm := func(mean, sd, lo, hi float64) float64 {
		for i := 0; i < 10; i++ {
			x := mean + sd*r.NormFloat64()
			if x >= lo && x <= hi {
				return x
			}
		}
		return clamp(mean, lo, hi)
	}
	m, s := pick.Mean, pick.Sigma
	return Personality{
		Gluttony:   norm(m.Gluttony, s.Gluttony, 0, 3),
		Engagement: norm(m.Engagement, s.Engagement, 0, 3),
		Gamma:      int(norm(float64(m.Gamma), s.Gamma, 1, 8) + 0.5),
		L:          int(norm(float64(m.L), s.L, 1, 5) + 0.5),
		K:          norm(m.K, s.K, 0, 10),
		Empathy:    norm(m.Empathy, s.Empathy, 0, 5),
		Universal:  norm(m.Universal, s.Universal, 0, 1),
	}
}
