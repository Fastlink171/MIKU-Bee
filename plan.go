package main

// The planner. Every job it could do gets a score, the best one wins, and it
// can always say why.

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type Option struct {
	Kind  string // hunt, chore, farm
	Key   string
	Score float64
	Why   string
	Bugs  []string
}

type HuntMem struct {
	Tries  int       `json:"tries"`
	Found  int       `json:"found"`
	Deaths int       `json:"deaths"`
	Mins   float64   `json:"mins"` // usual length of a trip
	Next   time.Time `json:"next"` // don't come back before this
}

const (
	worthQuest = 60 // a bug or field your quest needs
	worthItem  = 32 // a bug that can drop something you want
	worthHunt  = 28 // a bug you told it to always hunt
	worthChore = 30 // free stuff that is ready
	worthFarm  = 10 // normal farming
)

// goals lists what your active quests still need.
func (c Config) goals() (out []struct {
	Goal
	Quest string
}) {
	for _, g := range givers {
		q := c.Quests[g]
		if !q.On {
			continue
		}
		for i, goal := range questBook[g][q.Name] {
			if i < len(q.Done) && q.Done[i] {
				continue
			}
			out = append(out, struct {
				Goal
				Quest string
			}{goal, q.Name})
		}
	}
	return
}

func (m *Memory) hunt(k string) *HuntMem {
	if m.Hunts == nil {
		m.Hunts = map[string]*HuntMem{}
	}
	if m.Hunts[k] == nil {
		m.Hunts[k] = &HuntMem{}
	}
	return m.Hunts[k]
}

func bugID(mobKey, field string) string { return mobKey + "@" + field }

func (c Config) respawn(d time.Duration) time.Duration {
	return time.Duration(float64(d)*(1-float64(c.FastSpawn)/100)) + 30*time.Second
}

// readyAt says when a bug should be back in a field.
func (m *Memory) readyAt(mobKey, field string) time.Time { return m.Killed[bugID(mobKey, field)] }

// value says what killing one bug is worth to you, and why.
func (c Config) value(b Mob) (float64, string) {
	v, why := 0.0, ""
	for _, g := range c.goals() {
		if g.kills(b.Key) {
			v, why = worthQuest, "your quest "+g.Quest+" needs it"
			break
		}
	}
	for _, d := range b.Drops {
		if c.Wanted[d] {
			if why == "" {
				why = "it can drop " + d
			}
			v += worthItem
			break
		}
	}
	if c.Hunt[b.Key] {
		if why == "" {
			why = "you ticked them"
		}
		v += worthHunt
	}
	return v, why
}

// plan scores everything that could be done right now, best first.
func (m *Memory) plan(c Config, now time.Time) []Option {
	var out []Option
	// Bugs. One trip clears a whole field, so bugs that share one are added up.
	places := map[string][]Mob{}
	var order []string
	for _, b := range mobs {
		for _, f := range b.Fields {
			if places[f] == nil {
				order = append(order, f)
			}
			places[f] = append(places[f], b)
		}
	}
	for _, f := range order {
		h := m.hunt(f)
		if h.Next.After(now) {
			continue
		}
		sum, danger := 0.0, 0.0
		var names, whys []string
		for _, b := range places[f] {
			v, why := c.value(b)
			if v == 0 || m.readyAt(b.Key, f).After(now) {
				continue
			}
			sum += v
			danger = math.Max(danger, b.Danger)
			names = append(names, b.Name)
			whys = append(whys, why)
		}
		if sum == 0 {
			continue
		}
		dying := float64(h.Deaths) / float64(h.Tries+2) // learned from what really happened
		mins := h.Mins
		if h.Found == 0 {
			mins = 2
		}
		risk := danger*(1+4*dying) + 45*dying
		score := sum - risk - 2.5*mins
		if score <= 0 {
			continue
		}
		out = append(out, Option{"hunt", f, score, strings.Join(names, " and ") + " should be back, and " + whys[0], names})
	}
	for _, ch := range choreList {
		if c.Chores[ch.Key] && now.Sub(m.Chores[ch.Key]) > ch.Every {
			out = append(out, Option{Kind: "chore", Key: ch.Key, Score: worthChore, Why: "It should be ready by now"})
		}
	}
	// Quest fields, taking turns so every goal moves forward.
	type spot struct {
		f, why string
		last   time.Time
	}
	var best *spot
	for _, g := range c.goals() {
		fs, ok := g.fields()
		if !ok || fs == nil {
			continue
		}
		pick := ""
		for _, f := range fs {
			if m.field(f).Cool.After(now) {
				continue
			}
			if pick == "" || (c.Fields[f] && !c.Fields[pick]) || (c.Fields[f] == c.Fields[pick] && m.field(f).Rate > m.field(pick).Rate) {
				pick = f
			}
		}
		if pick == "" {
			continue
		}
		s := spot{pick, "Your quest " + g.Quest + " needs pollen from here", m.Visited[pick]}
		if best == nil || s.last.Before(best.last) {
			best = &s
		}
	}
	if best != nil {
		out = append(out, Option{Kind: "farm", Key: best.f, Score: worthQuest / 2, Why: best.why})
	}
	if k, why := m.choose(c, now); k != "" {
		out = append(out, Option{Kind: "farm", Key: k, Score: worthFarm, Why: why})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// better looks for something worth dropping the current field for.
func (m *Memory) better(c Config, now time.Time, doing float64) *Option {
	for _, o := range m.plan(c, now) {
		if o.Kind != "farm" && o.Score >= doing+15 {
			return &o
		}
	}
	return nil
}

// hunted records how a bug trip went.
func (m *Memory) hunted(c Config, field string, found, died bool, mins float64, now time.Time) string {
	h := m.hunt(field)
	h.Tries++
	if died {
		h.Deaths++
		rest := time.Duration(min(5*h.Deaths, 60)) * time.Minute
		h.Next = now.Add(rest)
		return fmt.Sprintf("I died at %s, so I'll be pickier about it and wait %d minutes", fieldName(field), int(rest.Minutes()))
	}
	if found {
		h.Found++
		if h.Found == 1 {
			h.Mins = mins
		} else {
			h.Mins = h.Mins*.7 + mins*.3
		}
	}
	if m.Killed == nil {
		m.Killed = map[string]time.Time{}
	}
	for _, b := range mobs {
		for _, f := range b.Fields {
			if f != field || m.readyAt(b.Key, f).After(now) {
				continue
			}
			wait := c.respawn(b.Respawn)
			if !found { // not there yet: look again sooner
				wait = max(2*time.Minute, wait/3)
			}
			m.Killed[bugID(b.Key, f)] = now.Add(wait)
		}
	}
	if !found {
		return "No bugs at " + fieldName(field) + " yet, checking again later"
	}
	return ""
}
