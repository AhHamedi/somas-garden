package main

import (
	"math"
	"slices"
)

// Feature encoder (plan.md §4.1, §4.3, §4.5). Features are scaled by fixed
// constants here; standardisation happens at retrieval (see changes.md).

func f32(xs ...float64) []float32 {
	out := make([]float32, len(xs))
	for i, x := range xs {
		out[i] = float32(x)
	}
	return out
}

// mp is our plot index, or −1 before placement.
func (s *State) mp() int {
	if p := s.V.Self.Plot; p >= 0 && p < len(s.V.Plots) {
		return p
	}
	return -1
}

func (s *State) storageCap(id int) float64 {
	if s.role(s.mp(), "trade") == id {
		return float64(s.V.Settings.RepresentativeCapacity)
	}
	return float64(s.V.Settings.PersonalCapacity)
}

// stateVec builds s = s_g ⊕ s_l and the raw values V needs at a leaf.
func (s *State) stateVec() ([]float32, [auxN]float32, [4]float32) {
	v, st := s.V, s.V.Settings
	p := s.V.Plots[s.mp()]
	pr := s.plotRec(p.ID)
	others := s.others()
	n := float64(max(1, len(p.Residents)))
	days := float64(max(1, st.Days))
	capf := math.Max(1, float64(p.Capacity))
	mcap := math.Max(1, st.MindCapacity)
	pcap := math.Max(1, float64(st.PersonalCapacity))
	me := s.rec(s.Self)
	var x []float64
	add := func(xs ...float64) { x = append(x, xs...) }
	col := func(f func(r *AgentRec) float64, scale float64) []float64 {
		var vs []float64
		for _, id := range others {
			vs = append(vs, f(s.rec(id))/scale)
		}
		return stats7(vs)
	}
	drem := days - float64(v.Day)
	// s_g
	add(float64(v.Day)/days, drem/days)                                          // G2
	add(s.stockOf(p.ID) / capf)                                                         // G3
	add(capf / n / math.Max(1, float64(st.CapacityPerAgent)*1.2))               // G4
	add(n / 50)                                                                  // G5
	add(p.Regeneration / mcap)                                                   // G6
	add(b2f(p.CropEvent == ""), b2f(p.CropEvent == "blight"), b2f(p.CropEvent == "bumper"), float64(p.AidNeeded)/n) // G7
	grant := math.Max(1, float64(v.Self.VotingWeight))
	add(float64(v.Self.Food)/s.storageCap(s.Self), v.Self.Body/st.BodyCapacity, v.Self.Mind/mcap,
		float64(v.Self.VotingTokens)/grant, v.Self.Pledges["local"]/mcap) // G8
	add(col(func(r *AgentRec) float64 { return r.Food }, pcap)...)            // G9
	add(col(func(r *AgentRec) float64 { return r.Body }, st.BodyCapacity)...) // G10
	add(col(func(r *AgentRec) float64 { return r.Mind }, mcap)...)            // G11
	add(col(func(r *AgentRec) float64 { return r.PolM }, mcap)...)            // G12
	add(me.PolM / mcap)
	q, hasQ := p.Rules["quota"]
	add(b2f(hasQ && q.Mode == "limited"), q.Amount/pcap) // G13
	frac := st.RuleFraction
	if t, ok := p.Rules["threshold"]; ok {
		frac = t.Amount
	}
	ta := p.Rules["tokenAllocation"]
	add(b2f(p.Rules["harvestOrder"].Mode == "random"), frac,
		b2f(ta.Mode == "" || ta.Mode == "equal"), b2f(ta.Mode == "restraint" || ta.Mode == "productivity"),
		b2f(ta.Mode == "participation" || ta.Mode == "alignment"), ta.Amount/math.Max(1, float64(st.VotingTokens)), float64(ta.Limit)/12) // G14
	tr0, ju0 := s.role(p.ID, "trade"), s.role(p.ID, "justice")
	add(b2f(p.Government), b2f(tr0 >= 0), b2f(ju0 >= 0), b2f(tr0 == s.Self), b2f(ju0 == s.Self)) // G15
	add(pr.Breach, float64(len(v.SanctionCases))/n, b2f(v.Self.LastPlaceUntil >= v.AbsoluteDay)) // G16
	add(s.queuePos()) // G17
	gave, got := 0.0, 0.0
	for i := range s.C.Ag {
		gave += s.C.Ag[i].GTd
		got += s.C.Ag[i].RTd
	}
	add(pr.DDay/n/pcap, gave/pcap, got/pcap) // G18
	blighted, other, no := 0.0, 0.0, 0.0
	for _, q := range v.Plots {
		blighted += b2f(q.CropEvent == "blight")
		if q.ID != p.ID {
			other += s.stockOf(q.ID) / math.Max(1, float64(q.Capacity))
			no++
		}
	}
	add(blighted/float64(max(1, len(v.Plots))), other/math.Max(1, no)) // G19
	// s_l
	add(col(func(r *AgentRec) float64 { return r.ReqR }, 3)...) // L1
	add(s.C.P.Gluttony / 3)
	add(float64(v.AbsoluteDay-pr.TSince)/days*b2f(tr0 >= 0), float64(v.AbsoluteDay-pr.JSince)/days*b2f(ju0 >= 0)) // L2
	add(col(func(r *AgentRec) float64 { return r.Recv }, pcap)...) // L3
	add(pr.Inter / pcap)                                           // L4
	var cmp, agr, pos2, neg, phs, phn, tr float64
	for _, id := range others {
		cmp += s.compat(id)
		agr += s.agree(id)
		r := s.rec(id)
		pos2 += math.Max(0, r.Bal)
		neg += math.Max(0, -r.Bal)
		tr += r.FromU + r.ToUs
		if r.FromU > 0 {
			phs += s.phi(id)
			phn++
		}
	}
	no2 := math.Max(1, float64(len(others)))
	phiMean := s.Par.Phi0
	if phn > 0 {
		phiMean = phs / phn
	}
	add(cmp/no2, agr/no2)                                // L5
	add(pos2/no2/pcap, neg/no2/pcap, phiMean)            // L6
	add(tr / no2 / pcap)                                 // L7
	add(col(func(r *AgentRec) float64 { return r.Tok }, 1)...) // L8
	gm := 0.0
	for _, id := range others {
		gm += s.gMind(id)
	}
	add(gm/no2/3, me.Tok)
	vol := 0.0
	for _, id := range others {
		vol += math.Sqrt(s.rec(id).ReqV)
	}
	add(vol / no2 / pcap) // L9
	add(pr.Trend)          // L10
	add(pr.Mot, pr.Pass)   // L11
	add(s.meanCS())        // L12

	var aux [auxN]float32
	var fs, bs float64
	for _, id := range others {
		fs += s.rec(id).Food
		bs += s.rec(id).Body
	}
	aux[axS], aux[axCap], aux[axN], aux[axDrem] = float32(s.stockOf(p.ID)), float32(capf), float32(n), float32(drem)
	aux[axFood], aux[axBody], aux[axRegen] = float32(v.Self.Food), float32(v.Self.Body), float32(p.Regeneration)
	aux[axTrade] = float32(b2f(tr0 >= 0))
	aux[axAvgFood], aux[axAvgBody] = float32(fs/no2), float32(bs/no2)
	return f32(x...), aux, s.cum()
}

// cum is cumulative utility this month: self food, self mind, plot-average food, plot-average mind.
func (s *State) cum() [4]float32 {
	me := s.rec(s.Self)
	var f, m float64
	others := s.others()
	for _, id := range others {
		f += s.rec(id).TUf
		m += s.rec(id).TUm
	}
	k := math.Max(1, float64(len(others)))
	return [4]float32{float32(me.TUf), float32(me.TUm), float32(f / k), float32(m / k)}
}

// othersSummary is block 3 of §4.3 for one phase, filled at close.
func (s *State) othersSummary(ph int) []float32 {
	others := s.others()
	col := func(f func(r *AgentRec) float64, scale float64) []float64 {
		var vs []float64
		for _, id := range others {
			vs = append(vs, f(s.rec(id))/scale)
		}
		return stats7(vs)
	}
	pc := math.Max(1, float64(s.V.Settings.PersonalCapacity))
	switch ph {
	case 1:
		return f32(s.queuePos())
	case 2:
		return f32(append(col(func(r *AgentRec) float64 { return r.ReqD }, pc), col(func(r *AgentRec) float64 { return r.RcvD }, pc)...)...)
	case 3, 4:
		return s.motionBlock()
	case 5:
		got := 0.0
		for i := range s.C.Ag {
			got += s.C.Ag[i].RTd
		}
		return f32(append(col(func(r *AgentRec) float64 { return r.DonD }, pc), got/pc)...)
	case 6:
		mc := math.Max(1, s.V.Settings.MindCapacity)
		return f32(append(col(func(r *AgentRec) float64 { return r.EatD }, pc), col(func(r *AgentRec) float64 { return r.ThkD }, mc)...)...)
	}
	return nil
}

func motionType(in Proposal) int {
	switch in.Kind {
	case "found":
		return 0
	case "dissolve":
		return 1
	case "policy":
		switch in.Key {
		case "harvestOrder":
			return 2
		case "quota":
			return 3
		case "threshold":
			return 4
		}
		return 5
	case "repeal":
		return 6
	case "elect":
		if in.Key == "trade" {
			return 7
		}
		return 8
	}
	return 9
}

const motionFeats = 13

// motionBlock summarises today's ballots on our plot (plan.md §4.3 item 4).
func (s *State) motionBlock() []float32 {
	v := s.V
	out := make([]float64, 10*motionFeats)
	grant := math.Max(1, float64(v.Settings.VotingTokens))
	for _, p := range v.Proposals {
		if p.Plot != v.Self.Plot || p.Closes != v.AbsoluteDay {
			continue
		}
		b := out[motionType(p.Input)*motionFeats:]
		b[0]++
		b[1] += float64(len(p.Sponsors))
		b[2] += float64(p.Yes) / grant
		b[3] += float64(p.No) / grant
		for id, c := range p.Votes {
			b[4] += b2f(c == "yes")
			b[5] += b2f(c == "no")
			if id == s.Self {
				b[9] += b2f(c == "yes") - b2f(c == "no")
				b[10] += float64(p.TokenSpends[id]) / grant
			}
		}
		b[6] += b2f(p.Status == "passed")
		b[7] += s.ruleValue(p.Input)
		b[8] += b2f(slices.Contains(p.Sponsors, s.Self))
		b[11] += b2f(p.Input.Target == s.Self && (p.Input.Kind == "elect" || p.Input.Kind == "revoke"))
		if p.FoundingFunding != nil {
			b[12] += p.FoundingFunding.Pledged / math.Max(1, v.Settings.GovernmentCost)
		}
	}
	return f32(out...)
}

// queuePos is our place in the resolved harvest queue, 0 first and 1 last.
func (s *State) queuePos() float64 {
	if s.mp() < 0 {
		return 0.5
	}
	q := s.V.Plots[s.mp()].HarvestOrder
	if i := slices.Index(q, s.Self); i >= 0 && len(q) > 1 {
		return float64(i) / float64(len(q)-1)
	}
	return 0.5
}

func (s *State) ruleValue(in Proposal) float64 {
	switch in.Key {
	case "quota":
		return in.Rule.Amount / math.Max(1, float64(s.V.Settings.PersonalCapacity))
	case "threshold":
		return in.Rule.Amount
	case "tokenAllocation":
		return float64(in.Rule.Limit) / 12
	}
	return 0
}
