package main

import (
	"testing"
	"time"
)

func planCfg() Config {
	c := defaultConfig()
	c.clean()
	return c
}

func TestPlanPriorities(t *testing.T) {
	now := time.Now()
	c, m := planCfg(), newMemory()
	top := func() Option { return m.plan(c, now)[0] }
	if o := top(); o.Kind != "farm" || o.Key != "sunflower" {
		t.Fatal("plain farming first", o)
	}
	// a bug nobody asked for is ignored
	for _, o := range m.plan(c, now) {
		if o.Kind == "hunt" {
			t.Error("hunting for no reason", o)
		}
	}
	// a quest bug beats farming
	c.Quests["Polar Bear"] = Quest{On: true, Name: "Spider Pot-Pie"}
	if o := top(); o.Kind != "hunt" || o.Key != "spider" {
		t.Fatal("quest spider first", o)
	}
	// killed: back to the quest's field, not the usual one
	m.hunted(c, "spider", true, false, 1.5, now)
	if o := top(); o.Kind != "farm" || o.Key != "mushroom" {
		t.Fatal("quest field next", o)
	}
	// it respawns: worth leaving the field for
	if m.better(c, now.Add(29*time.Minute), 30) != nil {
		t.Error("too early")
	}
	if o := m.better(c, now.Add(31*time.Minute), 30); o == nil || o.Key != "spider" {
		t.Error("should go back for the spider", o)
	}
	// objective ticked off: leave it alone
	q := c.Quests["Polar Bear"]
	q.Done = []bool{false, true}
	c.Quests["Polar Bear"] = q
	if m.better(c, now.Add(31*time.Minute), 30) != nil {
		t.Error("kill goal is done")
	}
	// quest switched off: ignored completely
	c.Quests["Polar Bear"] = Quest{Name: "Spider Pot-Pie"}
	if o := m.plan(c, now.Add(time.Hour))[0]; o.Key != "sunflower" {
		t.Error("quest is off", o)
	}
}

func TestPlanItemsAndRisk(t *testing.T) {
	now := time.Now()
	c, m := planCfg(), newMemory()
	c.Wanted["Stinger"] = true
	got := map[string]bool{}
	for _, o := range m.plan(c, now) {
		if o.Kind == "hunt" {
			got[o.Key] = true
		}
	}
	if !got["rose"] || !got["spider"] || got["mushroom"] {
		t.Error("stingers come from scorpions and spiders only", got)
	}
	// dying there makes it not worth it any more
	for i := 0; i < 4; i++ {
		m.hunted(c, "rose", false, true, 1, now)
	}
	for _, o := range m.plan(c, now.Add(3*time.Hour)) {
		if o.Kind == "hunt" && o.Key == "rose" {
			t.Error("kept going back to die", o)
		}
	}
	// but a quest still outweighs a single death
	m2 := newMemory()
	c.Quests["Polar Bear"] = Quest{On: true, Name: "Scorpion Salad"}
	m2.hunted(c, "rose", true, false, 1, now.Add(-2*time.Hour))
	m2.hunted(c, "rose", false, true, 1, now.Add(-time.Hour))
	if o := m2.plan(c, now)[0]; o.Key != "rose" || o.Kind != "hunt" {
		t.Error("quest scorpions", o)
	}
}

func TestSharedFields(t *testing.T) {
	c, m := planCfg(), newMemory()
	c.Quests["Polar Bear"] = Quest{On: true, Name: "Beetle Brew"} // ladybugs and rhino beetles
	if o := m.plan(c, time.Now())[0]; o.Key != "clover" || len(o.Bugs) != 2 {
		t.Error("clover has both, so it should win", o)
	}
}

func TestKnowledge(t *testing.T) {
	n := 0
	for _, g := range givers {
		for name, goals := range questBook[g] {
			n++
			if len(goals) == 0 {
				t.Error("empty quest", name)
			}
			for _, x := range goals {
				if x.Do == "Kill" && x.What != "All" && mob(questMob[x.What]) == nil {
					t.Error(name, "unknown bug", x.What)
				}
				fs, _ := x.fields()
				for _, f := range fs {
					if _, err := route(f + ".walk"); err != nil {
						t.Error(name, "no route to", f)
					}
				}
			}
		}
	}
	for _, b := range mobs {
		for _, f := range b.Fields {
			if _, err := route(f + ".walk"); err != nil {
				t.Error(b.Name, f)
			}
		}
	}
	t.Log(n, "quests")
}

func TestHealthBars(t *testing.T) {
	m := blank(800, 400, 0x3f7a35)
	bar := func(x, y, w, h, green int) {
		for yy := y; yy < y+h; yy++ {
			for xx := x; xx < x+w; xx++ {
				if xx < x+green {
					m.set(xx, yy, 0x1f, 0xe7, 0x44)
				} else {
					m.set(xx, yy, 0x6b, 0x13, 0x1a)
				}
			}
		}
	}
	bar(100, 100, 138, 19, 138) // a planter label
	if b := m.hurtBars(); len(b) != 0 {
		t.Error("planter taken for a bug", b)
	}
	bar(400, 200, 90, 12, 60)
	bar(600, 200, 90, 12, 10)
	if b := m.hurtBars(); len(b) != 2 {
		t.Error("want 2 bugs", b)
	}
	for _, n := range []string{"field", "hive1", "hive2"} {
		cut := shotFile(t, n)
		if b := cut(0, 82, 1920, 920).hurtBars(); len(b) != 0 {
			t.Error(n, "no bugs here, saw", b)
		}
	}
}

// Every kind of request has to be able to win at least sometimes.
func TestNothingIsIgnored(t *testing.T) {
	for _, b := range mobs {
		c, m := planCfg(), newMemory()
		c.Hunt[b.Key] = true
		if o := m.plan(c, time.Now())[0]; o.Kind != "hunt" {
			t.Error("ticked but never hunted:", b.Name)
		}
		c = planCfg()
		c.Wanted[b.Drops[0]] = true
		if o := m.plan(c, time.Now())[0]; o.Kind != "hunt" {
			t.Error("wanted item but never hunted:", b.Name)
		}
		c.Quests["Riley Bee"] = Quest{On: true, Name: "Rampage"}
		if o := m.plan(c, time.Now())[0]; o.Kind != "hunt" {
			t.Error("any-bug quest ignored")
		}
	}
	c := planCfg()
	c.Chores["clock"] = true
	if o := newMemory().plan(c, time.Now())[0]; o.Kind != "chore" {
		t.Error("free stuff ignored")
	}
}

func TestHotkeys(t *testing.T) {
	for k, want := range map[Hotkey]string{{0x75, 0}: "F6", {'P', 2}: "Ctrl+P", {0x2D, 4}: "Shift+Insert", {0xC0, 3}: "Ctrl+Alt+`", {0x61, 0}: "Num 1"} {
		if k.String() != want {
			t.Error(k.String(), "want", want)
		}
		if bad := k.refuse(); bad != "" {
			t.Error(bad)
		}
	}
	for _, k := range []Hotkey{{'W', 0}, {'E', 4}, {'1', 0}, {0x20, 0}, {0xBC, 0}, {0x22, 0}, {0x0D, 0}, {0x1B, 0}} {
		if k.refuse() == "" {
			t.Error(k, "would clash with typing or the macro")
		}
	}
	var c Config
	c.clean()
	if c.StartKey.String() != "F6" || c.StopKey.String() != "F8" {
		t.Error("old settings should keep F6 and F8")
	}
}
