package main

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

type wndclass struct {
	Size, Style            uint32
	Proc                   uintptr
	Cls, Wnd               int32
	Inst, Icon, Cur, Brush uintptr
	Menu, Name             *uint16
	IconSm                 uintptr
}
type msg struct {
	H     uintptr
	M     uint32
	W, L  uintptr
	T     uint32
	X, Y  int32
	Extra uint32
}
type paint struct {
	DC    uintptr
	Erase int32
	R     rect
	A, B  int32
	Pad   [32]byte
}

// The palette: midnight navy, cream paper, lantern gold.
const (
	cInk   = 0x0b0f1d // text boxes
	cPanel = 0x0a0d1a
	cLine  = 0xd9d3c8
	cText  = 0xf7f1e6
	cDim   = 0xc3c6d6
	cGold  = 0xf0d79b
	cBad   = 0xffb09c
	cNight = 0x171b30 // dark text on gold
	winW   = 1024     // same shape as a 16:9 picture
	winH   = 576
)

type hot struct {
	x, y, w, h int
	f          func()
}

type UI struct {
	h, dc   uintptr
	b       *Bot
	up      *Updater
	cv      Canvas
	bg      *Pic
	inks    map[string]*Pic
	k       float64 // scale for high-DPI screens
	tab     int
	hots    []hot
	hover   int
	fonts   map[string]uintptr
	edits   map[string]uintptr
	mx, my  int
	secs    int
	asking  int    // which hotkey we are waiting for
	keyNote string // why the last key did not work
}

var ui *UI

func bgr(c int) uintptr   { return uintptr(c>>16&255 | c&0xff00 | c&255<<16) }
func (u *UI) s(v int) int { return int(float64(v)*u.k + .5) }

func (u *UI) font(size, weight int, face string) uintptr {
	id := fmt.Sprint(size, weight, face)
	if u.fonts[id] == 0 {
		u.fonts[id] = call(gdi32, "CreateFontW", uintptr(-u.s(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0, u16(face))
	}
	return u.fonts[id]
}
func (u *UI) write(s, face string, x, y, w, h, size, weight, col int, flags uintptr) {
	r := rect{int32(u.s(x)), int32(u.s(y)), int32(u.s(x + w)), int32(u.s(y + h))}
	call(gdi32, "SelectObject", u.dc, u.font(size, weight, face))
	call(gdi32, "SetTextColor", u.dc, bgr(col))
	call(user32, "DrawTextW", u.dc, u16(s), ^uintptr(0), ptr(&r), flags|0x800) // no & underlines
}
func (u *UI) text(s string, x, y, w, h, size, weight, col int, flags uintptr) {
	u.write(s, "Segoe UI", x, y, w, h, size, weight, col, flags)
}
func (u *UI) title(s string, x, y, w, h, size, col int, flags uintptr) {
	u.write(s, "Milonga", x, y, w, h, size, 400, col, flags)
}

const (
	left  = 0x24 | 0x8000 // single line, centered vertically, ends in ...
	mid   = 0x25 | 0x8000
	right = 0x26 | 0x8000
	wrap  = 0x10 | 0x8000
)

func (u *UI) boxA(x, y, w, h, r, fill int, a float64, line int, la float64) {
	call(gdi32, "GdiFlush") // let Windows finish its text before we touch pixels
	X, Y := u.s(x), u.s(y)
	u.cv.round(X, Y, u.s(x+w)-X, u.s(y+h)-Y, u.s(r), fill, a, line, la)
}
func (u *UI) box(x, y, w, h, r, fill, line int) { u.boxA(x, y, w, h, r, fill, 1, line, 1) }
func (u *UI) panel(x, y, w, h int) {
	u.ink("vine", x-84, y+h-232, .9) // grows up the side, behind the panel
	u.boxA(x, y, w, h, 16, cPanel, .76, cLine, .22)
	u.ink("comb", x+w-152, y+1, .55)
}
func (u *UI) over(x, y, w, h int) bool {
	return u.mx >= u.s(x) && u.mx < u.s(x+w) && u.my >= u.s(y) && u.my < u.s(y+h)
}
func (u *UI) ink(name string, x, y int, a float64) {
	call(gdi32, "GdiFlush")
	if u.inks[name] == nil {
		u.inks[name] = ink(name, u.k)
	}
	u.cv.put(u.inks[name], u.s(x), u.s(y), a)
}

// heading is a storybook title.
func (u *UI) heading(s string, x, y int) {
	u.title(s, x, y, 330, 30, 20, cText, left)
}
func (u *UI) button(s string, x, y, w, h int, main bool, f func()) {
	fill, a, line, la, col := 0xffffff, .07, cLine, .3, cText
	if u.over(x, y, w, h) {
		a, line, la = .16, cGold, .9
	}
	if main {
		fill, a, line, la, col = cGold, 1, cGold, 1, cNight
		if u.over(x, y, w, h) {
			fill, line = 0xffecbf, 0xffecbf
		}
	}
	u.boxA(x, y, w, h, 9, fill, a, line, la)
	u.text(s, x+4, y, w-8, h, 13, 600, col, mid)
	u.hots = append(u.hots, hot{x, y, w, h, f})
}
func (u *UI) toggle(on bool, title, note string, x, y, w int, f func()) {
	h, ty := 30, y+6
	if note != "" {
		h = 42
	}
	fill, a, dot, dx := 0xffffff, .18, cDim, x+3
	if on {
		fill, a, dot, dx = cGold, 1, cNight, x+17
	}
	u.boxA(x, ty, 32, 18, 9, fill, a, fill, a)
	u.box(dx, ty+3, 12, 12, 6, dot, dot)
	u.text(title, x+42, y+3, w-42, 24, 14, 600, cText, left)
	if note != "" {
		u.text(note, x+42, y+24, w-42, 18, 12, 400, cDim, left)
	}
	u.hots = append(u.hots, hot{x, y, w, h, f})
}

// para writes wrapped text and says how tall it came out.
func (u *UI) para(s string, x, y, w, room, size, col int) int {
	r := rect{0, 0, int32(u.s(w)), 0}
	call(gdi32, "SelectObject", u.dc, u.font(size, 400, "Segoe UI"))
	call(user32, "DrawTextW", u.dc, u16(s), ^uintptr(0), ptr(&r), 0x10|0x400|0x800)
	h := int(math.Ceil(float64(r.B) / u.k))
	if h > room {
		return -1
	}
	u.text(s, x, y, w, h+2, size, 400, col, 0x10)
	return h
}

func (u *UI) draw() {
	b := u.b
	c := b.cfg()
	b.mu.Lock()
	status, why, bag, sp, bags, probs, t0 := b.Status, b.Why, b.Bag, b.SpeedNow, b.Bags, b.Problems, b.Started
	log := append([]string(nil), b.Log[max(0, len(b.Log)-40):]...)
	mem, peek := b.view_, b.peek
	b.mu.Unlock()
	run := b.running.Load()
	u.hots = u.hots[:0]
	copy(u.cv.px, u.bg.px)
	call(gdi32, "SetBkMode", u.dc, 1)
	next, note, busy := u.up.state()

	u.ink("title", 24, 0, 1)
	u.title("MIKU Bee", 28, 14, 230, 54, 42, cText, left)
	for i, n := range tabNames {
		x := 396 + i*64
		col := cDim
		if u.tab == i || u.over(x, 14, 62, 44) {
			col = cText
		}
		u.text(n, x, 18, 62, 34, 14, 600, col, mid)
		if u.tab == i {
			u.ink("tab", x+7, 47, 1)
		}
		u.hots = append(u.hots, hot{x, 14, 62, 44, func() { u.show(i) }})
	}
	if run {
		u.button("Stop", 916, 18, 84, 34, true, b.stop)
	} else {
		u.button("Start", 916, 18, 84, 34, true, func() { u.commit(); b.start() })
	}
	if next != nil && !busy && u.tab != tabApp {
		u.button("Update to "+next.Version, 28, 520, 150, 34, true, u.update)
	}

	switch u.tab {
	case tabHome:
		const x, w = 684, 296 // the panel's inside
		u.panel(664, 72, 336, 484)
		u.title(status, x, 82, w, 40, 26, cText, left)
		y := 126
		if why == "" && len(log) == 0 {
			why = "Stand on your hive in Bee Swarm, then press Check setup."
		}
		if h := u.para(why, x, y, w, 80, 14, cDim); h > 0 {
			y += h
		}
		y += 14
		bt := "not seen yet"
		if bag >= 0 {
			bt = fmt.Sprintf("%.0f%%", bag)
		}
		u.ink("honey", x-2, y, 1)
		u.text("Bag", x+24, y, 80, 20, 13, 600, cText, left)
		u.text(bt, x+100, y, w-100, 20, 13, 600, cText, right)
		u.boxA(x, y+24, w, 8, 4, 0xffffff, .16, 0xffffff, 0)
		if bag >= 2 {
			u.box(x, y+24, int(max(8, float64(w)*bag/100)), 8, 4, cGold, cGold)
		}
		y += 46
		dur := "0m"
		if run && !t0.IsZero() {
			d := time.Since(t0)
			if dur = fmt.Sprintf("%dm", int(d.Minutes())); d >= time.Hour {
				dur = fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
			}
		}
		st := "-"
		if sp > 0 {
			st = fmt.Sprintf("%.1f", sp)
		}
		for i, v := range [][2]string{{"Running", dur}, {"Full bags", strconv.Itoa(bags)}, {"Problems", strconv.Itoa(probs)}, {"Speed", st}} {
			u.text(v[1], x+i*76, y, 74, 24, 17, 600, cText, left)
			u.text(v[0], x+i*76, y+23, 74, 18, 12, 400, cDim, left)
		}
		y += 52
		u.ink("divider", x-2, y-7, .9)
		y += 14
		for i := len(log) - 1; i >= 0; i-- { // newest first
			col := cDim
			if i == len(log)-1 {
				col = cText
			}
			if strings.Contains(log[i], "Something went wrong") || strings.Contains(log[i], "Fix this") || strings.Contains(log[i], "Test failed") {
				col = cBad
			}
			if y > 480 {
				break
			}
			h := u.para(log[i][10:], x, y, w, 500-y, 13, col)
			if h < 0 {
				break
			}
			y += h + 5
		}
		u.button("Check setup", x, 508, 94, 34, false, func() { u.commit(); b.test(b.checkSetup) })
		u.button("Dashboard", x+202, 508, 94, 34, false, func() {
			k := u.menu([]string{"Full dashboard", "Small dashboard", "Hide it"}, x+202, 508)
			if k < 0 {
				return
			}
			b.edit(func(c *Config) {
				c.Dash = k < 2
				if k < 2 {
					c.DashSmall = k == 1
				}
			})
			dash.show(k < 2)
		})
		u.button("Pictures", x+101, 508, 94, 34, false, func() { openURL(filepath.Join(dataDir(), "problems")) })
	case tabFields:
		u.panel(604, 72, 396, 484)
		u.text("Tick what you've unlocked. I'll try each one and favor the best.", 622, 82, 362, 22, 12, 400, cDim, left)
		for i, f := range fieldList {
			x, y := 622+(i%2)*184, 108+(i/2)*42
			m, t := mem[f.Key], ""
			if f.Need != "" {
				t = f.Need + "+ bees"
			}
			if m.Trips > 0 {
				t = fmt.Sprintf("%.1f%%/min, %d/%d", m.Rate, m.Trips-m.Fails, m.Trips)
			}
			u.toggle(c.Fields[f.Key], f.Name, "", x, y, 138, func() { b.edit(func(c *Config) { c.Fields[f.Key] = !c.Fields[f.Key] }) })
			u.text(t, x+42, y+23, 100, 15, 11, 400, cDim, left)
			u.button("Test", x+139, y+3, 38, 24, false, func() { u.commit(); u.show(0); b.test(func() { b.testTrip(f.Key) }) })
		}
		u.button("Forget results", 806+8, 108+8*42+3, 166, 26, false, func() {
			if !b.running.Load() {
				b.mem.Fields, b.mem.Hunts = map[string]*FieldMem{}, map[string]*HuntMem{}
				b.remember()
			}
		})
		u.toggle(c.Learn, "Pick the best field by itself", "Off means it takes turns between ticked fields", 622, 500, 360, func() { b.edit(func(c *Config) { c.Learn = !c.Learn }) })
	case tabBugs:
		u.panel(604, 72, 396, 484)
		u.text("I only go after bugs that help a quest, drop something you want, or are ticked here.", 622, 80, 362, 34, 12, 400, cDim, wrap)
		for i, m := range mobs {
			x, y := 622+(i%2)*184, 116+(i/2)*42
			v, why := c.value(m)
			at := time.Time{}
			for j, f := range m.Fields {
				if t := peek.Killed[bugID(m.Key, f)]; j == 0 || t.Before(at) {
					at = t
				}
			}
			note, _ := left2(at, time.Now())
			switch {
			case v == 0:
				note = "ignored"
			case strings.HasPrefix(why, "your quest"):
				note += ", for a quest"
			case strings.HasPrefix(why, "it can"):
				note += ", for items"
			}
			u.toggle(c.Hunt[m.Key], m.Name, "", x, y, 170, func() { b.edit(func(c *Config) { c.Hunt[m.Key] = !c.Hunt[m.Key] }) })
			u.text(note, x+42, y+23, 140, 15, 11, 400, cDim, left)
		}
		u.title("Items I want", 622, 242, 200, 30, 19, cText, left)
		for i, it := range wantable {
			x, y := 622+(i%3)*122, 274+(i/3)*28
			on := c.Wanted[it]
			fill, a, la := 0xffffff, .06, .25
			col := cDim
			if on {
				fill, a, la, col = cGold, .22, .9, cText
			}
			u.boxA(x, y, 114, 24, 8, fill, a, cGold, la)
			u.text(it, x+4, y, 106, 24, 12, 600, col, mid)
			u.hots = append(u.hots, hot{x, y, 114, 24, func() { b.edit(func(c *Config) { c.Wanted[it] = !c.Wanted[it] }) }})
		}
		u.label("Faster monster respawn, %", "Your bonus, for example 15 from Gifted Vicious", 622, 440)
	case tabQuests:
		u.panel(604, 72, 396, 484)
		u.text("Switch on a quest giver and pick the quest you're on. I'll go for its fields and bugs. Click a goal once it's done.", 622, 80, 362, 34, 12, 400, cDim, wrap)
		y := 118
		for _, g := range givers {
			q := c.Quests[g]
			u.toggle(q.On, g, "", 622, y, 170, func() {
				b.edit(func(c *Config) { q := c.Quests[g]; q.On = !q.On; c.Quests[g] = q })
			})
			lab := q.Name
			if lab == "" {
				lab = "Pick quest"
			}
			u.button(lab, 806, y, 176, 28, false, func() {
				names := slices.Sorted(maps.Keys(questBook[g]))
				if i := u.menu(names, 806, y+28); i >= 0 {
					b.edit(func(c *Config) { c.Quests[g] = Quest{On: true, Name: names[i]} })
				}
			})
			y += 34
			if !q.On {
				continue
			}
			for i, goal := range questBook[g][q.Name] {
				if y > 526 {
					break
				}
				done := i < len(q.Done) && q.Done[i]
				col, mark := cText, "\u25CB "
				if done {
					col, mark = cDim, "\u25CF "
				}
				u.text(mark+goal.String(), 664, y, 316, 20, 12, 400, col, left)
				u.hots = append(u.hots, hot{640, y, 340, 20, func() {
					b.edit(func(c *Config) {
						q := c.Quests[g]
						d := make([]bool, len(questBook[g][q.Name]))
						copy(d, q.Done)
						d[i] = !d[i]
						q.Done = d
						if !slices.Contains(d, false) {
							b.Tally.Quests++ // edit already holds the lock
						}
						c.Quests[g] = q
					})
				}})
				y += 20
			}
			y += 6
		}
	case tabBoosts:
		u.panel(604, 72, 396, 484)
		u.text("I never use an item unless its switch is on. Put the item in that hotbar slot in the game first.", 622, 80, 362, 34, 12, 400, cDim, wrap)
		for i := range c.Slots {
			sl, y := c.Slots[i], 122+i*66
			lab := sl.Item
			if lab == "" {
				lab = "Pick item"
			}
			u.toggle(sl.On, fmt.Sprintf("Slot %d", i+2), "", 622, y, 100, func() {
				if b.cfg().Slots[i].Item == "" {
					return // nothing chosen yet
				}
				b.edit(func(c *Config) { c.Slots[i].On = !c.Slots[i].On })
			})
			u.button(lab, 736, y, 146, 28, false, func() {
				var names []string
				for _, it := range boostItems {
					names = append(names, fmt.Sprintf("%s (%d min)", it.Name, it.Mins))
				}
				if k := u.menu(names, 736, y+28); k >= 0 {
					b.edit(func(c *Config) {
						c.Slots[i].Item, c.Slots[i].Mins, c.Slots[i].On = boostItems[k].Name, boostItems[k].Mins, false
					})
				}
			})
			u.button(fmt.Sprintf("%d min", sl.Mins), 890, y, 92, 28, false, func() {
				opts := []int{1, 2, 3, 5, 10, 15, 20, 30, 45, 60, 120}
				var names []string
				for _, o := range opts {
					names = append(names, fmt.Sprintf("Every %d min", o))
				}
				if k := u.menu(names, 890, y+28); k >= 0 {
					b.edit(func(c *Config) { c.Slots[i].Mins = opts[k] })
				}
			})
			u.text("Use it", 664, y+32, 66, 24, 12, 400, cDim, left)
			u.button(boostWhen[sl.When], 736, y+32, 146, 24, false, func() { b.edit(func(c *Config) { c.Slots[i].When = (c.Slots[i].When + 1) % len(boostWhen) }) })
		}
	case tabTimers:
		u.panel(604, 72, 396, 484)
		u.heading("Free stuff I collect", 622, 78)
		for i, ch := range choreList {
			u.toggle(c.Chores[ch.Key], strings.TrimSuffix(ch.Name, " Dispenser"), "", 622+(i%2)*184, 108+(i/2)*28, 176, func() { b.edit(func(c *Config) { c.Chores[ch.Key] = !c.Chores[ch.Key] }) })
		}
		u.heading("Timers for what you do", 622, 226)
		u.text("Click one when you've done it, and I'll count down.", 622, 254, 362, 18, 12, 400, cDim, left)
		for i, x := range tracks {
			px, py := 622+(i%3)*122, 278+(i/3)*28
			lab := x.Name
			if t, ok := peek.Boss[x.Key]; ok {
				s, _ := left2(t, time.Now())
				lab = strings.Fields(x.Name)[0] + " " + s
			}
			u.button(lab, px, py, 116, 24, false, func() {
				switch u.menu([]string{"Did it just now", "It's ready now", "Stop tracking"}, px, py+24) {
				case 0:
					d := x.Every
					if i < 5 {
						d = b.cfg().respawn(d)
					}
					b.boss(x.Key, time.Now().Add(d))
				case 1:
					b.boss(x.Key, time.Now())
				case 2:
					b.boss(x.Key, time.Time{})
				}
			})
		}
		u.heading("Planters", 622, 396)
		for i, pl := range c.Planters {
			y := 428 + i*40
			name, field, state := "Planter", "Field", "Placed it"
			if pl.Name != "" {
				name = pl.Name
			}
			if pl.Field != "" {
				field = fieldName(pl.Field)
			}
			if !pl.Ready.IsZero() {
				s, _ := left2(pl.Ready, time.Now())
				state = s
			}
			u.button(name, 622, y, 116, 30, false, func() {
				if k := u.menu(planterNames, 622, y+30); k >= 0 {
					b.edit(func(c *Config) { c.Planters[i] = Planter{Name: planterNames[k], Field: c.Planters[i].Field} })
				}
			})
			u.button(field, 744, y, 116, 30, false, func() {
				var names []string
				for _, f := range fieldList {
					names = append(names, f.Name)
				}
				if k := u.menu(names, 744, y+30); k >= 0 {
					b.edit(func(c *Config) { c.Planters[i] = Planter{Name: c.Planters[i].Name, Field: fieldList[k].Key} })
				}
			})
			u.button(state, 866, y, 116, 30, false, func() {
				pl := b.cfg().Planters[i]
				if pl.Name == "" || pl.Field == "" {
					return
				}
				if pl.Ready.IsZero() {
					h := planterHours[pl.Field][pl.Name]
					b.edit(func(c *Config) { c.Planters[i].Ready = time.Now().Add(time.Duration(h * float64(time.Hour))) })
					return
				}
				switch u.menu([]string{"Harvested it", "I placed it just now", "Clear"}, 866, y+30) {
				case 0:
					b.mu.Lock()
					b.Tally.Harvests++
					b.mu.Unlock()
					b.edit(func(c *Config) { c.Planters[i].Ready = time.Time{} })
				case 1:
					h := planterHours[pl.Field][pl.Name]
					b.edit(func(c *Config) { c.Planters[i].Ready = time.Now().Add(time.Duration(h * float64(time.Hour))) })
				case 2:
					b.edit(func(c *Config) { c.Planters[i] = Planter{} })
				}
			})
		}
	case tabSettings:
		u.panel(604, 72, 396, 484)
		u.ink("bee", 916, 500, .9)
		u.heading("Your character", 624, 80)
		u.label("Walk speed", "From the game's settings, with no buffs on", 624, 114)
		u.label("Hive slot, 1 to 6", "1 is the closest hive to the red cannon", 624, 160)
		u.label("Longest stay in a field, minutes", "It leaves sooner when the bag is full", 624, 206)
		u.text("Sprinkler", 624, 254, 200, 30, 14, 600, cText, left)
		u.button(sprinklers[c.Sprinkler], 892, 254, 88, 30, false, func() { b.edit(func(c *Config) { c.Sprinkler = (c.Sprinkler + 1) % len(sprinklers) }) })
		u.toggle(c.Cannon, "I have the red cannon and a glider", "Faster trips. Leave off if you're missing either", 624, 296, 356, func() { b.edit(func(c *Config) { c.Cannon = !c.Cannon }) })
		u.heading("Hotkeys", 624, 358)
		for i, n := range []string{"Start", "Stop"} {
			y, k := 394+i*38, c.StartKey
			if i == 1 {
				k = c.StopKey
			}
			lab := k.String()
			if u.asking == i+1 {
				lab = "Press a key..."
			}
			u.text(n, 624, y, 120, 30, 14, 600, cText, left)
			u.button(lab, 830, y, 150, 30, u.asking == i+1, func() {
				if u.asking == i+1 {
					u.listen(0)
				} else {
					u.listen(i + 1)
				}
			})
		}
		hint := "Click one, then press the key you want. Use the same key for both to start and stop with it. Esc cancels."
		if u.keyNote != "" {
			hint = u.keyNote
		}
		u.text(hint, 624, 474, 280, 50, 12, 400, cDim, wrap)
	case tabApp:
		u.panel(604, 72, 396, 484)
		u.ink("bee", 916, 440, .9)
		u.toggle(c.PauseOnTouch, "Pause when I use the PC", "Lets go the moment you touch mouse or keyboard", 624, 82, 356, func() { b.edit(func(c *Config) { c.PauseOnTouch = !c.PauseOnTouch }) })
		u.toggle(c.AwayStart, "Start by itself when I'm away", "Only if Bee Swarm is already open", 624, 130, 356, func() { b.edit(func(c *Config) { c.AwayStart = !c.AwayStart }) })
		u.label("Minutes that count as away", "Used by both options above", 624, 180)
		u.toggle(c.Rejoin, "Rejoin after a disconnect", "Reopens Roblox, then claims a hive", 624, 228, 356, func() { b.edit(func(c *Config) { c.Rejoin = !c.Rejoin }) })
		u.label("Private server link", "Optional. Leave empty to use public servers", 624, 278)
		u.heading("Background", 624, 362)
		u.button("Change picture", 624, 396, 130, 32, false, u.pickPicture)
		if c.Picture != "" {
			u.button("Original", 762, 396, 90, 32, false, func() { u.setPicture("") })
		}
		u.heading("Updates", 624, 440)
		if note == "" {
			note = "Version " + version
		}
		u.text(note, 624, 470, 356, 22, 12, 400, cDim, left)
		if next != nil && !busy {
			u.button("Update to "+next.Version, 624, 500, 150, 34, true, u.update)
		} else {
			u.button("Check for updates", 624, 500, 150, 34, false, func() { go u.up.check() })
		}
		u.button("Open app folder", 782, 500, 130, 34, false, func() { openURL(dataDir()) })
	}
	if u.tab >= tabBugs {
		for _, r := range editSpots { // frames for the text boxes
			if r.tab == u.tab {
				u.boxA(r.x-8, r.y-4, r.w+16, 30, 7, cInk, 1, cLine, .35)
			}
		}
	}
}

const (
	tabHome = iota
	tabFields
	tabBugs
	tabQuests
	tabBoosts
	tabTimers
	tabSettings
	tabApp
)

var tabNames = []string{"Home", "Fields", "Bugs", "Quests", "Boosts", "Timers", "Settings", "App"}

// menu pops up a list to pick from. It returns -1 if nothing was picked.
func (u *UI) menu(items []string, x, y int) int {
	m := call(user32, "CreatePopupMenu")
	defer call(user32, "DestroyMenu", m)
	for i, s := range items {
		fl := uintptr(0)
		if i > 0 && i%24 == 0 {
			fl = 0x20 // start another column
		}
		call(user32, "AppendMenuW", m, fl, uintptr(i+1), u16(strings.ReplaceAll(s, "&", "&&")))
	}
	p := point{int32(u.s(x)), int32(u.s(y))}
	call(user32, "ClientToScreen", u.h, ptr(&p))
	return int(int32(call(user32, "TrackPopupMenu", m, 0x100, uintptr(p.X), uintptr(p.Y), 0, u.h, 0))) - 1
}

func (u *UI) label(s, n string, x, y int) {
	u.text(s, x, y, 260, 22, 14, 600, cText, left)
	u.text(n, x, y+20, 262, 18, 12, 400, cDim, left)
}

// ---- text boxes on the Settings tab ----

var editSpots = map[string]struct{ tab, x, y, w int }{
	"speed": {tabSettings, 916, 122, 56}, "slot": {tabSettings, 916, 168, 56}, "mins": {tabSettings, 916, 214, 56}, "idle": {tabApp, 916, 188, 56}, "server": {tabApp, 632, 324, 340}, "fast": {tabBugs, 916, 448, 56}}

func (u *UI) setPicture(path string) {
	p, err := background(path, u.cv.W, u.cv.H)
	if err != nil {
		u.b.say("That picture didn't open", "Try a .png or .jpg")
		return
	}
	u.bg = p
	if path != u.b.cfg().Picture {
		u.b.edit(func(c *Config) { c.Picture = path })
	}
	u.b.dirty()
}

type openName struct {
	Size                   uint32
	Owner, Inst            uintptr
	Filter, Custom         uintptr
	CustomLen, FilterIndex uint32
	File                   uintptr
	FileLen                uint32
	Title                  uintptr
	TitleLen               uint32
	Dir, Caption           uintptr
	Flags                  uint32
	Off, ExtOff            uint16
	Ext, Data, Hook, Tmpl  uintptr
	Res                    uintptr
	Res2, FlagsEx          uint32
}

func (u *UI) pickPicture() {
	buf := make([]uint16, 1024)
	fl := append(utf16.Encode([]rune("Pictures\x00*.png;*.jpg;*.jpeg\x00\x00")), 0)
	o := openName{Owner: u.h, Filter: ptr(&fl[0]), File: ptr(&buf[0]), FileLen: 1024, Flags: 0x81808}
	o.Size = uint32(unsafe.Sizeof(o))
	if call(syscall.NewLazyDLL("comdlg32.dll"), "GetOpenFileNameW", ptr(&o)) == 0 {
		return
	}
	// keep a copy, so moving the original doesn't break the look
	src := syscall.UTF16ToString(buf)
	raw, err := os.ReadFile(src)
	dst := filepath.Join(dataDir(), "background"+strings.ToLower(filepath.Ext(src)))
	if err != nil || os.WriteFile(dst, raw, 0o644) != nil {
		u.b.say("That picture didn't open", "Try a .png or .jpg")
		return
	}
	u.setPicture(dst)
}

func (u *UI) update() {
	u.commit()
	u.b.stop()
	go func() {
		for i := 0; i < 200 && u.b.running.Load(); i++ {
			time.Sleep(20 * time.Millisecond)
		}
		u.up.install(func(exe string) error {
			if err := relaunch(exe); err != nil {
				return err
			}
			call(user32, "PostMessageW", u.h, 0x10, 0, 0)
			return nil
		})
	}()
}

func (u *UI) makeEdits() {
	for n, r := range editSpots {
		h := call(user32, "CreateWindowExW", 0, u16("EDIT"), 0, 0x40000080, uintptr(u.s(r.x)), uintptr(u.s(r.y)), uintptr(u.s(r.w)), uintptr(u.s(22)), u.h, 0, 0, 0)
		call(user32, "SendMessageW", h, 0x30, u.font(15, 400, "Segoe UI"), 1)
		u.edits[n] = h
	}
}
func (u *UI) fill() {
	c := u.b.cfg()
	set := func(n, v string) { call(user32, "SetWindowTextW", u.edits[n], u16(v)) }
	set("speed", strconv.FormatFloat(c.WalkSpeed, 'f', -1, 64))
	set("slot", strconv.Itoa(c.HiveSlot))
	set("mins", strconv.Itoa(c.FieldMins))
	set("idle", strconv.Itoa(c.IdleMins))
	set("server", c.Server)
	set("fast", strconv.Itoa(c.FastSpawn))
}
func (u *UI) commit() {
	if u.tab < tabBugs {
		return
	}
	get := func(n string) string {
		b := make([]uint16, 512)
		k := call(user32, "GetWindowTextW", u.edits[n], ptr(&b[0]), 512)
		return strings.TrimSpace(syscall.UTF16ToString(b[:k]))
	}
	u.b.edit(func(c *Config) {
		if v, e := strconv.ParseFloat(strings.ReplaceAll(get("speed"), ",", "."), 64); e == nil {
			c.WalkSpeed = v
		}
		if v, e := strconv.Atoi(get("slot")); e == nil {
			c.HiveSlot = v
		}
		if v, e := strconv.Atoi(get("mins")); e == nil {
			c.FieldMins = v
		}
		if v, e := strconv.Atoi(get("idle")); e == nil {
			c.IdleMins = v
		}
		c.Server = get("server")
		if v, e := strconv.Atoi(get("fast")); e == nil {
			c.FastSpawn = v
		}
	})
	u.fill()
}
func (u *UI) show(tab int) {
	u.commit()
	if u.asking != 0 {
		u.listen(0)
	}
	u.keyNote = ""
	u.tab = tab
	if tab >= tabBugs {
		u.fill()
	}
	for n, e := range u.edits {
		v := uintptr(0)
		if editSpots[n].tab == tab {
			v = 5
		}
		call(user32, "ShowWindow", e, v)
	}
	call(user32, "SetFocus", u.h)
	u.b.dirty()
}

func proc(h uintptr, m uint32, w, l uintptr) uintptr {
	u := ui
	if dash != nil && h == dash.h {
		return dash.proc(m, w, l)
	}
	switch m {
	case 0x0F: // paint, drawn off-screen first so it never flickers
		var p paint
		dc := call(user32, "BeginPaint", h, ptr(&p))
		if u != nil && u.bg != nil {
			u.draw()
			call(gdi32, "BitBlt", dc, 0, 0, uintptr(u.cv.W), uintptr(u.cv.H), u.dc, 0, 0, 0xCC0020)
		}
		call(user32, "EndPaint", h, ptr(&p))
		return 0
	case 0x14:
		return 1
	case 0x200:
		u.mx, u.my = int(int16(l)), int(int16(l>>16))
		at := -1
		for i, a := range u.hots {
			if u.over(a.x, a.y, a.w, a.h) {
				at = i
				break
			}
		}
		if at != u.hover { // only redraw when something actually lights up
			u.hover = at
			call(user32, "InvalidateRect", h, 0, 0)
		}
	case 0x201:
		u.mx, u.my = int(int16(l)), int(int16(l>>16))
		for _, a := range u.hots {
			if u.over(a.x, a.y, a.w, a.h) {
				if u.tab >= tabBugs && a.y > 60 {
					u.commit()
				}
				a.f()
				break
			}
		}
		call(user32, "InvalidateRect", h, 0, 0)
	case 0x113: // once a second
		if u.b.running.Load() && call(user32, "IsIconic", h) == 0 {
			call(user32, "InvalidateRect", h, 0, 0)
		}
		if u.b.cfg().Dash {
			call(user32, "InvalidateRect", dash.h, 0, 0)
			if u.secs%5 == 0 { // games like to push themselves in front
				call(user32, "SetWindowPos", dash.h, ^uintptr(0), 0, 0, 0, 0, 0x13)
			}
		}
		if (u.tab == tabBugs || u.tab == tabHome || u.tab == tabTimers) && call(user32, "IsIconic", h) == 0 && !u.b.running.Load() {
			call(user32, "InvalidateRect", h, 0, 0)
		}
		if u.secs++; u.secs%(6*3600) == 0 {
			go u.up.check()
		}
		c := u.b.cfg()
		if c.AwayStart && !u.b.running.Load() && tick()-lastInputTick() > uint32(c.IdleMins*60000) && findRoblox() != 0 {
			u.b.say("You're away", "Starting by myself")
			u.b.start()
		}
	case 0x100, 0x104: // a key, only of interest when picking a hotkey
		if u.asking != 0 {
			u.heard(int(w))
			call(user32, "InvalidateRect", h, 0, 0)
			return 0
		}
	case 0x312:
		if c := u.b.cfg(); w == 1 && !(c.StartKey == c.StopKey && u.b.running.Load()) {
			u.commit()
			u.b.start()
		} else {
			u.b.stop()
		}
	case 0x133: // colors inside the text boxes
		call(gdi32, "SetTextColor", w, bgr(cText))
		call(gdi32, "SetBkColor", w, bgr(cInk))
		return editBrush
	case 0x10:
		u.commit()
		u.b.stop()
		for i := 0; i < 100 && u.b.running.Load(); i++ {
			time.Sleep(20 * time.Millisecond)
		}
		call(user32, "DestroyWindow", h)
		return 0
	case 0x02:
		call(user32, "PostQuitMessage", 0)
		return 0
	}
	return call(user32, "DefWindowProcW", h, uintptr(m), w, l)
}

var editBrush uintptr

func main() {
	runtime.LockOSThread()
	debug.SetGCPercent(40)                                     // stay small next to your games
	call(user32, "SetProcessDpiAwarenessContext", ^uintptr(3)) // per-monitor aware
	b := newBot()
	k := float64(call(user32, "GetDpiForSystem")) / 96
	if k < 1 {
		k = 1
	}
	ui = &UI{b: b, k: k, fonts: map[string]uintptr{}, edits: map[string]uintptr{}, inks: map[string]*Pic{}, hover: -1, up: &Updater{dirty: func() {}}}
	W, H := ui.s(winW), ui.s(winH)
	ttf, _ := assets.ReadFile("assets/ui/milonga.ttf") // travels with the app, nothing to install
	fonts := new(uint32)
	call(gdi32, "AddFontMemResourceEx", ptr(&ttf[0]), uintptr(len(ttf)), 0, ptr(fonts))
	ui.dc = call(gdi32, "CreateCompatibleDC", 0)
	_, px := dib(ui.dc, W, H)
	ui.cv = Canvas{W, H, px, ui.dc}
	for _, p := range []string{b.cfg().Picture, ""} { // yours, then the original
		if ui.bg == nil {
			ui.bg, _ = background(p, W, H)
		}
	}
	if ui.bg == nil {
		ui.bg = plain(W, H)
	}
	editBrush = call(gdi32, "CreateSolidBrush", bgr(cInk))
	inst := call(kernel32, "GetModuleHandleW", 0)
	name, _ := syscall.UTF16PtrFromString("MikuBeeWindow")
	icon := call(user32, "LoadIconW", inst, 1)
	wc := wndclass{Size: 80, Proc: syscall.NewCallback(proc), Inst: inst, Name: name, Icon: icon, IconSm: icon, Cur: call(user32, "LoadCursorW", 0, 32512)}
	call(user32, "RegisterClassExW", ptr(&wc))
	const style = 0x02CA0000 // fixed-size window with minimize and close
	r := rect{0, 0, int32(ui.s(winW)), int32(ui.s(winH))}
	call(user32, "AdjustWindowRectEx", ptr(&r), style, 0, 0)
	ui.h = call(user32, "CreateWindowExW", 0, ptr(name), u16("MIKU Bee"), style, 0x80000000, 0x80000000, uintptr(r.R-r.L), uintptr(r.B-r.T), 0, 0, inst, 0)
	if ui.h == 0 {
		os.Exit(1)
	}
	ui.makeEdits()
	ui.fill()
	b.dirty = func() { call(user32, "InvalidateRect", ui.h, 0, 0) }
	ui.up.dirty = b.dirty
	go func() { cleanOld(); ui.up.check() }()
	if !ui.bind() {
		b.say("A hotkey isn't working", "Another program is using it. Pick a different one in Settings")
	}
	call(user32, "SetTimer", ui.h, 1, 1000, 0)
	dash = newDash(ui)
	b.dirty = func() {
		call(user32, "InvalidateRect", ui.h, 0, 0)
		call(user32, "InvalidateRect", dash.h, 0, 0)
	}
	call(user32, "ShowWindow", ui.h, 5)
	dash.show(b.cfg().Dash)
	devHooks()
	var m msg
	for int32(call(user32, "GetMessageW", ptr(&m), 0, 0, 0)) > 0 {
		call(user32, "TranslateMessage", ptr(&m))
		call(user32, "DispatchMessageW", ptr(&m))
	}
}

// devHooks lets the automated tests open a given tab.
func devHooks() {
	if t := os.Getenv("MIKU_TAB"); t != "" {
		ui.show(atoi(t))
	}
	if os.Getenv("MIKU_DEMO") != "" { // fill the graph so its look can be checked
		h := int64(6_946_466_736)
		b := ui.b
		b.Started, b.Kills, b.Bag = time.Now().Add(-95*time.Minute), 14, 62
		b.Tally.First, b.Tally.since, b.Tally.Balloon = h, time.Now(), 212_000_000
		b.Tally.Spent = [4]time.Duration{58 * time.Minute, 17 * time.Minute, 14 * time.Minute, 6 * time.Minute}
		for i := 0; i < 95; i++ {
			b.Tally.Samples = append(b.Tally.Samples, Sample{b.Started.Add(time.Duration(i) * time.Minute), h - b.Tally.First})
			h += int64(9e6 + 5e6*math.Sin(float64(i)/7) + 3e6*math.Sin(float64(i)*1.9))
		}
		b.Tally.Honey = h
	}
	if os.Getenv("MIKU_GO") != "" {
		ui.b.start()
	}
}
