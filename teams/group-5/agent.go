//go:build agent

// somas:api=8
// Team FRED. Import this file as a Go team behaviour.
package main

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// These values are experimental choices in sections 4, 5 and 8 of the team plan.
const (
	storeTarget         = 3
	crowdingTie         = 0.1
	avoidTrust          = -0.5
	forgiveness         = 0.8
	alternateSunnyMeals = true

	selfTrust = 0.5 // Trust we give ourselves when ranking the harvest order.
	// Residents cannot tell who is on their team, so each one sponsors with a
	// probability that gives about clerksPerPlot FRED sponsors per plot. When
	// a ballot we back fails, the expected number of FRED voters on that plot
	// rises by 2 per step of escalation.
	clerksPerPlot = 1.0
	maxEscalation = 5
)

const (
	trustForPledge           = 0.05
	trustForRelief           = 0.30
	trustForSkippedRelief    = -0.20
	trustAfterDonationMisuse = -0.90
	trustForProperSanction   = 0.05
	trustForFiningEmptyStore = -0.20
	trustForMissedSanction   = -0.05
	trustForVoteAgreement    = 0.02
	trustForQuotaCompliance  = 0.02
	trustForQuotaBreach      = -0.20
	trustPerExtraCarrot      = -0.05
)

// Decide returns Team FRED's action for the current game phase.
func Decide(v View) Action {
	if v.Phase == "records" || v.Phase == "record_pages" {
		return Action{}
	}

	var m memory
	if len(v.Memory) > 0 {
		// A saved agent may have older memory. Keep the fields that decode.
		_ = json.Unmarshal(v.Memory, &m)
	}
	switch v.Phase {
	case "placement":
		if len(v.Plots) == 0 {
			return Action{}
		}
		plot := m.placement(v)
		return Action{PlotChoice: &plot}
	case "close":
		m.closeDay(v)
		return m.withMemory(Action{})
	case "month_end":
		for id := range m.Trust {
			m.Trust[id] *= forgiveness
		}
		m = memory{Trust: m.Trust}
		return m.withMemory(Action{})
	}

	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) {
		return Action{}
	}
	switch v.Phase {
	case "harvest_order":
		return Action{HarvestRanking: m.ranking(v)}
	case "harvest":
		amount := m.harvest(v)
		return m.withMemory(Action{Harvest: amount})
	case "pledges":
		if !v.Plots[v.Self.Plot].Government {
			return Action{Pledge: map[string]float64{"local": pledge(v)}}
		}
	case "proposals":
		return m.propose(v)
	case "voting":
		return Action{OrderedVotes: m.voting(v)}
	case "transfers":
		a := m.tradeTransfers(v)
		a.Orders = m.justiceOrders(v)
		return a
	case "eating":
		return Action{Eat: m.eat(v), Think: freeMind(v)}
	}
	return Action{}
}

type plotMemory struct {
	Private, Quota, Trade, Justice int
}

type tradeRecord struct {
	Pool                     int // Estimated donated carrots still held.
	AteDonations, SentRelief bool
}

type breach struct {
	Day, Plot, Target, Excess int
	Empty                     bool
}

type memory struct {
	Trust     map[int]float64     `json:"trust,omitempty"`
	Plots     []plotMemory        `json:"plots,omitempty"`
	Trade     map[int]tradeRecord `json:"trade,omitempty"`
	Sanctions map[int]int         `json:"sanctions,omitempty"`
	Breaches  map[int]breach      `json:"breaches,omitempty"`
	Body      map[int]float64     `json:"body,omitempty"`     // Only bodies below capacity.
	Escalate  map[int]int         `json:"escalate,omitempty"` // Plot → extra voters after failed ballots.
	Doomed    int                 `json:"doomed,omitempty"`   // Absolute day our field was judged collapsing.
}

// trust is the score used for ranking, placement, nominations and votes.
func (m *memory) trust(id int) float64 { return m.Trust[id] }

// duty draws whether we act on our plot today, with a probability that gives
// about target FRED residents acting per plot.
func duty(v View, target float64) bool {
	n := len(v.Plots[v.Self.Plot].Residents)
	population := 0
	for _, p := range v.Plots {
		population += len(p.Residents)
	}
	expected := float64(n*max(1, v.Settings.Copies)) / float64(max(1, population))
	return NewRandom(v.RandomSeed).Float64() < target/max(1, expected)
}

// clerk reports whether we sponsor and fully vote on today's motions.
func (m *memory) clerk(v View) bool { return duty(v, clerksPerPlot) }

// voter reports whether we join the vote on key ballots after failures.
func (m *memory) voter(v View) bool {
	e := m.Escalate[v.Self.Plot]
	return e > 0 && duty(v, clerksPerPlot+2*float64(e))
}

func (m *memory) withMemory(a Action) Action {
	data, err := json.Marshal(m)
	if err != nil {
		return Action{Error: "encode FRED memory: " + err.Error()}
	}
	a.Memory = data
	return a
}

func (m *memory) misusedTradeOffice(id int) bool {
	record := m.Trade[id]
	return record.AteDonations && !record.SentRelief
}

func (m *memory) moreTrusted(a, b int) bool {
	return b < 0 || m.trust(a) > m.trust(b) || (m.trust(a) == m.trust(b) && a < b)
}

func quota(rule Rule) int {
	if rule.Mode == "limited" {
		return int(rule.Amount)
	}
	return -1
}

func holder(roles map[string]int, role string) int {
	if id, ok := roles[role]; ok {
		return id
	}
	return -1
}

func freeMind(v View) float64 {
	mind := v.Self.Mind
	for _, pledged := range v.Self.Pledges {
		mind -= pledged
	}
	return max(0, mind)
}

func remaining(v View) int { return v.Settings.Days - v.Day }

func fieldStock(stock *int) int {
	if stock == nil {
		return 0
	}
	return *stock
}

func (m *memory) placement(v View) int {
	type option struct {
		id, avoided     int
		crowding, trust float64
	}
	options := make([]option, 0, len(v.Plots))
	fewest := math.MaxInt
	for _, p := range v.Plots {
		o := option{
			id:       p.ID,
			crowding: float64(len(p.Residents)*v.Settings.CapacityPerAgent) / float64(max(1, p.Capacity)),
		}
		for _, id := range p.Residents {
			o.trust += m.trust(id)
			if m.trust(id) <= avoidTrust {
				o.avoided++
			}
		}
		o.trust /= float64(max(1, len(p.Residents)))
		fewest = min(fewest, o.avoided)
		options = append(options, o)
	}
	least := math.Inf(1)
	for _, o := range options {
		if o.avoided == fewest {
			least = min(least, o.crowding)
		}
	}
	best, bestTrust := -1, math.Inf(-1)
	for _, o := range options {
		if o.avoided == fewest && o.crowding <= least+crowdingTie+1e-9 &&
			(o.trust > bestTrust || (o.trust == bestTrust && (best < 0 || o.id < best))) {
			best, bestTrust = o.id, o.trust
		}
	}
	return best
}

// Every actor receipt includes the resulting balance, including a zero balance.
func publicBalances(v View) map[int]int {
	balances := map[int]int{}
	for _, e := range v.Actions {
		if e.Actor >= 0 {
			balances[e.Actor] = e.Food
		}
	}
	return balances
}

func (m *memory) ranking(v View) []int {
	p := v.Plots[v.Self.Plot]
	if p.Rules["harvestOrder"].Mode == "random" {
		return nil
	}
	order := slices.Clone(p.Residents)
	food := publicBalances(v)
	food[v.Self.ID] = v.Self.Food
	trust := func(id int) float64 {
		if id == v.Self.ID {
			return selfTrust
		}
		return m.trust(id)
	}
	slices.SortFunc(order, func(a, b int) int {
		if byTrust := cmp.Compare(trust(b), trust(a)); byTrust != 0 {
			return byTrust
		}
		if byFood := cmp.Compare(food[a], food[b]); byFood != 0 {
			return byFood
		}
		return cmp.Compare(a, b)
	})
	return order
}

func earlyHarvest(v View, k, n int) int {
	if n*v.Settings.CapacityPerAgent <= k {
		return v.Settings.DailyFood + 1
	}
	return v.Settings.DailyFood
}

// For a pre-harvest stock S, next stock is (S - harvest) * (1 + growth).
func needPerResident(v View) float64 {
	food := float64(v.Settings.DailyFood)
	if food == 0 {
		return 0
	}
	if v.Settings.DailyGrowthPercent == 0 {
		return math.Inf(1)
	}
	return food * (1 + 100/float64(v.Settings.DailyGrowthPercent))
}

// Use post-harvest stock, before any relief. At default settings the three
// thresholds are 7, 8 and 9 carrots per resident.
func nextQuota(v View, capacity, residents, stock, activeQuota, privateQuota int) int {
	need := v.Settings.DailyFood
	growth := 1 + float64(v.Settings.DailyGrowthPercent)/100
	forecast := float64(min(capacity, stock+stock*v.Settings.DailyGrowthPercent/100))
	needLine := needPerResident(v)
	safeLine := needLine + float64(max(0, need-1))
	highLine := math.Ceil(float64(need+1) + safeLine/growth - 1e-9)
	if remaining(v) == 1 {
		if forecast >= float64((need+2)*residents) {
			return need + 2
		}
		if activeQuota >= 0 {
			return activeQuota
		}
		return privateQuota
	}
	if remaining(v) == 2 && forecast >= needLine*float64(residents) {
		return need + 2
	}
	if forecast < highLine*float64(residents) {
		return need
	}
	if activeQuota < 0 || forecast >= .95*float64(capacity) || activeQuota == need+1 {
		return need + 1
	}
	return need
}

func (m *memory) previousQuota(v View, plot int) int {
	if plot < len(m.Plots) {
		return m.Plots[plot].Private
	}
	return v.Settings.DailyFood
}

func (m *memory) harvest(v View) int {
	p := v.Plots[v.Self.Plot]
	need := v.Settings.DailyFood
	n := len(p.Residents)
	limit := quota(p.Rules["quota"])
	request := m.previousQuota(v, p.ID)
	if v.Day <= 2 {
		request = earlyHarvest(v, p.Capacity, n)
	}
	if doomedField(v) {
		// Restraint cannot save a field that others are stripping. Store
		// enough to live as long as possible instead (section 5.3 comment:
		// selfish before selfless).
		m.Doomed = v.AbsoluteDay
		room := v.Settings.PersonalCapacity
		if holder(p.Roles, "trade") == v.Self.ID {
			room = v.Settings.RepresentativeCapacity
		}
		want := need*(remaining(v)+1) + int(math.Ceil(v.Settings.BodyCapacity-v.Self.Body))
		return max(0, min(want-v.Self.Food, room-v.Self.Food, fieldStock(p.Stock)))
	}
	if float64(fieldStock(p.Stock)) < needPerResident(v)*float64(n) {
		meal := need
		if v.Self.Body < v.Settings.BodyCapacity {
			meal++
		}
		request = max(0, meal-v.Self.Food)
	}
	if limit >= 0 {
		// Only an immediate shortfall for the ordinary meal justifies a breach.
		request = min(request, limit)
		if limit < need {
			request = max(request, need-v.Self.Food)
		}
	}
	room := v.Settings.PersonalCapacity
	if holder(p.Roles, "trade") == v.Self.ID {
		room = v.Settings.RepresentativeCapacity
	}
	return max(0, min(request, room-v.Self.Food, fieldStock(p.Stock)))
}

// doomedField reports a field below the need line (7n) that is falling
// because residents over-harvest, rather than from a one-off blight. It also
// covers any field too small to feed everyone for two days.
func doomedField(v View) bool {
	p := v.Plots[v.Self.Plot]
	n := len(p.Residents)
	stock := float64(fieldStock(p.Stock))
	if n == 0 || v.Day <= 1 || stock >= needPerResident(v)*float64(n) {
		return false
	}
	if stock < float64(2*v.Settings.DailyFood*n) {
		return true
	}
	if p.CropEvent == "blight" {
		return false
	}
	excess := 0
	for _, e := range v.Actions {
		if e.Kind == "harvest" && e.Plot == p.ID && e.AbsoluteDay == v.AbsoluteDay-1 {
			excess += max(0, int(e.Amount)-v.Settings.DailyFood-1)
		}
	}
	return excess >= n
}

func pledge(v View) float64 {
	if remaining(v) < 2 {
		return 0
	}
	n := len(v.Plots[v.Self.Plot].Residents)
	share := math.Ceil(v.Settings.GovernmentCost / float64(max(1, n)))
	return max(0, min(v.Self.Mind-v.Settings.ProposalCost-v.Settings.VoteCost, max(2, share)))
}

func (m *memory) nominate(v View, role string) int {
	p := v.Plots[v.Self.Plot]
	current := holder(p.Roles, role)
	if current >= 0 {
		if role == "trade" && !m.misusedTradeOffice(current) {
			return -1
		}
		if role == "justice" && m.trust(current) >= 0 {
			return -1
		}
	}
	best, backup := -1, -1
	for _, id := range p.Residents {
		if id == v.Self.ID || id == current {
			continue
		}
		if (role == "justice" || current >= 0) && m.trust(id) < 0 {
			continue
		}
		if current >= 0 && m.trust(id) <= m.trust(current) {
			continue
		}
		if role == "justice" && id == holder(p.Roles, "trade") {
			backup = id
			continue
		}
		if m.moreTrusted(id, best) {
			best = id
		}
	}
	if best < 0 {
		return backup
	}
	return best
}

// Compare only the fields used by FRED. The engine removes Plot from the
// canonical input and puts it on the ballot itself.
func sameMotion(a, b Proposal) bool {
	return a.Kind == b.Kind && a.Key == b.Key && a.Target == b.Target &&
		a.Rule.Mode == b.Rule.Mode && a.Rule.Amount == b.Rule.Amount
}

// Only the clerk sponsors, so each motion costs FRED one mind. A motion
// another resident already scheduled for tomorrow is skipped in wantedProposals.
func (m *memory) sponsor(v View, in Proposal) bool { return m.clerk(v) }

// Evaluate the same post-harvest forecast when proposing and voting.
func (m *memory) localQuota(v View) int {
	p := v.Plots[v.Self.Plot]
	return nextQuota(v, p.Capacity, len(p.Residents), fieldStock(p.Stock),
		quota(p.Rules["quota"]), m.previousQuota(v, p.ID))
}

func (m *memory) wantedProposals(v View) []Proposal {
	days := remaining(v)
	if days <= 0 {
		return nil
	}
	p := v.Plots[v.Self.Plot]
	var wanted []Proposal
	add := func(in Proposal) {
		in.Plot = p.ID
		for _, pending := range v.Pending {
			if pending.Plot == p.ID && pending.At == v.AbsoluteDay+1 && sameMotion(in, pending.Input) {
				return
			}
		}
		wanted = append(wanted, in)
	}
	if !p.Government {
		if days >= 2 {
			add(Proposal{Kind: "found"})
		}
		return wanted
	}

	if id := m.nominate(v, "trade"); id >= 0 {
		add(Proposal{Kind: "elect", Key: "trade", Target: id})
	}
	q := m.localQuota(v)
	if q != quota(p.Rules["quota"]) && (days > 1 || q == v.Settings.DailyFood+2) {
		add(Proposal{Kind: "policy", Key: "quota", Rule: Rule{Mode: "limited", Amount: float64(q)}})
	}
	if days >= 2 {
		if id := m.nominate(v, "justice"); id >= 0 {
			add(Proposal{Kind: "elect", Key: "justice", Target: id})
		}
	}
	if p.Rules["harvestOrder"].Mode == "random" {
		add(Proposal{Kind: "policy", Key: "harvestOrder", Rule: Rule{Mode: "ranked"}})
	}
	// API 8 counts tokens on every ballot. Restore the default share of
	// tokens cast if the plot raised it, since a high threshold lets a few No
	// tokens block every quota change.
	if threshold, ok := p.Rules["threshold"]; ok && threshold.Amount != v.Settings.RuleFraction {
		add(Proposal{Kind: "policy", Key: "threshold", Rule: Rule{Mode: "tokens", Amount: v.Settings.RuleFraction}})
	}
	// Token allocation is left alone. Grants only matter on contested ballots,
	// and restoring equal grants against a sponsor who re-proposes each day
	// would cost two mind a day.
	return wanted
}

func (m *memory) propose(v View) Action {
	wanted := m.wantedProposals(v)
	var proposals []Proposal
	budget := freeMind(v)
	for i, in := range wanted {
		reserve := float64(min(i+1, v.Self.VotingTokens)) * v.Settings.VoteCost
		if budget+1e-7 < reserve+v.Settings.ProposalCost {
			break
		}
		if m.sponsor(v, in) {
			proposals = append(proposals, in)
			budget -= v.Settings.ProposalCost
		}
	}
	return m.withMemory(Action{Proposals: proposals})
}

func votePriority(in Proposal) int {
	switch in.Kind {
	case "found":
		return 0
	case "dissolve":
		return 1
	}
	switch in.Key {
	case "trade":
		return 2
	case "quota":
		return 3
	case "threshold", "tokenAllocation":
		return 4
	case "justice":
		return 5
	case "harvestOrder":
		return 6
	}
	return 7
}

func (m *memory) preferredCandidates(v View) map[string]int {
	p := v.Plots[v.Self.Plot]
	best := map[string]int{"trade": -1, "justice": -1}
	for _, b := range v.Proposals {
		in := b.Input
		if b.Status != "open" || b.Plot != p.ID || in.Kind != "elect" {
			continue
		}
		h := holder(p.Roles, in.Key)
		if h >= 0 && m.trust(in.Target) <= m.trust(h) {
			continue
		}
		if m.trust(in.Target) < 0 && (in.Key == "justice" || h >= 0) {
			continue
		}
		old := best[in.Key]
		if in.Target == v.Self.ID || (old != v.Self.ID && m.moreTrusted(in.Target, old)) {
			best[in.Key] = in.Target
		}
	}
	return best
}

func yesOrNo(yes bool) string {
	if yes {
		return "yes"
	}
	return "no"
}

// An empty choice abstains at no cost. Every Yes or No costs one mind, so
// FRED only opposes changes that hurt the plot.
func policyVote(v View, in Proposal, desiredQuota int, quotaBallot bool) string {
	rule := in.Rule
	switch in.Key {
	case "quota":
		if rule.Mode == "limited" && rule.Amount == float64(desiredQuota) {
			return "yes"
		}
		// A rival amount loses to our ballot on Yes tokens, so oppose it
		// only when there is no ballot for our amount.
		if rule.Mode == "unlimited" || !quotaBallot {
			return "no"
		}
	case "harvestOrder":
		return yesOrNo(rule.Mode == "ranked")
	case "threshold":
		return yesOrNo(rule.Amount <= v.Settings.RuleFraction)
	}
	// Token allocation: abstain (see wantedProposals).
	return ""
}

func (m *memory) ballotVote(v View, in Proposal, candidates map[string]int, desiredQuota int, quotaBallot bool) string {
	switch in.Kind {
	case "found":
		if remaining(v) >= 2 {
			return "yes"
		}
	case "dissolve":
		return "no"
	case "elect":
		if in.Target == candidates[in.Key] {
			return "yes"
		}
		if m.trust(in.Target) < 0 {
			return "no"
		}
	case "revoke":
		return yesOrNo(in.Key == "justice" && m.trust(in.Target) < 0)
	case "repeal":
		if in.Key == "quota" {
			return "no"
		}
	case "policy":
		return policyVote(v, in, desiredQuota, quotaBallot)
	}
	return ""
}

type rankedVote struct {
	vote     VoteChoice
	priority int
	contest  string // Conflict subject, for ballots that compete on Yes tokens.
}

// keyBallot is a ballot that helpers join after FRED ballots fail.
func keyBallot(in Proposal, choice string) bool {
	switch {
	case in.Kind == "found" || in.Kind == "dissolve":
		return true
	case in.Key == "trade":
		return true
	case in.Key == "quota":
		return choice == "yes"
	}
	return false
}

func (m *memory) voting(v View) []VoteChoice {
	if remaining(v) == 0 {
		return nil
	}
	clerk, helper := m.clerk(v), m.voter(v)
	if !clerk && !helper {
		return nil
	}
	candidates := m.preferredCandidates(v)
	desiredQuota := m.localQuota(v)
	quotaBallot := false
	open := map[string]int{}
	for _, b := range v.Proposals {
		if b.Status != "open" || b.Plot != v.Self.Plot {
			continue
		}
		in := b.Input
		if in.Kind == "policy" && in.Key == "quota" && in.Rule.Mode == "limited" && in.Rule.Amount == float64(desiredQuota) {
			quotaBallot = true
		}
		open[contest(in)]++
	}
	var choices []rankedVote
	for _, b := range v.Proposals {
		if b.Status != "open" || b.Plot != v.Self.Plot {
			continue
		}
		if b.Input.Key == "justice" && remaining(v) < 2 {
			continue
		}
		choice := m.ballotVote(v, b.Input, candidates, desiredQuota, quotaBallot)
		if choice == "" || (!clerk && !keyBallot(b.Input, choice)) {
			continue
		}
		c := rankedVote{vote: VoteChoice{Proposal: b.ID, Choice: choice, Tokens: 1}, priority: votePriority(b.Input)}
		if choice == "yes" && open[contest(b.Input)] > 1 {
			c.contest = contest(b.Input)
		}
		choices = append(choices, c)
	}
	sort.SliceStable(choices, func(i, j int) bool {
		a, b := choices[i], choices[j]
		if a.priority != b.priority {
			return a.priority < b.priority
		}
		return a.vote.Choice == "yes" && b.vote.Choice == "no"
	})
	return allocateVotes(v, choices)
}

func contest(in Proposal) string {
	switch in.Kind {
	case "elect", "revoke":
		return "role/" + in.Key
	case "policy", "repeal":
		return "rule/" + in.Key
	}
	return in.Kind
}

// Each accepted vote costs one mind whatever its tokens, so leftover tokens
// go first to a Yes facing a rival ballot on the same subject, else to the
// top-priority Yes.
func allocateVotes(v View, choices []rankedVote) []VoteChoice {
	tokens, mind := v.Self.VotingTokens, freeMind(v)
	var votes []VoteChoice
	extra, firstYes := -1, -1
	for _, c := range choices {
		if tokens < 1 || mind+1e-7 < v.Settings.VoteCost {
			break
		}
		if c.vote.Choice == "yes" {
			if firstYes < 0 {
				firstYes = len(votes)
			}
			if c.contest != "" && extra < 0 {
				extra = len(votes)
			}
		}
		votes = append(votes, c.vote)
		tokens--
		mind -= v.Settings.VoteCost
	}
	if extra < 0 {
		extra = firstYes
	}
	if extra < 0 && len(votes) > 0 {
		extra = 0
	}
	if extra >= 0 {
		votes[extra].Tokens += tokens
	}
	return votes
}

// The base meal is reserved before transfers. Any personal surplus that was
// not donated is available at eating. Trade can still send relief on day 30.
func baseMeal(v View, trade bool) int {
	need := v.Settings.DailyFood
	if v.Self.Body < v.Settings.BodyCapacity {
		return need + 1
	}
	if !alternateSunnyMeals || trade || remaining(v) <= 2 || need < 1 ||
		v.Self.Body <= 1 || v.Self.Food-(need-1) < need {
		return need
	}
	p := v.Plots[v.Self.Plot]
	if p.Weather != 0 {
		return need
	}
	stock := fieldStock(p.Stock)
	for _, e := range v.Actions {
		if e.AbsoluteDay != v.AbsoluteDay || e.Plot != p.ID {
			continue
		}
		switch e.Kind {
		case "harvest":
			stock += int(e.Amount)
		case "relief_planted":
			stock -= int(e.Amount)
		}
	}
	if stock*5 >= 4*p.Capacity {
		return need - 1
	}
	return need
}

func (m *memory) eat(v View) int {
	trade := holder(v.Plots[v.Self.Plot].Roles, "trade") == v.Self.ID
	food, need := v.Self.Food, v.Settings.DailyFood
	meal := baseMeal(v, trade)
	switch {
	case remaining(v) == 0:
		return food
	case m.Doomed == v.AbsoluteDay:
		// Ration the hoard: no meal trick and no surplus eating.
		meal = need
		if v.Self.Body < v.Settings.BodyCapacity {
			meal++
		}
		meal = max(meal, food-need*remaining(v))
	case !trade && remaining(v) <= 2:
		// Eat today's ordinary meal even if it uses tomorrow's reserve.
		meal = max(meal, food-need)
	case !trade && meal == need:
		meal = max(meal, food-storeTarget)
	}
	return min(food, meal)
}

func (m *memory) tradeTransfers(v View) Action {
	representative := holder(v.Plots[v.Self.Plot].Roles, "trade")
	if representative < 0 {
		return Action{}
	}
	holdsTrade := representative == v.Self.ID
	spare := v.Self.Food - baseMeal(v, holdsTrade) - storeTarget
	if spare <= 0 {
		return Action{}
	}
	if holdsTrade {
		return Action{Gift: m.tradeGift(v, spare)}
	}
	if v.Day < 3 || remaining(v) <= 2 || m.misusedTradeOffice(representative) || m.Doomed == v.AbsoluteDay {
		return Action{}
	}
	return Action{Donate: min(spare, donationRoom(v, representative))}
}

func donationRoom(v View, representative int) int {
	p := v.Plots[v.Self.Plot]
	balances := publicBalances(v)
	room := v.Settings.RepresentativeCapacity - balances[representative]
	// The engine accepts simultaneous donations in ID order. Reserve space
	// for the surplus earlier donors can send before us.
	minMeal := v.Settings.DailyFood
	if alternateSunnyMeals && p.Weather == 0 {
		minMeal = max(0, minMeal-1)
	}
	for _, id := range p.Residents {
		if id < v.Self.ID && id != representative {
			room -= max(0, balances[id]-storeTarget-minMeal)
		}
	}
	return max(0, room)
}

func (m *memory) tradeGift(v View, spare int) *Offer {
	var helpers, targets []int
	blight := false
	for _, other := range v.Plots {
		h := holder(other.Roles, "trade")
		if h >= 0 {
			helpers = append(helpers, other.ID)
		}
		if other.CropEvent == "blight" && other.AidNeeded > 0 {
			blight = true
			if h >= 0 {
				targets = append(targets, other.ID)
			}
		}
	}
	if blight {
		if len(targets) == 0 {
			return nil
		}
		slices.Sort(helpers)
		slices.Sort(targets)
		i := slices.Index(helpers, v.Self.Plot) % len(targets)
		if targets[i] == v.Self.Plot {
			i = (i + 1) % len(targets)
		}
		if targets[i] != v.Self.Plot {
			dest := v.Plots[targets[i]]
			return &Offer{To: holder(dest.Roles, "trade"), Amount: min(spare, dest.AidNeeded)}
		}
		return nil
	}
	return m.localGift(v, spare)
}

func (m *memory) localGift(v View, spare int) *Offer {
	if spare < 2 {
		return nil
	}
	balances := publicBalances(v)
	lastMeal := map[int]int{}
	for _, e := range v.Actions {
		if e.Kind == "eat" && e.AbsoluteDay == v.AbsoluteDay-1 {
			lastMeal[e.Actor] = int(e.Amount)
		}
	}
	best := -1
	for _, id := range v.Plots[v.Self.Plot].Residents {
		meal, known := lastMeal[id]
		if id != v.Self.ID && known && meal < v.Settings.DailyFood && balances[id] == 0 && m.moreTrusted(id, best) {
			best = id
		}
	}
	if best >= 0 {
		return &Offer{To: best, Amount: 2}
	}
	return nil
}

// Record the opening store with the receipt. A Justice elected later in the
// month can still distinguish a hungry resident from a repeat offender.
func (m *memory) observeBreaches(v View) {
	if m.Breaches == nil {
		m.Breaches = map[int]breach{}
	}
	empty := map[int]bool{}
	for _, e := range v.Actions {
		if e.AbsoluteDay != v.AbsoluteDay {
			continue
		}
		switch e.Kind {
		case "harvest":
			empty[e.Actor] = e.Food-int(e.Amount) == 0
		case "ration_breach":
			m.Breaches[e.ID] = breach{
				Day: e.Day, Plot: e.Plot, Target: e.Actor,
				Excess: int(e.Amount), Empty: empty[e.Actor],
			}
		}
	}
}

func sanctionFor(b breach, prior int) string {
	if b.Empty || prior == 0 {
		return "warning"
	}
	if prior == 1 {
		return "lastPlace"
	}
	return "fine"
}

func (m *memory) justiceOrders(v View) []Order {
	if remaining(v) == 0 || holder(v.Plots[v.Self.Plot].Roles, "justice") != v.Self.ID {
		return nil
	}
	m.observeBreaches(v)
	counts := map[int]int{}
	for id, count := range m.Sanctions {
		counts[id] = count
	}
	// Private counts were saved last night. Today's orders follow any
	// sanctions that took effect this morning.
	for _, e := range v.Actions {
		if e.AbsoluteDay == v.AbsoluteDay && e.Kind == "sanction_applied" {
			counts[e.Actor]++
		}
	}
	for _, p := range v.Pending {
		if p.Input.Kind == "sanction" {
			counts[p.Input.Target]++
		}
	}
	budget := freeMind(v)
	var orders []Order
	// The API returns open cases in increasing evidence ID.
	for _, c := range v.SanctionCases {
		if budget+1e-7 < v.Settings.JusticeCost {
			break
		}
		b, ok := m.Breaches[c.Evidence]
		if !ok || b.Day >= v.Settings.Days-2 {
			continue
		}
		kind := sanctionFor(b, counts[c.Target])
		order := Order{Kind: "sanction", Plot: v.Self.Plot, Target: c.Target, Evidence: c.Evidence, Sanction: kind}
		if kind == "fine" {
			order.Amount = c.Amount
		}
		orders = append(orders, order)
		counts[c.Target]++
		budget -= v.Settings.JusticeCost
	}
	return orders
}

// Offices and rules can disappear during transfers or eating. Start with
// yesterday's closing state and apply this morning's successful decisions.
func (m *memory) morningRules(v View) []plotMemory {
	today := slices.Clone(m.Plots)
	if len(today) != len(v.Plots) {
		today = make([]plotMemory, len(v.Plots))
		for i := range today {
			today[i] = plotMemory{Private: v.Settings.DailyFood, Quota: -1, Trade: -1, Justice: -1}
		}
	}
	for _, b := range v.Proposals {
		if b.Activate != v.AbsoluteDay || b.Status != "activated" {
			continue
		}
		p := &today[b.Plot]
		in := b.Input
		switch in.Kind {
		case "found", "dissolve":
			p.Quota, p.Trade, p.Justice = -1, -1, -1
		case "elect", "revoke":
			id := in.Target
			if in.Kind == "revoke" {
				id = -1
			}
			if in.Key == "trade" {
				p.Trade = id
			} else if in.Key == "justice" {
				p.Justice = id
			}
		case "policy", "repeal":
			if in.Key == "quota" {
				p.Quota = quota(in.Rule)
			}
		}
	}
	return today
}

// dailyEvidence holds public observations used to settle trust at close.
type dailyEvidence struct {
	trustChange      map[int]float64
	harvested        map[int]int
	breachedQuota    map[int]bool
	misusedDonations map[int]bool
	sentGift         map[int]bool
	blighted         map[int]bool
	foodBeforeGifts  map[int]int
	planted          []int
}

func (m *memory) closeDay(v View) {
	morning := m.morningRules(v)
	m.observeBreaches(v)
	if m.Trust == nil {
		m.Trust = map[int]float64{}
	}
	if m.Trade == nil {
		m.Trade = map[int]tradeRecord{}
	}
	if m.Sanctions == nil {
		m.Sanctions = map[int]int{}
	}
	if m.Body == nil {
		m.Body = map[int]float64{}
	}
	m.reviewOwnBallots(v)
	day := m.readDailyActions(v, morning)
	recordVoteAgreement(v, day.trustChange)
	m.reviewOpenBreaches(v, morning, day.trustChange)
	m.closePlots(v, morning, day)

	for id, change := range day.trustChange {
		m.Trust[id] = min(1, max(-1, m.Trust[id]+change))
	}
	for id := range day.misusedDonations {
		m.Trust[id] = min(trustAfterDonationMisuse, m.Trust[id])
	}
}

// backs reports whether we sponsored a ballot or would vote Yes on it.
func (m *memory) backs(v View, sponsors []int, in Proposal) bool {
	if slices.Contains(sponsors, v.Self.ID) {
		return true
	}
	return m.ballotVote(v, in, m.preferredCandidates(v), m.localQuota(v), true) == "yes"
}

// reviewOwnBallots raises the number of FRED voters on our plot after a
// FRED-sponsored ballot fails, and lowers it again after a clean day.
func (m *memory) reviewOwnBallots(v View) {
	plot := v.Self.Plot
	if plot < 0 || plot >= len(v.Plots) {
		return
	}
	if m.Escalate == nil {
		m.Escalate = map[int]int{}
	}
	ours, lost := 0, 0
	for _, b := range v.Proposals {
		if b.Plot != plot || b.Closes != v.AbsoluteDay {
			continue
		}
		if !m.backs(v, b.Sponsors, b.Input) {
			continue
		}
		ours++
		switch b.Status {
		case "failed", "tied", "superseded":
			// A founding ballot can also fail for lack of pledges.
			if b.No > 0 || b.Status != "failed" || b.Total == 0 {
				lost++
			}
		}
	}
	switch {
	case lost > 0:
		m.Escalate[plot] = min(maxEscalation, m.Escalate[plot]+1)
	case ours > 0 && m.Escalate[plot] > 0:
		m.Escalate[plot]--
	}
	if m.Escalate[plot] == 0 {
		delete(m.Escalate, plot)
	}
}

func (m *memory) readDailyActions(v View, morning []plotMemory) dailyEvidence {
	day := dailyEvidence{
		trustChange:      make(map[int]float64),
		harvested:        make(map[int]int),
		breachedQuota:    make(map[int]bool),
		misusedDonations: make(map[int]bool),
		sentGift:         make(map[int]bool),
		blighted:         make(map[int]bool),
		foodBeforeGifts:  make(map[int]int),
		planted:          make([]int, len(v.Plots)),
	}
	latestGiftFrom, latestGiftTo := -1, -1
	for _, e := range v.Actions {
		if e.AbsoluteDay == v.AbsoluteDay-1 && e.Actor >= 0 {
			day.foodBeforeGifts[e.Actor] = e.Food
		}
		if e.AbsoluteDay != v.AbsoluteDay || e.Plot < 0 || e.Plot >= len(morning) {
			continue
		}
		p := morning[e.Plot]
		id := e.Actor
		// Local donations arrive before gifts. Keep the Trade holder's last
		// balance even if it loses office later today.
		if e.Phase == "environment" || e.Phase == "harvest_order" || e.Phase == "harvest" ||
			e.Phase == "proposals" || e.Phase == "voting" || e.Kind == "donation" {
			if id >= 0 {
				day.foodBeforeGifts[id] = e.Food
			}
		}
		switch e.Kind {
		case "blight":
			day.blighted[e.Plot] = true
		case "harvest":
			day.harvested[id] = int(e.Amount)
		case "ration_breach":
			day.breachedQuota[id] = true
		case "pledge":
			if e.Amount > 0 {
				day.trustChange[id] += trustForPledge
			}
		case "donation":
			r := m.Trade[e.Target]
			r.Pool += int(e.Amount)
			m.Trade[e.Target] = r
		case "gift":
			day.sentGift[id] = true
			latestGiftFrom, latestGiftTo = id, e.Target
			r := m.Trade[id]
			r.Pool = max(0, r.Pool-int(e.Amount))
			m.Trade[id] = r
		case "received":
			if !day.sentGift[e.Target] {
				day.foodBeforeGifts[id] = e.Food
			}
		case "relief_planted", "relief_used":
			if e.Kind == "relief_planted" {
				day.planted[e.Plot] += int(e.Amount)
			}
			if latestGiftFrom >= 0 && latestGiftTo == id {
				r := m.Trade[latestGiftFrom]
				r.SentRelief = true
				m.Trade[latestGiftFrom] = r
				day.trustChange[latestGiftFrom] += trustForRelief
				latestGiftFrom = -1 // One gift can be both planted and used.
			}
		case "eat":
			if m.recordMeal(v, id, int(e.Amount), e.Food, p.Trade == id) {
				day.misusedDonations[id] = true
			}
		case "excluded":
			delete(m.Body, id)
			if r, ok := m.Trade[id]; ok {
				r.Pool = 0
				m.Trade[id] = r
			}
		case "sanction_applied":
			m.recordSanction(e.Message, id, p.Justice, day.trustChange)
		}
	}
	return day
}

// recordMeal updates the observed body and pool. It reports excess eating by
// a Trade holder who still held donated carrots.
func (m *memory) recordMeal(v View, id, meal, balance int, heldTrade bool) bool {
	body, ok := m.Body[id]
	if !ok {
		body = v.Settings.BodyCapacity
	}

	repair := int(math.Ceil(v.Settings.BodyCapacity - body))
	r := m.Trade[id]
	misused := heldTrade && remaining(v) > 2 && r.Pool > 0 && meal > v.Settings.DailyFood+repair
	if misused {
		r.AteDonations = true
	}
	if r.Pool > 0 {
		r.Pool = min(r.Pool, balance)
		m.Trade[id] = r
	}
	body = min(v.Settings.BodyCapacity, body+float64(meal-v.Settings.DailyFood))
	if body < v.Settings.BodyCapacity {
		m.Body[id] = body
	} else {
		delete(m.Body, id)
	}

	return misused
}

func (m *memory) recordSanction(message string, id, justice int, trustChange map[int]float64) {
	// The receipt names the offender as its actor. Its message contains the
	// sanction in word three and the evidence ID in word six.
	parts := strings.Fields(message)
	if len(parts) != 6 {
		return
	}
	evidence, err := strconv.Atoi(parts[5])
	b, known := m.Breaches[evidence]
	if err != nil || !known {
		return
	}
	if justice >= 0 {
		if parts[2] == sanctionFor(b, m.Sanctions[id]) {
			trustChange[justice] += trustForProperSanction
		}
		if parts[2] == "fine" && b.Empty {
			trustChange[justice] += trustForFiningEmptyStore
		}
	}
	m.Sanctions[id]++
	delete(m.Breaches, evidence)
}

func recordVoteAgreement(v View, trustChange map[int]float64) {
	for _, b := range v.Proposals {
		if b.Closes != v.AbsoluteDay {
			continue
		}
		mine := b.Votes[v.Self.ID]
		if mine != "yes" && mine != "no" {
			continue
		}
		for id, other := range b.Votes {
			if other == mine {
				trustChange[id] += trustForVoteAgreement
			} else if other == "yes" || other == "no" {
				trustChange[id] -= trustForVoteAgreement
			}
		}
	}
}

func (m *memory) reviewOpenBreaches(v View, morning []plotMemory, trustChange map[int]float64) {
	queued := map[int]bool{}
	for _, p := range v.Pending {
		if p.Input.Kind == "sanction" {
			queued[p.Input.Evidence] = true
		}
	}
	for evidence, b := range m.Breaches {
		p := v.Plots[b.Plot]
		if !p.Government || !slices.Contains(p.Residents, b.Target) {
			delete(m.Breaches, evidence)
			continue
		}
		if b.Day == v.Day-1 && b.Day < v.Settings.Days-2 && !queued[evidence] && morning[b.Plot].Justice >= 0 {
			trustChange[morning[b.Plot].Justice] += trustForMissedSanction
		}
	}
}

func (m *memory) closePlots(v View, morning []plotMemory, day dailyEvidence) {
	m.Plots = make([]plotMemory, len(v.Plots))
	for _, p := range v.Plots {
		n := len(p.HarvestOrder)
		old := morning[p.ID]
		standard := old.Quota
		if v.Day <= 2 {
			standard = earlyHarvest(v, p.Capacity, n)
		} else if standard < 0 {
			standard = old.Private
		}
		if remaining(v) > 2 {
			for _, id := range p.HarvestOrder {
				switch {
				case day.breachedQuota[id]:
					day.trustChange[id] += trustForQuotaBreach
				case day.harvested[id] <= standard:
					day.trustChange[id] += trustForQuotaCompliance
				case old.Quota < 0:
					day.trustChange[id] += trustPerExtraCarrot * float64(day.harvested[id]-standard)
				}
			}
		}
		if old.Trade >= 0 && !day.sentGift[old.Trade] && day.foodBeforeGifts[old.Trade] > storeTarget {
			for target := range day.blighted {
				if target != p.ID && morning[target].Trade >= 0 {
					day.trustChange[old.Trade] += trustForSkippedRelief
					break
				}
			}
		}
		// No harvest occurs after proposals. Subtract only actual planting to
		// recover R. A failed field has no residents left to harvest tomorrow.
		postHarvest := max(0, fieldStock(p.Stock)-day.planted[p.ID])
		q := nextQuota(v, p.Capacity, n, postHarvest, old.Quota, old.Private)
		m.Plots[p.ID] = plotMemory{
			Private: q,
			Quota:   quota(p.Rules["quota"]),
			Trade:   holder(p.Roles, "trade"),
			Justice: holder(p.Roles, "justice"),
		}
	}
}
