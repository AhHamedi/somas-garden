package main

import (
	"math"
	"sort"
)

// Decision layer (plan.md §3, §9, Phase 6).

// evalRes holds f for each resident; ids[0] is us.
type evalRes struct {
	ids        []int
	f          []float64 // blended
	fm         []float64 // rules model only
	w          float64
	gMod, gMem float64 // our predicted weighted return to the meteor
}

// eval blends the rules model with the memory lookahead:
// f = w_root·f_mem + (1 − w_root)·f_model.
func (s *State) eval(l *look, o simOpts, x, a []float32) evalRes {
	m := s.simulate(o)
	me := s.rec(s.Self)
	tuNow := s.gFood(s.Self)*me.TUf + s.gMind(s.Self)*me.TUm
	e := evalRes{ids: m.ids, f: append([]float64(nil), m.v...), fm: m.v, gMod: m.v[0] - m.rel - tuNow}
	e.gMem = e.gMod
	ph := phaseCode(s.V.Phase)
	wa := s.wAcc(ph)
	if l == nil || x == nil || (wa == 0 && !l.force) || len(s.bank()) == 0 {
		return e
	}
	g, support := l.fmem(ph, x, a)
	w := support * wa
	e.w = w
	e.gMem = s.gFood(s.Self)*g[0] + s.gMind(s.Self)*g[1]
	for i, id := range m.ids {
		r := s.rec(id)
		gf, gm := s.gFood(id), s.gMind(id)
		fm := gf*r.TUf + gm*r.TUm
		if i == 0 {
			fm += gf*g[0] + gm*g[1] + m.rel
		} else {
			fm += gf*g[2] + gm*g[3]
		}
		e.f[i] = w*fm + (1-w)*m.v[i]
	}
	return e
}

// cAgent is the irrationality function. For now: k·x for us, identity for others.
func (s *State) cAgent(id int, x float64) float64 {
	if id == s.Self {
		return s.C.P.K * x
	}
	return x
}

// decision is Eq. 1, normalised (plan.md §3.2).
func (s *State) decision(e evalRes) float64 {
	d := s.cAgent(e.ids[0], e.f[0])
	if n := len(e.ids) - 1; n > 0 {
		t := 0.0
		for i := 1; i < len(e.ids); i++ {
			t += s.cAgent(e.ids[i], e.f[i])
		}
		d += t / float64(n)
	}
	return d
}

// modelOnly is the same evaluation with memory switched off (instrumentation).
func modelOnly(e evalRes) evalRes {
	return evalRes{ids: e.ids, f: e.fm, fm: e.fm, gMod: e.gMod, gMem: e.gMod}
}

// note records one decision: its w_root and whether memory changed the choice.
func (s *State) note(w float64, changed bool) {
	ph := phaseCode(s.V.Phase)
	if ph < 0 {
		return
	}
	in := &s.C.Ins[ph]
	in[0]++
	in[1] += w
	in[2] += b2f(w > 0.05)
	in[3] += b2f(changed)
	mo := s.moRow()
	mo[0]++
	mo[1] += w
	mo[2] += b2f(changed)
}

// overrode reports whether memory's choice k is clearly worse under the rules
// model alone than the model's own best choice (ties don't count).
func overrode(k int, scoresM []float64) bool {
	best := scoresM[argmax(scoresM)]
	return scoresM[k] < best-1e-6*math.Max(1, math.Abs(best))
}

func argmax(xs []float64) int {
	k := 0
	for i, x := range xs {
		if x > xs[k] {
			k = i
		}
	}
	return k
}

// deltaC is c_B(f_B(with)) − c_B(f_B(without)) for each resident.
func (s *State) deltaC(with, without evalRes) []float64 {
	out := make([]float64, len(with.ids))
	for i, id := range with.ids {
		out[i] = s.cAgent(id, with.f[i]) - s.cAgent(id, without.f[i])
	}
	return out
}

// spread is ΔĈ_self + mean of the other ΔĈ after normalising by the largest |ΔC|.
func spread(dc []float64) float64 {
	mx := 1e-9
	for _, x := range dc {
		mx = math.Max(mx, math.Abs(x))
	}
	u := dc[0] / mx
	if len(dc) > 1 {
		t := 0.0
		for _, x := range dc[1:] {
			t += x / mx
		}
		u += t / float64(len(dc)-1)
	}
	return u
}

func (s *State) pick(scores []float64, tau float64) int {
	if len(scores) == 0 {
		return -1
	}
	best := scores[0]
	for _, x := range scores {
		best = math.Max(best, x)
	}
	tot := 0.0
	ws := make([]float64, len(scores))
	for i, x := range scores {
		ws[i] = math.Exp((x - best) / math.Max(1e-6, tau))
		tot += ws[i]
	}
	u := s.rnd() * tot
	for i, w := range ws {
		if u < w {
			return i
		}
		u -= w
	}
	return len(scores) - 1
}

func (s *State) noteW(w float64) {
	s.C.WSum += w
	s.C.WN++
}

// ---- D1: choose a plot (plan.md §9.1) ----

func (s *State) doPlacement() int {
	v, st, par := s.V, s.V.Settings, s.Par
	n := len(v.Plots)
	// Expected sustainable yield per head once everyone has chosen (changes.md):
	// population ≈ total capacity ÷ capacity per agent, the rest spread evenly.
	totCap, placed := 0.0, 0.0
	for _, p := range v.Plots {
		totCap += float64(p.Capacity)
		placed += float64(len(p.Residents))
	}
	pop := totCap / math.Max(1, float64(st.CapacityPerAgent))
	rest := math.Max(0, pop-placed-1) / float64(max(1, n))
	g := float64(st.DailyGrowthPercent) / 100
	need := math.Max(1, float64(st.DailyFood))
	scores := make([]float64, n)
	for i, p := range v.Plots {
		y := g * s.stockOf(i) / ((1 + g) * (float64(len(p.Residents)) + 1 + rest))
		food := 2 * clamp(y/need-1, -1, 0.5)
		sc := par.WSun*p.Regeneration/math.Max(1, st.MindCapacity) + par.WFood*food
		if k := float64(len(p.Residents)); k > 0 {
			var c, m, g float64
			for _, id := range p.Residents {
				c += s.cs(id)
				m += s.compat(id)
				g += s.gFood(id) / 3
			}
			sc += (par.WSoc*c + par.WSim*m - par.WGreed*g) / k
		}
		scores[i] = sc
	}
	return s.pick(scores, par.TauPlace)
}

// ---- D2: rank the harvest queue (plan.md §9.2) ----

func (s *State) actD2(i int) []float32 {
	return f32(s.cs(i), s.compat(i), s.gFood(i)/3, b2f(i == s.Self))
}

func (s *State) doRanking(l *look, x []float32) ([]int, int) {
	q := s.baseQueue()
	all := s.residents()
	// Only the KCand residents with the lowest cheap score (credit,
	// compatibility, greed) are candidates for last place (changes.md).
	proxy := func(i int) float64 {
		if i == s.Self {
			return math.Inf(1)
		}
		return s.cs(i) + s.compat(i) - s.gFood(i)/3
	}
	sort.SliceStable(all, func(a, b int) bool { return proxy(all[a]) > proxy(all[b]) })
	cut := max(0, len(all)-s.Par.KCand)
	head, res := all[:cut:cut], append([]int(nil), all[cut:]...)
	val, valM := map[int]float64{}, map[int]float64{}
	wsum := 0.0
	for _, i := range res {
		o := s.baseOpts()
		o.queue = moveTo(q, i, len(q))
		e := s.eval(l, o, x, s.actD2(i))
		val[i] = s.decision(e)
		valM[i] = s.decision(modelOnly(e))
		wsum += e.w
	}
	b, bm := res[0], res[0]
	for _, i := range res {
		if val[i] > val[b] {
			b = i
		}
		if valM[i] > valM[bm] {
			bm = i
		}
	}
	w := wsum / float64(len(res))
	s.noteW(w)
	s.note(w, valM[b] < valM[bm]-1e-6*math.Max(1, math.Abs(valM[bm])))
	sort.SliceStable(res, func(a, b int) bool {
		if val[res[a]] != val[res[b]] {
			return val[res[a]] < val[res[b]]
		}
		return res[a] < res[b]
	})
	res = append(head, res...)
	// Today's predictions for the empathy measure (plan.md §8.3).
	base := s.simulate(s.baseOpts())
	for i, id := range base.ids {
		r := s.rec(id)
		r.Pred, r.HasP = base.gain[i], true
	}
	return res, res[len(res)-1]
}

// ---- D3: request carrots (plan.md §9.3) ----

func (s *State) doHarvest(l *look, x []float32) (int, []float32) {
	v, par := s.V, s.Par
	T := s.target(s.mp())
	food := float64(v.Self.Food)
	free := math.Max(0, s.storageCap(s.Self)-food)
	need := float64(v.Settings.DailyFood)
	set := map[float64]bool{0: true, math.Min(free, math.Max(0, need+float64(par.BFood)-food)): true}
	for _, m := range par.HMult {
		set[math.Min(free, math.Round(m*T))] = true
	}
	var cands []float64
	for c := range set {
		cands = append(cands, c)
	}
	sort.Float64s(cands)
	heur := math.Min(free, math.Round(T))
	scores := make([]float64, len(cands))
	scoresM := make([]float64, len(cands))
	ws := make([]float64, len(cands))
	act := func(c float64) []float32 { return f32(c/12, c/math.Max(1, T)) }
	for i, c := range cands {
		o := s.baseOpts()
		o.myReq = c
		e := s.eval(l, o, x, act(c))
		scores[i] = s.decision(e) - par.BetaH*(1-e.w)*math.Abs(c-heur)/12
		scoresM[i] = s.decision(modelOnly(e)) - par.BetaH*math.Abs(c-heur)/12
		ws[i] = e.w
	}
	k := s.pick(scores, par.TauAct)
	s.noteW(ws[k])
	s.note(ws[k], overrode(argmax(scores), scoresM))
	return int(cands[k]), act(cands[k])
}

// ---- D4: pledge, fixed rule (plan.md §9.4) ----

func (s *State) doPledge() float64 {
	v, st := s.V, s.V.Settings
	pi := s.mp()
	if pi < 0 || v.Plots[pi].Government {
		return 0
	}
	yes := s.plotRec(pi).Yes
	if yes <= 0 {
		yes = float64(len(v.Plots[pi].Residents)) / 2
	}
	s.C.Me.Found = sigmoid(s.motionZ(Proposal{Kind: "found", Plot: pi}))
	if s.C.Me.Found < s.Par.GateTheta || yes >= st.GovernmentCost {
		return 0
	}
	avail := v.Self.Mind - st.VoteCost - st.ProposalCost
	return clamp((st.GovernmentCost-yes)/math.Max(1, yes), 0, math.Max(0, avail))
}

// ---- D7: vote (plan.md §9.6) ----

func (s *State) actVote(in Proposal, choice float64) []float32 {
	a := make([]float64, 20)
	a[2*motionType(in)] = choice
	a[2*motionType(in)+1] = math.Abs(choice)
	return f32(a...)
}

func (s *State) doVoting(l *look, x []float32) ([]VoteChoice, []float32) {
	v, st, par := s.V, s.V.Settings, s.Par
	type bal struct {
		id  string
		in  Proposal
		val float64
	}
	var bs []bal
	theta := s.C.P.Engagement * st.VoteCost
	for _, p := range v.Proposals {
		if p.Status != "open" || p.Plot != v.Self.Plot || p.Electorate[s.Self] == 0 || p.Votes[s.Self] != "" {
			continue
		}
		val, valM, w := s.motionValue(l, x, p.Input, s.actVote(p.Input, 1), s.actVote(p.Input, -1))
		s.note(w, (math.Abs(val) > theta) != (math.Abs(valM) > theta) || (val > 0) != (valM > 0))
		if math.Abs(val) > theta {
			bs = append(bs, bal{p.ID, p.Input, val})
		}
	}
	// Competing ballots on one subject tie if we back them all equally, and a
	// tie keeps the status quo. Back only the best Yes per subject (changes.md).
	best := map[string]int{}
	for i, b := range bs {
		k := subject(b.in)
		if j, ok := best[k]; b.val > 0 && (!ok || b.val > bs[j].val) {
			best[k] = i
		}
	}
	kept := bs[:0]
	for i, b := range bs {
		if b.val < 0 || best[subject(b.in)] == i {
			kept = append(kept, b)
		}
	}
	bs = kept
	sort.Slice(bs, func(i, j int) bool { return math.Abs(bs[i].val) > math.Abs(bs[j].val) })
	mind := v.Self.Mind - v.Self.Pledges["local"]
	tokens := v.Self.VotingTokens
	n := 0
	for n < len(bs) && n < tokens && mind+1e-9 >= st.VoteCost*float64(n+1) {
		n++
	}
	bs = bs[:n]
	if n == 0 {
		return nil, make([]float32, 20)
	}
	// Tokens in proportion to |Value_b|, largest remainder, at least one each.
	tot := 0.0
	for _, b := range bs {
		tot += math.Abs(b.val)
	}
	alloc := make([]int, n)
	rem := make([]float64, n)
	used := 0
	extra := tokens - n
	for i, b := range bs {
		x := float64(extra) * math.Abs(b.val) / tot
		alloc[i] = 1 + int(x)
		rem[i] = x - math.Floor(x)
		used += alloc[i]
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool { return rem[order[a]] > rem[order[b]] })
	for k := 0; used < tokens && k < n; k++ {
		alloc[order[k]]++
		used++
	}
	var out []VoteChoice
	act := make([]float64, 20)
	for i, b := range bs {
		c := "yes"
		sign := 1.0
		if b.val < 0 {
			c, sign = "no", -1
		}
		out = append(out, VoteChoice{Proposal: b.id, Choice: c, Tokens: alloc[i]})
		act[2*motionType(b.in)] += sign
		act[2*motionType(b.in)+1] += float64(alloc[i]) / math.Max(1, float64(tokens))
	}
	_ = par
	return out, f32(act...)
}

// subject groups ballots that conflict: the same office, or the same rule.
func subject(in Proposal) string {
	switch in.Kind {
	case "elect", "revoke":
		return "office:" + in.Key
	case "policy", "repeal":
		return "rule:" + in.Key
	}
	return in.Kind
}

// ---- D8, D13, D9, D10: transfers (plan.md §9.7, §9.11, §9.8, §9.10) ----

type transferOut struct {
	donate    int
	donations []Offer
	gift      *Offer
	orders    []Order
	act       []float32
}

func (s *State) doTransfers(l *look, x []float32) transferOut {
	v, st, par := s.V, s.V.Settings, s.Par
	pi := s.mp()
	need := float64(st.DailyFood)
	food := float64(v.Self.Food)
	F := math.Max(0, food-need-float64(par.BFood))
	act := make([]float64, 15)
	var out transferOut
	give := map[int]float64{}
	opts := func() simOpts {
		o := s.baseOpts()
		o.give = map[int]float64{}
		for k, n := range give {
			o.give[k] = n
		}
		return o
	}
	ev := func(o simOpts, a []float64) evalRes {
		e := s.eval(l, o, x, f32(a...))
		return e
	}
	// D8: donate to our Trade holder.
	if R := s.role(pi, "trade"); R >= 0 && R != s.Self && F >= 1 {
		e0 := ev(opts(), act)
		o := opts()
		o.give[R] += F
		a1 := append([]float64(nil), act...)
		a1[0], a1[1] = F/12, 1
		e1 := ev(o, a1)
		phi := clamp(par.EtaDon*math.Pow(s.cs(R), par.Rho)*spread(s.deltaC(e1, e0)), 0, 1)
		phiM := clamp(par.EtaDon*math.Pow(s.cs(R), par.Rho)*spread(s.deltaC(modelOnly(e1), modelOnly(e0))), 0, 1)
		s.note(e1.w, math.Floor(phi*F) != math.Floor(phiM*F))
		if d := math.Floor(phi * F); d >= 1 {
			out.donate = int(d)
			give[R] += d
			act[0], act[1] = d/12, d/F
			s.noteW(e1.w)
		}
	}
	// D13: donate directly to residents.
	F2 := F - float64(out.donate)
	others := s.others()
	// Only the KCand most deserving residents (credit × need) are evaluated (changes.md).
	needOf := func(j int) float64 { return s.cs(j) * (1 + math.Max(0, need-s.rec(j).Food)/need) }
	sort.SliceStable(others, func(a, b int) bool { return needOf(others[a]) > needOf(others[b]) })
	if len(others) > par.KCand {
		others = others[:par.KCand]
	}
	if F2 >= 1 && len(others) > 0 {
		e0 := ev(opts(), act)
		vals := make([]float64, len(others))
		for k, j := range others {
			o := opts()
			o.give[j] += F2
			a1 := append([]float64(nil), act...)
			a1[2], a1[3], a1[4], a1[5] = F2/12, 1, 1/float64(len(others)), s.cs(j)
			e1 := ev(o, a1)
			dc := s.deltaC(e1, e0)
			val := dc[0]
			if len(dc) > 1 {
				t := 0.0
				for _, d := range dc[1:] {
					t += d
				}
				val += t / float64(len(dc)-1)
			}
			vals[k] = val
		}
		mx := 1e-9
		for _, x := range vals {
			mx = math.Max(mx, math.Abs(x))
		}
		xs := make([]float64, len(others))
		sum := 0.0
		for k, j := range others {
			xs[k] = clamp(par.EtaPeer*math.Pow(s.cs(j), par.Rho)*vals[k]/mx, 0, 1)
			sum += xs[k]
		}
		total, csum, nrec := 0.0, 0.0, 0.0
		for k, j := range others {
			n := math.Floor(F2 * xs[k] / math.Max(1, sum))
			if n >= 1 {
				out.donations = append(out.donations, Offer{To: j, Amount: int(n)})
				give[j] += n
				total += n
				csum += s.cs(j)
				nrec++
			}
		}
		if nrec > 0 {
			act[2], act[3], act[4], act[5] = total/12, total/F2, nrec/float64(len(others)), csum/nrec
		}
	}
	// D9: Trade gift.
	if s.role(pi, "trade") == s.Self {
		FT := math.Max(0, food-need-float64(par.BFood))
		if FT >= 1 {
			out.gift = s.tradeGift(l, x, FT, ev, opts, act)
		}
	}
	// D10: sanctions.
	if s.role(pi, "justice") == s.Self {
		out.orders = s.sanctions(l, x, ev, opts, act)
	}
	out.act = f32(act...)
	return out
}

func (s *State) tradeGift(l *look, x []float32, FT float64, ev func(simOpts, []float64) evalRes, opts func() simOpts, act []float64) *Offer {
	v, st, par := s.V, s.V.Settings, s.Par
	e0 := ev(opts(), act)
	type cand struct {
		to    int
		val   float64
		cs    float64
		aid   int
		other bool
	}
	var cs []cand
	for _, j := range s.others() {
		o := opts()
		o.give[j] += FT
		a1 := append([]float64(nil), act...)
		a1[6], a1[8], a1[9] = FT/60, s.cs(j), s.rec(j).Food/12
		e1 := ev(o, a1)
		dc := s.deltaC(e1, e0)
		cs = append(cs, cand{to: j, val: dc[0] + meanTail(dc), cs: s.cs(j)})
	}
	for _, p := range v.Plots {
		t := s.role(p.ID, "trade")
		if p.ID == s.mp() || t < 0 {
			continue
		}
		o := opts()
		o.giveOut = FT
		a1 := append([]float64(nil), act...)
		a1[6], a1[7], a1[8] = FT/60, 1, s.cs(t)
		e1 := ev(o, a1)
		dc := s.deltaC(e1, e0)
		ext := 0.0
		if p.AidNeeded > 0 {
			pr := math.Min(1, FT/float64(p.AidNeeded))
			f, m, _ := s.gModel(s.stockOf(p.ID), float64(p.Capacity), float64(len(p.Residents)), float64(st.Days-v.Day), 0, st.BodyCapacity, p.Regeneration, 0)
			ext = pr * (f + m)
		}
		cs = append(cs, cand{to: t, val: dc[0] + meanTail(dc) + par.EtaExt*ext, cs: s.cs(t), aid: p.AidNeeded, other: true})
	}
	if len(cs) == 0 {
		return nil
	}
	mx := 1e-9
	for _, c := range cs {
		mx = math.Max(mx, math.Abs(c.val))
	}
	best, bs := -1, 0.0
	for k, c := range cs {
		if sc := par.EtaGift * math.Pow(c.cs, par.Rho) * c.val / mx; sc > bs {
			best, bs = k, sc
		}
	}
	if best < 0 {
		return nil
	}
	c := cs[best]
	amt := math.Floor(FT * clamp(bs, 0, 1))
	if c.other && c.aid > 0 {
		amt = math.Max(amt, math.Min(FT, float64(c.aid)))
	}
	if amt < 1 {
		return nil
	}
	act[6], act[7], act[8] = amt/60, b2f(c.other), c.cs
	return &Offer{To: c.to, Amount: int(amt)}
}

func meanTail(dc []float64) float64 {
	if len(dc) < 2 {
		return 0
	}
	t := 0.0
	for _, d := range dc[1:] {
		t += d
	}
	return t / float64(len(dc)-1)
}

func (s *State) sanctions(l *look, x []float32, ev func(simOpts, []float64) evalRes, opts func() simOpts, act []float64) []Order {
	v, st, par := s.V, s.V.Settings, s.Par
	mind := v.Self.Mind - v.Self.Pledges["local"]
	n := math.Max(1, float64(len(s.others())))
	var out []Order
	e0 := ev(opts(), act)
	for _, c := range v.SanctionCases {
		if mind < st.JusticeCost {
			break
		}
		ex := float64(c.Amount)
		best, bv := "", 0.0
		for _, opt := range []string{"warning", "fine", "lastPlace"} {
			harm, sev := 0.0, 0.25
			switch opt {
			case "fine":
				o := opts()
				o.fine = map[int]float64{c.Target: ex}
				e1 := ev(o, act)
				for i, id := range e1.ids {
					if id == c.Target {
						harm = s.cAgent(id, e1.f[i]) - s.cAgent(id, e0.f[i])
					}
				}
				sev = 1
			case "lastPlace":
				harm = -0.5 * s.gFood(c.Target) * s.rec(c.Target).Recv
				sev = 0.6
			}
			val := harm/n + par.EtaDet*sev*ex*(1-s.cs(c.Target)) - s.C.P.Engagement*st.JusticeCost
			if val > bv {
				best, bv = opt, val
			}
		}
		if best == "" {
			continue
		}
		o := Order{Kind: "sanction", Plot: s.mp(), Target: c.Target, Evidence: c.Evidence, Sanction: best}
		if best == "fine" {
			o.Amount = c.Amount
		}
		out = append(out, o)
		mind -= st.JusticeCost
		switch best {
		case "warning":
			act[10] = 1
		case "fine":
			act[11], act[14] = 1, 1
		case "lastPlace":
			act[12] = 1
		}
	}
	if len(out) == 0 && len(v.SanctionCases) > 0 {
		act[13] = 1
	}
	return out
}

// ---- D11 + D12: eat and think (plan.md §9.9) ----

func (s *State) doEating(l *look, x []float32) (int, float64, []float32) {
	v, st, par := s.V, s.V.Settings, s.Par
	food := float64(v.Self.Food)
	need := float64(st.DailyFood)
	avail := math.Max(0, v.Self.Mind-v.Self.Pledges["local"])
	regen := 0.0
	if pi := s.mp(); pi >= 0 {
		regen = v.Plots[pi].Regeneration
	}
	if v.Day >= st.Days {
		return int(food), avail, f32(food/12, 1, avail/12, 1)
	}
	tmin := math.Max(0, avail+regen-st.MindCapacity)
	ps := []float64{0, .25, .5, .75, 1}
	he, ht := s.heurEat(food), avail
	type cand struct{ eat, think, pe, pt float64 }
	var cs []cand
	for _, pe := range ps {
		eat := need + pe*math.Max(0, food-need)
		if food <= need {
			eat = food
		}
		for _, pt := range ps {
			cs = append(cs, cand{math.Floor(eat), tmin + pt*(avail-tmin), pe, pt})
		}
	}
	scores := make([]float64, len(cs))
	scoresM := make([]float64, len(cs))
	ws := make([]float64, len(cs))
	act := func(c cand) []float32 { return f32(c.eat/12, c.pe, c.think/12, c.pt) }
	for i, c := range cs {
		o := s.baseOpts()
		o.myEat, o.myThink = c.eat, c.think
		e := s.eval(l, o, x, act(c))
		d := (math.Abs(c.eat-he) + math.Abs(c.think-ht)) / 12
		scores[i] = s.decision(e) - par.BetaH*(1-e.w)*d
		scoresM[i] = s.decision(modelOnly(e)) - par.BetaH*d
		ws[i] = e.w
	}
	k := s.pick(scores, par.TauAct)
	s.noteW(ws[k])
	s.note(ws[k], overrode(argmax(scores), scoresM))
	return int(cs[k].eat), cs[k].think, act(cs[k])
}
