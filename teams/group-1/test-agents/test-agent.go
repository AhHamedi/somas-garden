//go:build agent

package main

import (
	"encoding/json"
	"math"
	"strings"
)

// ─────────────────────────────────────────────────────────────────────────────
// SECTION A — identity. Strategy side does not need to change it.
//
// 1) 4-digit marker, 2 days of agreement
//    mintMarker: FNV-1a over the team part of the roster name -> 1000..9999.
//    stamp: eating writes it into the last four decimals of Think.
//    readMarker: anyone reads it back from the public think events.
//    allyDays = 2: an id must show our marker on two different days.
//
// 2) Where it lives: v.Memory, the only thing the monthly reset keeps.
//    {"m":2229,"n":3,"p":{"12":{"d":3,"t":true},"57":{"d":0,"t":false}}}
//    m = own marker, n = folded up to absoluteDay, p = one row per id,
//    d = days our marker was seen, t = d >= allyDays. Strangers get rows too.
//
// 3) How Decide uses it
//    eating: a.Think = stamp(v, mintMarker(v.Self.Name))
//    close:  j := loadJournal(v); observe(v, &j); a.Memory = marshal(j)
//    any:    ally(loadJournal(v), target)
//    observe is close-only: decisions are collected before any of them execute.
// ─────────────────────────────────────────────────────────────────────────────

const (
	markerBase = 1000 // keep 0..999 free: 0 means "no marker"
	allyDays   = 2    // days of agreement before an id counts as a teammate
)

// mintMarker derives the tribe marker from the roster name "<team> <nn>".
func mintMarker(name string) int {
	if i := strings.LastIndexByte(name, ' '); i > 0 {
		name = name[:i]
	}
	h := uint32(2166136261)
	for i := 0; i < len(name); i++ {
		h ^= uint32(name[i])
		h *= 16777619
	}
	return markerBase + int(h%9000)
}

// availableOf mirrors the engine spend cap; pledges are frozen mind, not ours.
func availableOf(v View) float64 {
	x := v.Self.Mind
	for _, p := range v.Self.Pledges {
		x -= p
	}
	if x < 0 {
		return 0
	}
	return x
}

// stamp writes the marker into the four lowest decimal places of Think.
func stamp(v View, marker int) float64 {
	base := math.Floor(availableOf(v)*100-1) / 100
	if base < 1 {
		return 0
	}
	return base + float64(marker)/1e6
}

// readMarker recovers the four-digit payload from a think amount.
func readMarker(amount float64) int {
	if !(amount > 0) || math.IsInf(amount, 0) {
		return 0
	}
	return int(int64(math.Round(amount*1e6)) % 10000)
}

// peer is one journal row; Days is primary and Team is derived from it.
type peer struct {
	Days uint8 `json:"d"`
	Team bool  `json:"t"`
}

// journal is the whole memory payload; monthly reset keeps Memory only.
type journal struct {
	Marker int          `json:"m"`
	Day    int          `json:"n"`
	Peers  map[int]peer `json:"p"`
}

// loadJournal rebuilds the table; the marker is recomputed, never trusted from disk.
func loadJournal(v View) journal {
	j := journal{
		Marker: mintMarker(v.Self.Name),
		Day:    v.AbsoluteDay - 1, Peers: map[int]peer{},
	}
	if len(v.Memory) == 0 {
		return j
	}
	var old journal
	if json.Unmarshal(v.Memory, &old) != nil {
		return j
	}
	if old.Peers != nil {
		j.Peers = old.Peers
	}
	if old.Day > j.Day {
		j.Day = old.Day
	}
	return j
}

// observe folds one day of the public ledger into the table. Call it in close only.
func observe(v View, j *journal) {
	for _, e := range v.Actions {
		if e.AbsoluteDay <= j.Day || e.Actor < 0 {
			continue
		}
		p := j.Peers[e.Actor]
		if e.Kind == "think" && readMarker(e.Amount) == j.Marker {
			if p.Days < 255 {
				p.Days++
			}
			p.Team = p.Days >= allyDays
		}
		j.Peers[e.Actor] = p
	}
	if v.AbsoluteDay > j.Day {
		j.Day = v.AbsoluteDay
	}
}

// ally is the only identity question the strategy layer needs.
func ally(j journal, id int) bool {
	p, ok := j.Peers[id]
	return ok && p.Team
}

// ─────────────────────────────────────────────────────────────────────────────
// SECTION B — strategy.
// ─────────────────────────────────────────────────────────────────────────────

// Decide is public/society-example.go plus two edits: eating stamps, close folds.
func Decide(v View) Action {
	a := Action{}
	switch v.Phase {
	case "placement":
		p := v.Self.ID % len(v.Plots)
		for i := range v.Plots {
			if len(v.Plots[i].Residents) < len(v.Plots[p].Residents) {
				p = i
			}
		}
		a.PlotChoice = &p
	case "harvest":
		a.Harvest = max(0, 2*v.Settings.DailyFood-v.Self.Food)
	case "eating":
		a.Eat = min(v.Self.Food, v.Settings.DailyFood)
		a.Think = stamp(v, mintMarker(v.Self.Name)) // MUST: stamp the marker
	case "close":
		j := loadJournal(v) // MUST: fold and persist the table
		observe(v, &j)
		limit := v.Settings.MemoryBytes
		if limit <= 0 {
			limit = 1 << 20
		}
		if b, err := json.Marshal(j); err == nil && len(b) <= limit {
			a.Memory = b
		}
	}
	return a
}
