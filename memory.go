package main

// What the bot remembers and how it decides.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

type Config struct {
	WalkSpeed    float64         `json:"walkSpeed"`
	HiveSlot     int             `json:"hiveSlot"`
	Cannon       bool            `json:"cannon"`
	Sprinkler    int             `json:"sprinkler"`
	Fields       map[string]bool `json:"fields"`
	Chores       map[string]bool `json:"chores"`
	Learn        bool            `json:"learn"`
	PauseOnTouch bool            `json:"pauseOnTouch"`
	AwayStart    bool            `json:"awayStart"`
	Rejoin       bool            `json:"rejoin"`
	IdleMins     int             `json:"idleMins"`
	FieldMins    int             `json:"fieldMins"`
	Server       string          `json:"server"`
	Picture      string          `json:"picture"`

	Hunt      map[string]bool  `json:"hunt"`
	Wanted    map[string]bool  `json:"wanted"`
	FastSpawn int              `json:"fastSpawn"` // Monster Respawn Time bonus, in %
	Quests    map[string]Quest `json:"quests"`
	Slots     [6]Slot          `json:"slots"` // hotbar 2 to 7
	Dash      bool             `json:"dash"`
	DashX     int              `json:"dashX"`
	DashY     int              `json:"dashY"`
	StartKey  Hotkey           `json:"startKey"`
	StopKey   Hotkey           `json:"stopKey"`
	DashSmall bool             `json:"dashSmall"`
	Planters  [3]Planter       `json:"planters"`
}

type Quest struct {
	On   bool   `json:"on"`
	Name string `json:"name"`
	Done []bool `json:"done"`
}

func defaultConfig() Config {
	return Config{WalkSpeed: 16, HiveSlot: 1, Sprinkler: 1, Fields: map[string]bool{"sunflower": true}, Chores: map[string]bool{},
		Learn: true, PauseOnTouch: true, Rejoin: true, IdleMins: 3, FieldMins: 10}
}

var sprinklers = []string{"None", "Basic", "Silver", "Golden", "Diamond", "Supreme"}

type FieldInfo struct{ Key, Name, Need string }

var fieldList = []FieldInfo{
	{"sunflower", "Sunflower", ""}, {"dandelion", "Dandelion", ""}, {"mushroom", "Mushroom", ""}, {"blueflower", "Blue Flower", ""}, {"clover", "Clover", ""},
	{"strawberry", "Strawberry", "5"}, {"spider", "Spider", "5"}, {"bamboo", "Bamboo", "5"},
	{"pineapple", "Pineapple", "10"}, {"stump", "Stump", "10"},
	{"cactus", "Cactus", "15"}, {"pumpkin", "Pumpkin", "15"}, {"pinetree", "Pine Tree", "15"}, {"rose", "Rose", "15"},
	{"mountaintop", "Mountain Top", "25"}, {"coconut", "Coconut", "35"}, {"pepper", "Pepper", "35"},
}

func fieldName(k string) string {
	for _, f := range fieldList {
		if f.Key == k {
			return f.Name
		}
	}
	return k
}

type Chore struct {
	Key, Name string
	Every     time.Duration
}

var choreList = []Chore{{"clock", "Wealth Clock", time.Hour}, {"treatdis", "Treat Dispenser", time.Hour}, {"blueberrydis", "Blueberry Dispenser", 4 * time.Hour},
	{"strawberrydis", "Strawberry Dispenser", 4 * time.Hour}, {"coconutdis", "Coconut Dispenser", 4 * time.Hour}, {"antpass", "Ant Pass", 2 * time.Hour},
	{"robopass", "Robo Pass", 22 * time.Hour}, {"honeystorm", "Honeystorm", 4 * time.Hour}}

type FieldMem struct {
	Trips  int       `json:"trips"`
	Fails  int       `json:"fails"`
	Streak int       `json:"failStreak"`
	Rate   float64   `json:"bagPerMin"` // % of a bag per minute, travel and converting included
	Walk   bool      `json:"useWalkingRoute"`
	Cool   time.Time `json:"restUntil"`
}
type Memory struct {
	Fields  map[string]*FieldMem `json:"fields"`
	Chores  map[string]time.Time `json:"chores"`
	Balloon time.Time            `json:"balloon"`
	Hunts   map[string]*HuntMem  `json:"hunts"`
	Killed  map[string]time.Time `json:"backAt"`  // bug@field: when it should be back
	Visited map[string]time.Time `json:"visited"` // last trip to a field
	Boss    map[string]time.Time `json:"boss"`
	Used    [6]time.Time         `json:"used"` // last press of hotbar 2 to 7
}

func newMemory() *Memory {
	return &Memory{Fields: map[string]*FieldMem{}, Chores: map[string]time.Time{}, Hunts: map[string]*HuntMem{}, Killed: map[string]time.Time{}, Visited: map[string]time.Time{}, Boss: map[string]time.Time{}}
}
func (m *Memory) field(k string) *FieldMem {
	if m.Fields[k] == nil {
		m.Fields[k] = &FieldMem{}
	}
	return m.Fields[k]
}

// choose picks the next field and says why.
func (m *Memory) choose(c Config, now time.Time) (string, string) {
	var on []string
	total := 0
	for _, f := range fieldList {
		if c.Fields[f.Key] {
			on = append(on, f.Key)
			total += m.field(f.Key).Trips
		}
	}
	if len(on) == 0 {
		return "", "No fields are ticked"
	}
	var ready []string
	soon := on[0]
	for _, k := range on {
		if m.field(k).Cool.Before(now) {
			ready = append(ready, k)
		}
		if m.field(k).Cool.Before(m.field(soon).Cool) {
			soon = k
		}
	}
	if len(ready) == 0 {
		return soon, "The last try missed, so I'm giving " + fieldName(soon) + " another go"
	}
	if len(ready) == 1 {
		return ready[0], fieldName(ready[0]) + " is the only field available right now"
	}
	if !c.Learn { // simple rotation: least used first
		best := ready[0]
		for _, k := range ready {
			if m.field(k).Trips < m.field(best).Trips {
				best = k
			}
		}
		return best, "Next in the rotation: " + fieldName(best)
	}
	mean, n := 0.0, 0
	for _, k := range ready {
		f := m.field(k)
		if f.Trips-f.Fails < 2 { // try everything properly before judging
			return k, fmt.Sprintf("I don't know %s well yet, so I'm testing it", fieldName(k))
		}
		mean += f.Rate
		n++
	}
	mean /= float64(n)
	best, bs, fast, fr := "", -1.0, "", -1.0
	for _, k := range ready {
		f := m.field(k)
		value := f.Rate * float64(f.Trips-f.Fails+1) / float64(f.Trips+1)
		score := value + 0.35*mean*math.Sqrt(math.Log(float64(total+1))/float64(f.Trips))
		if score > bs {
			best, bs = k, score
		}
		if value > fr {
			fast, fr = k, value
		}
	}
	if best == fast {
		return best, fmt.Sprintf("%s has been the best earner (%.1f%% of a bag per minute)", fieldName(best), m.field(best).Rate)
	}
	return best, fmt.Sprintf("Re-checking %s in case it now beats %s", fieldName(best), fieldName(fast))
}

func (m *Memory) worked(k string, gained, mins float64) {
	f := m.field(k)
	f.Trips++
	f.Streak = 0
	r := gained / math.Max(mins, 0.1)
	if f.Trips-f.Fails <= 1 {
		f.Rate = r
	} else {
		f.Rate = f.Rate*0.7 + r*0.3
	}
}

// failed records a bad trip and returns what it learned from it.
func (m *Memory) failed(k string, cannon, bothRoutes bool, now time.Time) string {
	f := m.field(k)
	f.Trips++
	f.Fails++
	f.Streak++
	f.Cool = now.Add(3 * time.Minute) // farm somewhere else before trying again
	if f.Streak%2 == 0 && cannon && bothRoutes {
		f.Walk = !f.Walk
		if f.Walk {
			return "The cannon route to " + fieldName(k) + " keeps missing, so I'll walk there instead"
		}
		return "Walking to " + fieldName(k) + " isn't working either, going back to the cannon"
	}
	if f.Streak >= 4 {
		rest := time.Duration(min(f.Streak*5, 60)) * time.Minute
		f.Cool = now.Add(rest)
		return fmt.Sprintf("Giving %s a %d minute rest after %d misses in a row", fieldName(k), int(rest.Minutes()), f.Streak)
	}
	return ""
}

func dataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	d := filepath.Join(base, "MIKU Bee")
	if _, err := os.Stat(d); err != nil { // bring settings over from when it was called HiveMind
		os.Rename(filepath.Join(base, "HiveMind"), d)
	}
	os.MkdirAll(filepath.Join(d, "problems"), 0o755)
	return d
}
func load(name string, v any) {
	if raw, err := os.ReadFile(filepath.Join(dataDir(), name)); err == nil {
		json.Unmarshal(raw, v)
	}
}
func save(name string, v any) {
	raw, _ := json.MarshalIndent(v, "", "  ")
	p := filepath.Join(dataDir(), name)
	if os.WriteFile(p+".tmp", raw, 0o644) == nil {
		os.Rename(p+".tmp", p)
	}
}

// route loads a route, preferring your own edited copy if you made one.
func route(name string) ([]step, error) {
	for _, dir := range []string{filepath.Join(dataDir(), "routes")} {
		if raw, err := os.ReadFile(filepath.Join(dir, name+".txt")); err == nil {
			return parseRoute(string(raw))
		}
	}
	raw, err := assets.ReadFile("assets/routes/" + name + ".txt")
	if err != nil {
		return nil, err
	}
	return parseRoute(string(raw))
}
