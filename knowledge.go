package main

// What the bot knows about the game. Respawn times and drops come from the
// Bee Swarm Simulator Wiki, quest lists from Natro Macro.

import (
	"encoding/json"
	"strings"
	"time"
)

type Mob struct {
	Key, Name string
	Fields    []string
	Respawn   time.Duration
	Danger    float64 // how rough the fight is, 0 to 10
	Drops     []string
}

var mobs = []Mob{
	{"ladybug", "Ladybugs", []string{"strawberry", "mushroom", "clover"}, 5 * time.Minute, 1, []string{"Strawberry", "Ticket", "Gumdrops", "Treat", "Royal Jelly", "Red Extract", "Magic Bean"}},
	{"rhino", "Rhino Beetles", []string{"blueflower", "clover", "bamboo", "pineapple"}, 5 * time.Minute, 1, []string{"Blueberry", "Gumdrops", "Treat", "Royal Jelly", "Ticket", "Blue Extract"}},
	{"mantis", "Mantis", []string{"pineapple", "pinetree"}, 20 * time.Minute, 4, []string{"Pineapple", "Blueberry", "Gumdrops", "Treat", "Royal Jelly", "Ticket", "Oil", "Blue Extract"}},
	{"scorpion", "Scorpions", []string{"rose"}, 20 * time.Minute, 5, []string{"Strawberry", "Pineapple", "Gumdrops", "Treat", "Royal Jelly", "Ticket", "Stinger", "Red Extract"}},
	{"spider", "Spider", []string{"spider"}, 30 * time.Minute, 4, []string{"Pineapple", "Ticket", "Gumdrops", "Treat", "Royal Jelly", "Glue", "Enzymes", "Magic Bean", "Stinger"}},
	{"werewolf", "Werewolf", []string{"pumpkin"}, time.Hour, 6, []string{"Sunflower Seed", "Ticket", "Treat", "Glue"}},
}

func mob(k string) *Mob {
	for i := range mobs {
		if mobs[i].Key == k {
			return &mobs[i]
		}
	}
	return nil
}

var wantable = []string{"Ticket", "Stinger", "Royal Jelly", "Magic Bean", "Gumdrops", "Glue", "Enzymes", "Oil", "Red Extract", "Blue Extract", "Strawberry", "Blueberry", "Pineapple", "Sunflower Seed"}

func nextMondo(now time.Time) time.Time { return now.Truncate(time.Hour).Add(time.Hour) }

var fieldColor = map[string][]string{
	"White": {"sunflower", "dandelion", "spider", "pineapple", "pumpkin", "coconut"},
	"Red":   {"mushroom", "strawberry", "rose", "pepper"},
	"Blue":  {"blueflower", "bamboo", "stump", "pinetree"},
}

// ---- quests ----

type Goal struct{ Do, What string } // {"Collect","Rose"}, {"Kill","Mantis"}

func (g *Goal) UnmarshalJSON(raw []byte) error {
	var p [2]string
	err := json.Unmarshal(raw, &p)
	g.Do, g.What = p[0], p[1]
	return err
}

var givers = []string{"Polar Bear", "Black Bear", "Bucko Bee", "Riley Bee"}
var questBook = map[string]map[string][]Goal{}

func init() {
	raw, _ := assets.ReadFile("assets/quests.json")
	if err := json.Unmarshal(raw, &questBook); err != nil {
		panic(err)
	}
}

var questMob = map[string]string{"Ladybugs": "ladybug", "RhinoBeetles": "rhino", "Mantis": "mantis", "Scorpions": "scorpion", "Spider": "spider", "Werewolf": "werewolf"}

func fieldKey(name string) string { return strings.ToLower(strings.ReplaceAll(name, " ", "")) }

// fields lists where a collecting goal can be done. nil means any field works.
func (g Goal) fields() ([]string, bool) {
	if g.Do != "Collect" {
		return nil, false
	}
	if g.What == "Any" {
		return nil, true
	}
	if c := fieldColor[g.What]; c != nil {
		return c, true
	}
	return []string{fieldKey(g.What)}, true
}

func (g Goal) kills(mobKey string) bool {
	return g.Do == "Kill" && (g.What == "All" || questMob[g.What] == mobKey)
}

func (g Goal) String() string {
	switch {
	case g.Do == "Kill" && g.What == "All":
		return "Kill any bugs"
	case g.Do == "Kill" && questMob[g.What] != "":
		return "Kill " + mob(questMob[g.What]).Name
	case g.Do == "Collect" && g.What == "Any":
		return "Collect any pollen"
	case g.Do == "Collect" && fieldColor[g.What] != nil:
		return "Collect " + strings.ToLower(g.What) + " pollen"
	case g.Do == "Collect":
		return "Collect in " + g.What
	case g.What == "Ant":
		return "Ant Challenge (do this one yourself)"
	case strings.HasSuffix(g.What, "Boost"):
		return "Use the " + strings.TrimSuffix(g.What, "Boost") + " field booster (do this one yourself)"
	}
	return g.Do + " " + g.What + " (do this one yourself)"
}

// Things you do yourself that are worth a countdown.
type Track struct {
	Key, Name string
	Every     time.Duration
}

var tracks = []Track{
	{"king", "King Beetle", 24 * time.Hour}, {"tunnel", "Tunnel Bear", 48 * time.Hour}, {"crab", "Coconut Crab", 36 * time.Hour},
	{"snail", "Stump Snail", 96 * time.Hour}, {"chick", "Commando", 30 * time.Minute}, {"mmbasic", "Basic Match", 2 * time.Hour},
	{"mmmega", "Mega Match", 4 * time.Hour}, {"mmextreme", "Extreme Match", 8 * time.Hour}, {"mmnight", "Night Match", 8 * time.Hour},
	{"glue", "Glue Dispenser", 22 * time.Hour}, {"sticker", "Sticker Printer", time.Hour}}

func track(k string) Track {
	for _, t := range tracks {
		if t.Key == k {
			return t
		}
	}
	return Track{}
}

// planterHours says how long a planter takes in a field.
var planterHours = map[string]map[string]float64{}
var planterNames = []string{"Paper", "Ticket", "Plastic", "Candy", "Red Clay", "Blue Clay", "Tacky", "Pesticide", "Heat Treated", "Hydroponic", "Petal", "Plenty"}

func init() {
	raw, _ := assets.ReadFile("assets/planters.json")
	if err := json.Unmarshal(raw, &planterHours); err != nil {
		panic(err)
	}
}

type Planter struct {
	Name  string    `json:"name"`
	Field string    `json:"field"`
	Ready time.Time `json:"ready"`
}

// ---- boosts ----

type BoostItem struct {
	Name string
	Mins int // how long it lasts
}

var boostItems = []BoostItem{{"Glue", 10}, {"Oil", 10}, {"Enzymes", 10}, {"Tropical Drink", 10}, {"Red Extract", 10}, {"Blue Extract", 10},
	{"Purple Potion", 15}, {"Super Smoothie", 20}, {"Marshmallow Bee", 30}, {"Glitter", 15}, {"Stinger", 1}, {"Gumdrops", 1}, {"Coconut", 1}, {"Jelly Beans", 1}, {"Micro-Converter", 5}}
var boostWhen = []string{"In a field", "Fighting", "Making honey", "Always"}

type Slot struct {
	On   bool   `json:"on"`
	Item string `json:"item"`
	When int    `json:"when"`
	Mins int    `json:"mins"`
}
