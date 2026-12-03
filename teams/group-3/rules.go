package main

import (
	"math"
	"slices"
)

// Rules model (plan.md §6 f_model, Phase 3): simulate the rest of today on our
// plot, then value each resident with V (plan.md §7).

// simOpts overrides parts of the simulated day.
type simOpts struct {
	queue     []int           // harvest order; nil uses the plot's
	myReq     float64         // our harvest request; < 0 uses the heuristic
	myEat     float64         // < 0 uses the heuristic
	myThink   float64         // < 0 uses the heuristic
	give      map[int]float64 // carrots we hand to residents today (donation, resident donation, gift)
	giveOut   float64         // carrots we send off the plot
	fine      map[int]float64 // fines we issue
	quota     float64         // < 0 means no quota
	enforced  bool            // a Justice holder exists
	reliefP   float64         // chance blight relief arrives
	midQueue  bool            // random harvest order: assume the middle of the queue
}

func (s *State) baseOpts() simOpts {
	pi := s.mp()
	o := simOpts{myReq: -1, myEat: -1, myThink: -1, quota: -1}
	if pi < 0 {
		return o
	}
	p := s.V.Plots[pi]
	if q, ok := p.Rules["quota"]; ok && q.Mode == "limited" {
		o.quota = q.Amount
	}
	o.enforced = s.role(pi, "justice") >= 0
	if t := s.role(pi, "trade"); t >= 0 {
		o.reliefP = s.reliefProb(t)
	}
	o.midQueue = p.Rules["harvestOrder"].Mode == "random"
	return o
}

func (s *State) reliefProb(trade int) float64 {
	q := 0.5
	if trade != s.Self {
		q = s.cs(trade)
	}
	return s.Par.ReliefProb * clamp(2*q, 0, 1)
}

type simA struct {
	id                 int
	food, body, mind   float64
	tuf, tum, raw0     float64
	dead               bool
}

// simResult holds V and today's predicted raw score gain for each resident.
type simResult struct {
	ids  []int // ids[0] is us
	v    []float64
	gain []float64
	rel  float64 // relationship value included in v[0]
}

func (s *State) residents() []int {
	return append([]int{s.Self}, s.others()...)
}

func (s *State) heurEat(food float64) float64 {
	need := float64(s.V.Settings.DailyFood)
	if food <= need {
		return food
	}
	return need + math.Min(float64(s.Par.EMax), math.Max(0, food-need-float64(s.Par.BFood)))
}

func (s *State) simulate(o simOpts) simResult {
	v, st, par := s.V, s.V.Settings, s.Par
	pi := s.mp()
	ids := s.residents()
	need := float64(st.DailyFood)
	ag := make([]simA, len(ids))
	idx := map[int]int{}
	for i, id := range ids {
		r := s.rec(id)
		a := simA{id: id, food: r.Food, body: r.Body, mind: r.Mind, tuf: r.TUf, tum: r.TUm}
		if id == s.Self {
			a.food, a.body, a.mind = float64(v.Self.Food), v.Self.Body, v.Self.Mind-v.Self.Pledges["local"]
		}
		a.raw0 = a.tuf + a.tum
		ag[i], idx[id] = a, i
	}
	ph := phaseCode(v.Phase)
	S := s.stockOf(pi)
	capOf := func(id int) float64 {
		if s.role(pi, "trade") == id {
			return float64(st.RepresentativeCapacity)
		}
		return float64(st.PersonalCapacity)
	}
	if ph <= 2 {
		T := s.target(pi)
		q := o.queue
		if q == nil {
			q = s.baseQueue()
		}
		if o.midQueue {
			q = moveTo(q, s.Self, len(q)/2)
		}
		for _, id := range q {
			i, ok := idx[id]
			if !ok {
				continue
			}
			a := &ag[i]
			req := o.myReq
			if id != s.Self || req < 0 {
				req = math.Round(s.gFood(id) * T)
				if id == s.Self {
					req = math.Round(T)
				}
				if o.quota >= 0 && id != s.Self {
					if o.enforced {
						req = math.Min(req, o.quota)
					} else {
						req = (req + math.Min(req, o.quota)) / 2
					}
				}
			}
			got := math.Max(0, math.Min(req, math.Min(S, capOf(id)-a.food)))
			a.food += got
			S -= got
		}
	}
	if ph <= 5 {
		me := &ag[0]
		for id, n := range o.give {
			n = math.Min(n, me.food)
			me.food -= n
			if i, ok := idx[id]; ok {
				ag[i].food += n
			}
		}
		me.food -= math.Min(o.giveOut, me.food)
		for id, n := range o.fine {
			if i, ok := idx[id]; ok {
				ag[i].food -= math.Min(n, ag[i].food)
			}
		}
		// Others repay what they owe us (plan.md §8.1).
		for i := 1; i < len(ag); i++ {
			rep := s.phi(ag[i].id) * s.owed(ag[i].id) / par.LendDays
			rep = math.Min(rep, math.Max(0, ag[i].food-need))
			ag[i].food -= rep
			me.food += rep
		}
	}
	if ph <= 6 {
		for i := range ag {
			a := &ag[i]
			eat, think := s.heurEat(a.food), math.Max(0, a.mind)
			if i == 0 {
				if o.myEat >= 0 {
					eat = math.Min(o.myEat, a.food)
				}
				if o.myThink >= 0 {
					think = math.Min(o.myThink, think)
				}
			}
			a.food -= eat
			a.tuf += st.OvereatingReward * math.Max(0, eat-need)
			a.tum += st.ThinkingReward * think
			a.mind -= think
			a.body = math.Min(st.BodyCapacity, a.body+eat-need)
			a.dead = a.body <= 0
		}
	}
	g := float64(st.DailyGrowthPercent) / 100
	capf := 0.0
	if pi >= 0 {
		capf = float64(v.Plots[pi].Capacity)
	}
	S2 := math.Min(capf, S*(1+g))
	drem := float64(st.Days - v.Day)
	regen := 0.0
	if pi >= 0 {
		regen = v.Plots[pi].Regeneration
	}
	n := float64(len(ids))
	res := simResult{ids: ids, v: make([]float64, len(ids)), gain: make([]float64, len(ids))}
	for i, a := range ag {
		gf, gm := s.gFood(a.id), s.gMind(a.id)
		tu := gf*a.tuf + gm*a.tum
		res.gain[i] = a.tuf + a.tum - a.raw0
		if a.dead {
			res.v[i] = tu - par.PExcl
			continue
		}
		cf, cm, short := s.gModel(S2, capf, n, drem, a.food, a.body, regen, o.reliefP)
		res.v[i] = tu + gf*cf + gm*cm - par.PExcl*short
	}
	// Relationship value (plan.md §7): what we are owed after today's gifts.
	rel := s.relationship()
	for id, n := range o.give {
		rel += par.WRel * s.phi(id) * n
	}
	res.v[0] += rel
	res.rel = rel
	return res
}

// gModel is Ĝ_model split into food and mind parts (plan.md §7), plus a 0/1
// flag for predicted starvation before the meteor. It includes the value of
// stored food and the risk of an unrelieved blight (see changes.md).
func (s *State) gModel(S, capf, n, drem, food, body, regen, reliefP float64) (float64, float64, float64) {
	st, par := s.V.Settings, s.Par
	if drem <= 0 {
		return 0, 0, 0
	}
	need := float64(st.DailyFood)
	g := float64(st.DailyGrowthPercent) / 100
	y := g * S / ((1 + g) * math.Max(1, n))
	ecap := need + float64(par.ECapExtra)
	dsurv := math.Inf(1)
	if y < need {
		dsurv = (body + food) / (need - y)
	}
	h := math.Min(drem, dsurv)
	b := st.BlightChance * (1 - reliefP)
	if b > 0 {
		h = (1 - b) * (1 - math.Pow(1-b, h)) / b
	}
	foodPart := st.OvereatingReward * (math.Max(0, math.Min(y, ecap)-need)*h +
		math.Min(math.Max(0, food-float64(par.BFood)), float64(par.EMax)*drem))
	mindPart := st.ThinkingReward * regen * h
	// Survival factor: a reserve (body plus stored food) below a full body plus
	// the food buffer risks exclusion before the meteor (changes.md).
	full := st.BodyCapacity + float64(par.BFood)
	def := math.Max(0, full-body-food) / math.Max(1e-9, full)
	surv := math.Max(0, 1-par.BodyRisk*def*def)
	return foodPart * surv, mindPart * surv, b2f(dsurv < drem)
}

// baseQueue is the plot's last resolved order, restricted to current residents.
func (s *State) baseQueue() []int {
	pi := s.mp()
	if pi < 0 {
		return nil
	}
	res := s.V.Plots[pi].Residents
	var q []int
	for _, id := range s.V.Plots[pi].HarvestOrder {
		if slices.Contains(res, id) {
			q = append(q, id)
		}
	}
	for _, id := range res {
		if !slices.Contains(q, id) {
			q = append(q, id)
		}
	}
	return q
}

func moveTo(q []int, id, pos int) []int {
	out := make([]int, 0, len(q))
	for _, x := range q {
		if x != id {
			out = append(out, x)
		}
	}
	if !slices.Contains(q, id) {
		return out
	}
	pos = min(max(pos, 0), len(out))
	return slices.Insert(out, pos, id)
}
