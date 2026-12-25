package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Bot struct {
	mu       sync.Mutex
	c        Config
	mem      *Memory
	stopping atomic.Bool
	running  atomic.Bool

	hwnd     uintptr
	off      int
	speed    Speed
	held     map[string]bool
	mouse    bool
	lastSent uint32
	lastSeen uint32
	touch    string // what you did, for the message
	curX     int
	curY     int
	curAt    time.Time
	curSet   bool
	humanN   int
	atHive   bool
	misses   int // resets that did not find the hive
	oops     int // surprises in a row
	sawGold  string
	quietTil time.Time // ignore the mouse until then
	oneJob   bool
	worth    float64 // how much the current field matters
	field    map[string]map[string]string

	// for the window
	Status, Why, Buffs    string
	Log                   []string
	Bag, SpeedNow         float64
	Trips, Bags, Problems int
	Kills                 int
	Tally                 Tally
	fresh                 bool // just started: try walking to the hive before resetting
	Started               time.Time
	dirty                 func()
	view_                 map[string]FieldMem // safe copy of memory for the window
	peek                  Peek
}

func newBot() *Bot {
	b := &Bot{c: defaultConfig(), mem: newMemory(), held: map[string]bool{}, dirty: func() {}, Status: "Ready", Bag: -1}
	load("settings.json", &b.c)
	load("memory.json", b.mem)
	for _, m := range []*map[string]time.Time{&b.mem.Killed, &b.mem.Visited, &b.mem.Boss, &b.mem.Chores} {
		if *m == nil {
			*m = map[string]time.Time{}
		}
	}
	b.c.clean()
	b.remember()
	raw, _ := assets.ReadFile("assets/fields.json")
	src := map[string]map[string]string{}
	json.Unmarshal(raw, &src)
	b.field = map[string]map[string]string{}
	for k, v := range src {
		b.field[strings.ToLower(strings.ReplaceAll(k, " ", ""))] = v
	}
	return b
}

func (c *Config) clean() {
	if c.WalkSpeed < 10 || c.WalkSpeed > 100 {
		c.WalkSpeed = 16
	}
	c.HiveSlot = min(max(c.HiveSlot, 1), 6)
	c.IdleMins = min(max(c.IdleMins, 1), 120)
	c.FieldMins = min(max(c.FieldMins, 1), 60)
	c.Sprinkler = min(max(c.Sprinkler, 0), len(sprinklers)-1)
	if c.Fields == nil {
		c.Fields = map[string]bool{}
	}
	for _, m := range []*map[string]bool{&c.Chores, &c.Hunt, &c.Wanted} {
		if *m == nil {
			*m = map[string]bool{}
		}
	}
	if c.Quests == nil {
		c.Quests = map[string]Quest{}
	}
	c.FastSpawn = min(max(c.FastSpawn, 0), 40)
	if c.StartKey.Key == 0 || c.StartKey.refuse() != "" {
		c.StartKey = Hotkey{Key: 0x75} // F6
	}
	if c.StopKey.Key == 0 || c.StopKey.refuse() != "" {
		c.StopKey = Hotkey{Key: 0x77} // F8
	}
	for i := range c.Slots {
		c.Slots[i].When = min(max(c.Slots[i].When, 0), len(boostWhen)-1)
		c.Slots[i].Mins = min(max(c.Slots[i].Mins, 1), 240)
	}
}

// Peek is what the windows may show of the bot's memory.
type Peek struct {
	Killed, Boss, Chores map[string]time.Time
	Used                 [6]time.Time
	Hunts                map[string]HuntMem
	Next                 []Option
	Quests               []questGoal
}

// boss sets when a boss is back. The bot may be running, so it is handed over
// through the same lock the plan uses.
func (b *Bot) boss(k string, at time.Time) {
	b.mu.Lock()
	m := maps.Clone(b.mem.Boss)
	if at.IsZero() {
		delete(m, k)
	} else {
		m[k] = at
	}
	b.mem.Boss = m
	b.peek.Boss = m
	b.mu.Unlock()
	if !b.running.Load() {
		b.remember()
	}
	b.dirty()
}

// remember saves what was learned and hands the window a copy.
func (b *Bot) remember() {
	v := map[string]FieldMem{}
	for k, f := range b.mem.Fields {
		v[k] = *f
	}
	p := Peek{Killed: maps.Clone(b.mem.Killed), Boss: maps.Clone(b.mem.Boss), Quests: b.cfg().goals(), Chores: maps.Clone(b.mem.Chores), Used: b.mem.Used, Hunts: map[string]HuntMem{}}
	for k, h := range b.mem.Hunts {
		p.Hunts[k] = *h
	}
	for i, o := range b.mem.plan(b.cfg(), time.Now()) {
		if i < 4 {
			p.Next = append(p.Next, o)
		}
	}
	b.mu.Lock()
	b.view_, b.peek = v, p
	b.mu.Unlock()
	save("memory.json", b.mem)
	b.dirty()
}

func (b *Bot) cfg() Config { b.mu.Lock(); defer b.mu.Unlock(); return b.c }
func (b *Bot) edit(f func(*Config)) {
	b.mu.Lock()
	// maps are replaced, not changed, so the bot can read its copy safely
	b.c.Fields, b.c.Chores = maps.Clone(b.c.Fields), maps.Clone(b.c.Chores)
	b.c.Hunt, b.c.Wanted, b.c.Quests = maps.Clone(b.c.Hunt), maps.Clone(b.c.Wanted), maps.Clone(b.c.Quests)
	f(&b.c)
	b.c.clean()
	c := b.c
	b.mu.Unlock()
	save("settings.json", c)
	if !b.running.Load() && b.view_ != nil {
		b.remember() // refresh "up next"
	}
	b.dirty()
}

func (b *Bot) say(status, why string) {
	b.mu.Lock()
	b.Status = status
	if why != "" {
		b.Why = why
	}
	line := time.Now().Format("15:04:05  ") + status
	if why != "" {
		line += ". " + why
	}
	b.Log = append(b.Log, line)
	if len(b.Log) > 200 {
		b.Log = b.Log[len(b.Log)-200:]
	}
	b.mu.Unlock()
	p := filepath.Join(dataDir(), "log.txt")
	if st, err := os.Stat(p); err == nil && st.Size() > 2<<20 {
		os.Rename(p, p+".old")
	}
	if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintln(f, time.Now().Format("2006-01-02 ")+line)
		f.Close()
	}
	b.dirty()
}
func (b *Bot) setBag(v float64) {
	b.mu.Lock()
	ch := math.Abs(b.Bag-v) >= 1
	if ch {
		b.Bag = v
	}
	b.mu.Unlock()
	if ch {
		b.dirty()
	}
}
func (b *Bot) setSpeed(v float64, why string) {
	b.mu.Lock()
	ch := math.Abs(b.SpeedNow-v) > 0.05
	b.SpeedNow, b.Buffs = v, why
	b.mu.Unlock()
	if ch {
		b.dirty()
	}
}

// ---- seeing ----

func (b *Bot) view(x, y, w, h int) *Img {
	wx, wy, ww, wh := clientRect(b.hwnd)
	if ww == 0 {
		b.lost("Roblox closed")
	}
	x, y = max(0, x), max(0, y)
	m, err := grab(wx+x, wy+y, min(w, ww-x), min(h, wh-y))
	if err != nil {
		return nil
	}
	return m
}
func (b *Bot) size() (int, int) { _, _, w, h := clientRect(b.hwnd); return w, h }

// prompt reads the "press E" area at the top of the screen.
func (b *Bot) prompt() *Img { w, _ := b.size(); return b.view(w/2-200, b.off, 400, 125) }

func (b *Bot) hivePrompt() bool {
	m := b.prompt()
	return m.has("makehoney", 2) || m.has("collectpollen", 2) || m.has("colhey", 5) || m.eButton() || m.blueBox()
}
func (b *Bot) bag() float64 {
	w, _ := b.size()
	m := b.view(w/2+62, b.off+6, 1, 1)
	if m == nil {
		return -1
	}
	v := bagPercent(m.at(0, 0))
	if v >= 0 {
		b.setBag(v)
	}
	return v
}
func (b *Bot) disconnected() bool {
	w, h := b.size()
	return b.view(w/2, h/2, 200, 80).has("disconnected", 2)
}
func (b *Bot) findHUD() bool {
	w, _ := b.size()
	m := b.view(w/2+20, 0, 90, 100)
	if m == nil {
		return false
	}
	o, ok := m.hudOffset()
	if ok {
		b.off = o
	}
	return ok
}

// ---- thinking ----

func (b *Bot) start() {
	if !b.running.CompareAndSwap(false, true) {
		return
	}
	b.stopping.Store(false)
	go b.live(nil)
}

// test runs one job (a setup check or a test trip) and stops.
func (b *Bot) test(job func()) {
	if !b.running.CompareAndSwap(false, true) {
		return
	}
	b.stopping.Store(false)
	go b.live(job)
}
func (b *Bot) stop() {
	if b.running.Load() {
		b.stopping.Store(true)
	}
}

func (b *Bot) live(job func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	call(winmm, "timeBeginPeriod", 1)
	call(kernel32, "SetThreadExecutionState", 0x80000003) // no sleeping while farming
	defer func() {
		b.releaseAll()
		dropShots()
		call(kernel32, "SetThreadExecutionState", 0x80000000)
		call(winmm, "timeEndPeriod", 1)
		b.remember()
		b.running.Store(false)
		b.dirty()
	}()
	b.mu.Lock()
	b.Started, b.Trips, b.Bags, b.Problems, b.Kills = time.Now(), 0, 0, 0, 0
	b.Tally = Tally{Quests: b.Tally.Quests, Harvests: b.Tally.Harvests, since: time.Now(), doing: inTravel}
	b.fresh = true
	b.mu.Unlock()
	b.atHive, b.misses, b.oops, b.humanN = false, 0, 0, 0
	b.lastSeen, b.lastSent, b.curSet = lastInputTick(), tick(), false
	b.oneJob, b.quietTil = job != nil, time.Now().Add(3*time.Second)
	for {
		done, again := b.safely(func() {
			if job != nil {
				job()
			} else {
				b.think()
				b.oops = 0
			}
		})
		if done || (job != nil && !again) {
			return
		}
	}
}

// safely runs one thought and deals with anything that interrupts it.
func (b *Bot) safely(f func()) (done, again bool) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		b.releaseAll()
		b.atHive = false
		switch s := r.(type) {
		case stopSig:
			b.say("Stopped", "")
			done = true
		case takeoverSig:
			if b.oneJob { // a test is over when you take the mouse, no waiting around
				b.say("Test stopped", "You used the mouse or keyboard. Hands off during a test, then try again")
				done = true
				return
			}
			b.phase(inOther)
			done = b.waitForYou()
			b.fresh = true // you may have left us anywhere
			again = true
		case lostSig:
			b.problem(s.why)
			b.oops++
			if strings.Contains(s.why, "disconnected") {
				b.mu.Lock()
				b.Tally.Drops++
				b.mu.Unlock()
			}
			done = b.nap(time.Duration(min(b.oops, 20)) * time.Second)
		default:
			os.WriteFile(filepath.Join(dataDir(), "crash.txt"), []byte(fmt.Sprint(r, "\n", string(debug.Stack()))), 0o644)
			b.problem(fmt.Sprintf("hit a bug (%v), details are in crash.txt", r))
			b.oops++
			done = b.nap(5*time.Second) || b.oops > 20
		}
	}()
	f()
	return
}

func (b *Bot) nap(d time.Duration) bool { // like sleep, but reports stop instead of unwinding
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		if b.stopping.Load() {
			b.say("Stopped", "")
			return true
		}
	}
	return false
}

// waitForYou lets go until you're done. If the game is still in front you most
// likely just bumped something, so it carries on quickly. If you switched to
// something else it stays away for the time set in Settings.
func (b *Bot) waitForYou() bool {
	c := b.cfg()
	const short = 6 * time.Second
	told, touch := "", b.touch // what set it off, not whatever came after
	b.humanN = 0
	for last := time.Now(); ; {
		if b.nap(40 * time.Millisecond) {
			return true
		}
		if b.humanTouched() {
			last = time.Now()
		}
		wait, how := time.Duration(c.IdleMins)*time.Minute, fmt.Sprintf("%d min", c.IdleMins)
		if foreground() == b.hwnd {
			wait, how = min(wait, short), "a few seconds"
		}
		if say := touch + ". I'll carry on after " + how + " without mouse or keyboard"; say != told && (told == "" || time.Since(last) > time.Second) {
			told = say
			b.say("Paused", say)
		}
		if time.Since(last) > wait {
			b.lastSeen, b.lastSent = lastInputTick(), tick()
			b.say("Back to work", "You've been away long enough")
			return false
		}
	}
}

func (b *Bot) problem(why string) {
	b.mu.Lock()
	b.Problems++
	n := b.Problems
	b.mu.Unlock()
	b.say("Something went wrong", strings.ToUpper(why[:1])+why[1:])
	if x, y, w, h := clientRect(b.hwnd); w > 0 {
		if m, err := grab(x, y, w, h); err == nil {
			m.savePNG(filepath.Join(dataDir(), "problems", fmt.Sprintf("problem-%02d.png", n%30)))
		}
	}
}

// ready makes sure the game is open, visible and connected.
func (b *Bot) ready() {
	b.hwnd = findRoblox()
	if b.hwnd == 0 || b.disconnected() {
		b.rejoin()
		return
	}
	b.focus()
	w, h := b.size()
	if w < 800 || h < 500 {
		b.lost("the Roblox window is too small to read (%dx%d), make it at least 800x600", w, h)
	}
	if m := b.view(0, 0, w, 200); m != nil && m.allBlack() {
		b.lost("I can't see the screen, it's all black. If you use a second desktop window, keep it open instead of minimized")
	}
	for i := 0; i < 20; i++ {
		if b.findHUD() {
			return
		}
		b.ms(100)
	}
	if b.oops >= 6 {
		b.oops = 0
		b.rejoin()
		return
	}
	b.lost("I can't find the honey and pollen bar at the top of the game")
}

// think is one decision: look at the situation, pick the best next job.
func (b *Bot) think() {
	c := b.cfg()
	b.speed = newSpeed(c.WalkSpeed)
	b.ready()
	if !b.atHive {
		b.goHome()
	}
	if b.bag() > 2 || time.Since(b.mem.Balloon) > 45*time.Minute {
		b.convert()
	}
	b.watch()
	jobs := b.mem.plan(c, time.Now())
	if len(jobs) == 0 {
		b.say("Nothing to do", "Tick a field, a bug or a quest")
		panic(stopSig{})
	}
	b.remember()
	switch o := jobs[0]; o.Kind {
	case "hunt":
		b.hunt(o)
	case "chore":
		for _, ch := range choreList {
			if ch.Key == o.Key {
				b.chore(ch, c)
			}
		}
	default:
		b.worth = o.Score
		b.farm(o.Key, o.Why, time.Duration(c.FieldMins)*time.Minute)
	}
}

func (b *Bot) routeFor(k string, f *FieldMem) (string, bool) {
	_, e1 := assets.ReadFile("assets/routes/" + k + ".cannon.txt")
	_, e2 := assets.ReadFile("assets/routes/" + k + ".walk.txt")
	both := e1 == nil && e2 == nil
	if e1 == nil && b.cfg().Cannon && !f.Walk {
		return k + ".cannon", both
	}
	return k + ".walk", both
}

func (b *Bot) travel(k string, f *FieldMem) bool {
	name, both := b.routeFor(k, f)
	r, err := route(name)
	if err != nil {
		b.lost("the route file %s has a mistake (%v)", name, err)
	}
	b.atHive = false
	b.run(r)
	return both
}

// farm is a full trip. It only counts as a success if the bag really fills.
func (b *Bot) farm(k, why string, limit time.Duration) (ok bool) {
	f := b.mem.field(k)
	b.say("Going to "+fieldName(k), why)
	t0 := time.Now()
	before := math.Max(0, b.bag())
	_, both := b.routeFor(k, f)
	miss := func(reason string) {
		b.problem(reason)
		if l := b.mem.failed(k, b.cfg().Cannon, both, time.Now()); l != "" {
			b.say("Learned something", l)
		}
		b.remember()
	}
	defer func() { // getting lost on the way counts against the route
		if r := recover(); r != nil {
			if s, is := r.(lostSig); is && b.disconnectedSafe() {
				_ = s
			} else if is {
				miss(s.why)
				b.atHive = false
				b.releaseAll()
				return
			}
			panic(r)
		}
	}()
	b.travel(k, f)
	b.say("Setting up in "+fieldName(k), "")
	b.placeSprinklers(k)
	got, full := b.gather(k, before, limit)
	b.releaseAll()
	if got < 1.5 {
		miss(fmt.Sprintf("the bag didn't fill at %s, so I probably missed the field", fieldName(k)))
		return false
	}
	b.mem.worked(k, got, time.Since(t0).Minutes())
	b.mem.Visited[k] = time.Now()
	b.mu.Lock()
	b.Trips++
	if full {
		b.Bags++
	}
	b.mu.Unlock()
	b.remember()
	return true
}
func (b *Bot) disconnectedSafe() (d bool) {
	defer func() {
		if recover() != nil {
			d = true
		}
	}()
	return b.hwnd == 0 || findRoblox() == 0 || b.disconnected()
}

const stallTime = 90 * time.Second

func (b *Bot) gather(k string, before float64, limit time.Duration) (gained float64, full bool) {
	d := b.field[k]
	loc := strings.ToLower(d["sprinkler"])
	// "toward" the middle of the field from where the sprinkler sits
	tx, ax, ty, ay := "a", "d", "w", "s"
	if strings.Contains(loc, "left") {
		tx, ax = "d", "a"
	}
	if strings.Contains(loc, "upper") {
		ty, ay = "s", "w"
	}
	b.say("Farming "+fieldName(k), "")
	b.phase(inField)
	defer b.phase(inTravel)
	start, mark, markAt := time.Now(), before, time.Now()
	high, fullFor, seenAt := before, 0, time.Now()
	words, wordsAt, ticks := b.text(), time.Now(), 0
	look := func() bool { // true = time to go
		if b.disconnected() {
			b.lost("got disconnected")
		}
		v := b.bag()
		if v < 0 {
			if time.Since(seenAt) > 15*time.Second {
				b.lost("the bag bar disappeared")
			}
			return false
		}
		seenAt = time.Now()
		b.boosts(0)
		b.watch()
		high = math.Max(high, v)
		if v > mark+1.5 || v < mark-5 {
			mark, markAt = v, time.Now()
		}
		if v >= 95 {
			fullFor++
		} else {
			fullFor = 0
		}
		if fullFor >= 2 {
			full = true
			b.say("Bag is full", "")
			return true
		}
		if now := b.text(); now == "" {
			wordsAt = time.Now() // can't read it, the fill level decides then
		} else if now != words {
			words, wordsAt, markAt = now, time.Now(), time.Now()
			if ticks++; ticks == 4 { // it's counting, so this really is a field
				high = math.Max(high, before+1.5)
			}
		} else if time.Since(wordsAt) > 14*time.Second {
			if high-before >= 1.5 {
				b.say("Leaving "+fieldName(k), "The pollen count stopped moving, so I've drifted off the field")
			} else {
				high = before // nothing at all, so this isn't a field
			}
			return true
		}
		if time.Since(markAt) > stallTime {
			if high-before >= 1.5 {
				b.say("Leaving "+fieldName(k), "The bag stopped filling, so I've probably drifted off the field")
			}
			return true
		}
		if !b.oneJob && time.Since(start) > time.Minute {
			if o := b.mem.better(b.cfg(), time.Now(), b.worth); o != nil {
				b.say("Leaving "+fieldName(k), "Something better came up. "+o.Why)
				return true
			}
		}
		if time.Since(start) > limit {
			b.say("Leaving "+fieldName(k), "Time's up here")
			return true
		}
		return false
	}
	b.tool(true)
	for {
		if d["pattern"] == "Stationary" {
			b.ms(1000)
			if look() {
				break
			}
			continue
		}
		// snake out from the sprinkler and back again
		reps := min(max(atoi(d["width"]), 1), 4)
		size := map[string]float64{"XS": .25, "S": .5, "L": 1.5, "XL": 2}[d["size"]]
		if size == 0 {
			size = 1
		}
		leave := false
		for half := 0; half < 2 && !leave; half++ {
			side := ty
			if half == 1 {
				side = ay
			}
			for i := 0; i < reps && !leave; i++ {
				b.walk(11*size, tx)
				b.walk(1, side)
				b.walk(11*size, ax)
				b.walk(1, side)
				leave = look()
			}
		}
		if leave {
			break
		}
		if b.cfg().Sprinkler == 5 {
			b.recenter()
		}
	}
	b.tool(false)
	return high - before, full
}
func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// recenter walks back to a Supreme Saturator if it can see one.
func (b *Bot) recenter() {
	w, h := b.size()
	locate := func() (int, int, bool) {
		m := b.view(0, b.off+75, w, h)
		if m == nil {
			return 0, 0, false
		}
		cx, cy := w/2, h/2-b.off-75
		x, y, ok := m.nearest("saturator", cx, cy, 50)
		if !ok {
			x, y, ok = m.nearest("saturatorws", cx, cy, 50)
		}
		return x, y + b.off + 75, ok
	}
	for i := 0; i < 25; i++ {
		x, y, ok := locate()
		if !ok {
			return
		}
		dir := ""
		if x < w*47/100 {
			dir = "a"
		} else if x > w*53/100 {
			dir = "d"
		} else if y < h*47/100 {
			dir = "w"
		} else if y > h*53/100 {
			dir = "s"
		}
		if dir == "" {
			return
		}
		b.walk(0.8, dir)
	}
}

func (b *Bot) placeSprinklers(k string) {
	kind := b.cfg().Sprinkler
	if kind == 0 {
		return
	}
	d := b.field[k]
	dims := map[string][2]float64{"sunflower": {1250, 2000}, "dandelion": {2500, 1000}, "mushroom": {1250, 1750}, "blueflower": {2750, 750},
		"clover": {2000, 1500}, "spider": {2000, 2000}, "strawberry": {1500, 2000}, "bamboo": {3000, 1250}, "pineapple": {1750, 3000},
		"stump": {1500, 1500}, "cactus": {1500, 2500}, "pumpkin": {1500, 2500}, "pinetree": {2500, 1750}, "rose": {2500, 1500},
		"mountaintop": {2250, 1500}, "pepper": {1500, 2250}, "coconut": {1500, 2250}}[k]
	// those numbers are milliseconds at 18 studs/s; turn them into tiles
	tiles := func(ms float64) float64 { return ms * 18 / 1000 / 4 }
	dist := float64(atoi(d["distance"])) / 10
	loc := strings.ToLower(d["sprinkler"])
	y, x := "", ""
	if strings.Contains(loc, "upper") {
		y = "w"
	} else if strings.Contains(loc, "lower") {
		y = "s"
	}
	if strings.Contains(loc, "left") {
		x = "a"
	} else if strings.Contains(loc, "right") {
		x = "d"
	}
	if y != "" {
		b.walk(tiles(dims[0]*dist), y)
	}
	if x != "" {
		b.walk(tiles(dims[1]*dist), x)
	}
	b.ms(300)
	one := func() {
		if kind == 1 || kind == 5 {
			b.tap("1")
			b.ms(400)
			return
		}
		for hold, i := 200, 0; i < 3; i++ { // these have to be placed mid-jump
			b.down("space")
			b.ms(hold)
			b.tap("1")
			b.up("space")
			b.ms(500)
			w, h := b.size()
			m := b.view(w-356, h-326, 340, 300)
			if m.has("standing", 20) {
				hold = max(hold-50, 100)
			} else if m.has("thisclose", 20) {
				hold = min(hold+50, 500)
			} else {
				return
			}
			b.ms(400)
		}
	}
	back, side := "w", "a"
	if y == "w" {
		back = "s"
	}
	if x == "a" {
		side = "d"
	}
	opp := map[string]string{"w": "s", "s": "w", "a": "d", "d": "a"}
	gap := tiles(1000)
	one()
	n := map[int]int{2: 2, 3: 3, 4: 4}[kind]
	if n >= 2 {
		b.walk(gap, back)
		b.ms(400)
		one()
	}
	if n >= 3 {
		b.walk(gap, side)
		b.ms(400)
		one()
	}
	switch n {
	case 2:
		b.walk(gap, opp[back])
	case 3:
		b.walk(gap*1.4, opp[back]+"+"+opp[side])
	case 4:
		b.walk(gap, opp[back])
		b.ms(400)
		one()
		b.walk(gap, opp[side])
	}
}

// ---- home ----

var toSlot = [][]step{
	{{"walk", "d", 4}, {"walk", "d+w", 20}},
	{{"walk", "w+d", 13}, {"walk", "w", 6}},
	{{"walk", "w", 20}, {"walk", "s", 4}},
	{{"walk", "a+w", 13}, {"walk", "w", 6}},
	{{"walk", "a", 4}, {"walk", "a+w", 20}},
	{{"walk", "a+w", 12}, {"walk", "a", 13}, {"walk", "a+w", 10}},
}

func (b *Bot) respawn() {
	b.focus()
	b.releaseAll()
	b.clearPopups()
	b.park()
	for _, k := range []string{"esc", "r", "enter"} {
		b.press(k, 60)
		b.ms(260)
	}
	w, _ := b.size()
	dead := false
	for i := 0; i < 80; i++ { // wait for the health bar to empty and refill
		b.ms(100)
		e := b.view(0, 0, w, 50).has("emptyhealth", 10)
		if e {
			dead = true
		} else if dead {
			break
		}
	}
	b.ms(2500 + 1000*min(b.misses, 4))
	if !b.findHUD() {
		b.lost("the game screen looks blocked after respawning")
	}
}

func (b *Bot) clearPopups() {
	for i := 0; i < 60; i++ { // talking to a bear
		w, h := b.size()
		m := b.view(w/2-50, 2*h/3, 100, h/3)
		x, y, ok := 0, 0, false
		if m != nil {
			x, y, ok = m.find("dialog", 0, 0, m.W, m.H, 10)
		}
		if !ok {
			break
		}
		_ = x
		b.click(w/2, 2*h/3+y)
	}
	w, h := b.size()
	if m := b.view(w/2-250, h/2-52, 500, 150); m != nil {
		if x, y, ok := m.find("no", 0, 0, m.W, m.H, 2); ok {
			b.click(w/2-250+x+8, h/2-52+y+6)
		}
	}
}

// goHome respawns at the hive and turns the camera the right way round.
func (b *Bot) goHome() {
	b.phase(inTravel)
	if b.fresh {
		ok := b.walkHome()
		b.fresh = false
		if ok {
			b.misses, b.atHive = 0, true
			return
		}
	}
	b.say("Heading back to the hive", "")
	for {
		if b.misses >= 5 {
			b.misses = 0
			b.say("Can't find the hive", "Five tries didn't work, so I'm rejoining. I saw "+b.sawGold)
			b.rejoin()
			return
		}
		b.respawn()
		// The camera keeps whatever angle it had, so never assume it: look from
		// above, turn to the hives and stand in the middle of our plot.
		if b.walkHome() {
			break
		}
		w, h := b.size()
		if !b.hivePrompt() && b.atSpawn(w, h) {
			b.taps("o", 8)
			b.run(toSlot[b.cfg().HiveSlot-1])
			b.ms(500)
			if b.hivePrompt() {
				break
			}
			b.misses++
			continue
		}
		if b.faceHive(w, h) {
			break
		}
		b.misses++
		if b.disconnected() {
			b.rejoin()
			return
		}
	}
	b.misses = 0
	b.atHive = true
}

func (b *Bot) atSpawn(w, h int) bool {
	b.taps("down", 11)
	b.taps("up", 5)
	b.taps("i", 5)
	found := false
	for i := 0; i < 4; i++ {
		b.ms(250)
		if b.view(0, 0, w, h/4).seesAny(spawnColors, 5, w) {
			found = true
			break
		}
		b.taps("right", 4)
	}
	b.taps("up", 2)
	b.taps("o", 5)
	return found
}

func (b *Bot) faceHive(w, h int) bool {
	if b.hivePrompt() { // standing on our pad: the hive fills the view on one side only
		look := func() float64 { b.ms(300); return b.view(w/2-w/7, b.off+100, 2*w/7, h/4).gold() }
		one := look()
		b.taps("right", 4)
		two := look()
		b.sawGold = fmt.Sprintf("%.0f%% and %.0f%% gold", one*100, two*100)
		if max(one, two) >= .25 && max(one, two) >= 1.4*min(one, two) {
			if one > two {
				b.taps("right", 4)
			}
			b.taps("o", 5)
			return true
		}
		b.taps("right", 4)
	}
	low := false
	for i := 0; i < 4; i++ {
		b.ms(270)
		if b.view(0, 3*h/4, w, h/4).seesAny(hiveColors, 4, w) {
			b.taps("right", 4)
			if low {
				b.taps("up", 1)
			}
			b.taps("o", 5)
			return true
		}
		b.taps("right", 4)
		if i == 1 {
			b.taps("down", 1)
			low = true
		}
	}
	if low {
		b.taps("up", 1)
	}
	return false
}

func (b *Bot) convert() {
	offer := func() bool { w, _ := b.size(); return b.view(w/2-200, b.off+36, 400, 120).eButton() }
	if !b.hivePrompt() || (b.bag() <= 2 && !offer()) {
		return // nothing to turn into honey
	}
	balloon := time.Since(b.mem.Balloon) > 45*time.Minute
	why := "Emptying the bag"
	if balloon {
		why = "Emptying the bag and the balloon, since it's been a while"
	}
	b.say("Making honey", why)
	b.phase(inHoney)
	defer b.phase(inTravel)
	start, last, lastAt, empty := time.Now(), b.bag(), time.Now(), 0
	var pressed time.Time
	for {
		if b.prompt().has("makehoney", 2) || (last > 2 && (pressed.IsZero() || time.Since(lastAt) > 4*time.Second && time.Since(pressed) > 8*time.Second)) {
			b.press("e", 100) // it says Make Honey, or the bag just isn't going down
			pressed = time.Now()
		}
		b.ms(1000)
		b.boosts(2)
		had := b.honeyNow()
		b.watch()
		if now := b.honeyNow(); last >= 0 && last < 2 && empty > 0 && had > 0 && now > had {
			b.mu.Lock()
			b.Tally.Balloon += now - had // the bag is empty, so this came from the balloon
			b.mu.Unlock()
		}
		if b.disconnected() {
			b.lost("got disconnected while converting")
		}
		v := b.bag()
		if v >= 0 && v < 2 {
			empty++
		} else {
			empty = 0
		}
		if empty >= 3 && (!balloon || !offer()) {
			if balloon {
				b.mem.Balloon = time.Now()
			}
			return
		}
		if math.Abs(v-last) > 0.8 || empty > 0 {
			last, lastAt = v, time.Now()
		}
		if time.Since(lastAt) > 90*time.Second {
			b.lost("converting got stuck")
		}
		if time.Since(start) > 12*time.Minute {
			b.mem.Balloon = time.Now()
			return
		}
	}
}

func (b *Bot) toRamp() {
	b.walk(5, "w")
	b.walk(9.2*float64(b.cfg().HiveSlot)-4, "d")
}

// toCannon hops onto the ramp and walks until it actually sees the cannon prompt.
func (b *Bot) toCannon() bool {
	away := false // once we're off the hive pads, the only prompt here is the cannon's
	see := func() bool { m := b.prompt(); return m.has("redcannon", 2) || (away && (m.eButton() || m.blueBox())) }
	b.down("space")
	b.down("d")
	b.ms(100)
	b.up("space")
	b.goTiles(2)
	b.down("w")
	b.goTiles(1.5)
	b.up("w")
	b.goTiles(1)
	away = true
	got := b.goUntil(60, see)
	b.up("d")
	for i := 0; got && i < 9; i++ {
		b.ms(250)
		if see() {
			if red := b.nearCannon(); red < .05 { // Black Bear and others have an E button too
				b.say("That's not the cannon", fmt.Sprintf("There's an E button here but no cannon (%.0f%% red)", red*100))
				return false
			}
			return true
		}
		b.walk(1.5, "a") // walked past it, step back
	}
	return false
}

func (b *Bot) nearCannon() float64 {
	w, h := b.size()
	return b.view(340, h/5, w-340, h*3/5).redNear()
}

// text is the writing on the pollen bar, which changes all the time while we
// are collecting.
func (b *Bot) text() string {
	w, _ := b.size()
	return b.view(w/2+60, b.off+3, 218, 29).pollen()
}

func (b *Bot) chore(ch Chore, c Config) {
	f := b.mem.field(ch.Key)
	b.say("Collecting the "+ch.Name, "It should be ready by now")
	b.mem.Chores[ch.Key] = time.Now() // even if it fails, don't get stuck on it
	b.remember()
	b.travel(ch.Key, f)
	b.ms(500)
	w, _ := b.size()
	if b.view(w/2-200, b.off+36, 400, 120).eButton() {
		b.press("e", 100)
		b.ms(600)
		b.say("Got the "+ch.Name, "")
		f.Streak = 0
		return
	}
	f.Streak++
	if f.Streak%2 == 0 && c.Cannon {
		f.Walk = !f.Walk
	}
	b.problem("missed the " + ch.Name + ", I'll try again next time it's due")
}

// ---- getting back in ----

var linkCode = regexp.MustCompile(`(?i)privateServerLinkCode=([\w-]+)`)
var shareCode = regexp.MustCompile(`(?i)share\?code=([\w-]+)&type=Server`)

func joinLink(server string) string {
	if m := linkCode.FindStringSubmatch(server); m != nil {
		return "roblox://placeID=1537690962&linkcode=" + url.QueryEscape(m[1])
	}
	if m := shareCode.FindStringSubmatch(server); m != nil {
		return "roblox://navigation/share_links?code=" + url.QueryEscape(m[1]) + "&type=Server"
	}
	return "roblox://placeID=1537690962"
}

func (b *Bot) rejoin() {
	c := b.cfg()
	b.atHive = false
	b.releaseAll()
	if !c.Rejoin {
		b.say("Disconnected", "Auto-rejoin is off, so I'm stopping here")
		panic(stopSig{})
	}
	for try := 1; ; try++ {
		link := joinLink(c.Server)
		if try%4 == 0 {
			link = joinLink("") // private server might be down
		}
		b.say("Rejoining the game", fmt.Sprintf("Try %d", try))
		closeRoblox(findRoblox())
		b.ms(4000)
		openURL(link)
		in := false
		for t := time.Now(); time.Since(t) < 4*time.Minute; {
			b.ms(1000)
			if b.hwnd = findRoblox(); b.hwnd == 0 {
				continue
			}
			if b.disconnected() {
				break
			}
			if b.findHUD() {
				in = true
				break
			}
		}
		if in {
			b.ms(4000)
			b.claimHive(c.HiveSlot)
			return
		}
		wait := min(try*15, 300)
		b.say("Couldn't get in", fmt.Sprintf("Waiting %d seconds before trying again", wait))
		b.ms(wait * 1000)
	}
}

func (b *Bot) claimHive(want int) {
	b.say("Claiming a hive", "")
	order := []int{want}
	for s := 1; s <= 6; s++ {
		if s != want {
			order = append(order, s)
		}
	}
	for i, s := range order {
		if i > 0 {
			b.respawn()
		}
		b.focus()
		b.taps("o", 8)
		b.run(toSlot[s-1])
		b.ms(600)
		// Without a hive, the only pads that offer anything are free ones.
		if b.prompt().has("claimhive", 2) || b.hivePrompt() {
			b.press("e", 100)
			b.ms(800)
			b.edit(func(c *Config) { c.HiveSlot = s })
			b.say("Claimed a hive", fmt.Sprintf("Slot %d", s))
			return
		}
	}
	b.lost("couldn't find a free hive")
}

// ---- the check button ----

func (b *Bot) checkSetup() {
	bad := 0
	b.quietTil = time.Now().Add(time.Minute) // looking doesn't need the mouse
	defer func() {                           // keep what I saw, it's the quickest way to fix a wrong reading
		if x, y, w, h := clientRect(b.hwnd); w > 0 {
			if m, err := grab(x, y, w, h); err == nil {
				m.savePNG(filepath.Join(dataDir(), "problems", "check.png"))
			}
		}
	}()
	tell := func(ok bool, good, fix string) {
		if ok {
			b.say("OK", good)
		} else {
			bad++
			b.say("Fix this", fix)
		}
	}
	b.hwnd = findRoblox()
	if b.hwnd == 0 {
		b.say("Fix this", "Open Bee Swarm Simulator first, using the Roblox app from roblox.com")
		return
	}
	b.focus()
	dpi := call(user32, "GetDpiForWindow", b.hwnd)
	tell(dpi == 96 || dpi == 0, "Display scale is 100%", fmt.Sprintf("Set Windows display scale to 100%% (it's %d%%), then restart Roblox", dpi*100/96))
	w, h := b.size()
	tell(w >= 800 && h >= 500, fmt.Sprintf("Roblox window is %dx%d", w, h), "Make the Roblox window bigger")
	hud := b.findHUD()
	tell(hud, "I can see the honey and pollen bar", "I can't see the honey and pollen bar. Close any menus and make sure nothing covers the game")
	if hud {
		v := b.bag()
		tell(v >= 0, fmt.Sprintf("Bag looks about %.0f%% full", v), "I can see the bar but not how full your bag is")
		b.speed = newSpeed(b.cfg().WalkSpeed)
		s := b.speedNow()
		b.say("OK", fmt.Sprintf("I read your speed as %.1f right now%s", s, map[bool]string{true: " with" + b.Buffs}[b.Buffs != ""]))
		tell(b.hivePrompt(), "You're at your hive", "Stand on your own hive pad and check again so I can read the hive sign")
	}
	if bad == 0 {
		b.say("All good", "Try a test trip from the Fields tab next")
	} else {
		b.say("Not ready yet", fmt.Sprintf("%d thing(s) to fix, listed below", bad))
	}
}

func (b *Bot) testTrip(k string) {
	b.speed = newSpeed(b.cfg().WalkSpeed)
	b.ready()
	b.goHome()
	if b.farm(k, "Test trip", 60*time.Second) {
		b.say("Test passed", "I reached "+fieldName(k)+" and the bag is filling")
	} else {
		b.say("Test failed", "I didn't end up in "+fieldName(k)+". The picture is in the problems folder")
	}
}
