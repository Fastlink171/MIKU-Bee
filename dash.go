package main

// The dashboard: a small always-on-top window you can watch while it works.
// Windows is told to leave it out of every screen capture, so the bot looks
// straight through it, and while the bot runs clicks pass through it too.

import (
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	dashW = 300 // the small one
	fullW = 660
	fullH = 486
)

type Dash struct {
	u      *UI
	h, dc  uintptr
	cv     Canvas
	maxH   int
	height int
	pass   bool
	hidden bool // Windows confirmed captures can't see it
}

var dash *Dash

type timer struct {
	name string
	at   time.Time
	note string
}

// timers gathers everything with a countdown, soonest first within its group.
func (b *Bot) timers(c Config, p Peek, now time.Time) (bugs, other []timer) {
	for _, m := range mobs {
		v, _ := c.value(m)
		if v == 0 {
			continue
		}
		var at time.Time
		for i, f := range m.Fields {
			if t := p.Killed[bugID(m.Key, f)]; i == 0 || t.Before(at) {
				at = t
			}
		}
		bugs = append(bugs, timer{name: m.Name, at: at})
	}
	for _, x := range tracks[:5] {
		if t, ok := p.Boss[x.Key]; ok {
			bugs = append(bugs, timer{name: x.Name, at: t})
		}
	}
	bugs = append(bugs, timer{name: "Mondo Chick", at: nextMondo(now)})
	for _, ch := range choreList {
		if c.Chores[ch.Key] {
			other = append(other, timer{name: ch.Name, at: p.Chores[ch.Key].Add(ch.Every)})
		}
	}
	for i, s := range c.Slots {
		if s.On {
			n := s.Item
			if n == "" {
				n = fmt.Sprintf("Slot %d", i+2)
			}
			other = append(other, timer{name: n, at: p.Used[i].Add(time.Duration(s.Mins) * time.Minute), note: "boost"})
		}
	}
	return
}

func left2(at, now time.Time) (string, int) {
	d := at.Sub(now)
	switch {
	case d <= 0:
		return "Ready", cGold
	case d < time.Hour:
		return fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60), cDim
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60), cDim
}

func newDash(u *UI) *Dash {
	d := &Dash{u: u, maxH: 620}
	W, H := u.s(fullW), u.s(d.maxH)
	d.dc = call(gdi32, "CreateCompatibleDC", 0)
	_, px := dib(d.dc, W, H)
	d.cv = Canvas{W, H, px, d.dc}
	const ex = 0x80000 | 0x8 | 0x80 | 0x8000000 // layered, on top, not in the taskbar, never takes focus
	c := u.b.cfg()
	x, y := c.DashX, c.DashY
	if x == 0 && y == 0 {
		x, y = int(call(user32, "GetSystemMetrics", 0))-W-24, 120
	}
	d.h = call(user32, "CreateWindowExW", ex, u16("MikuBeeWindow"), u16("MIKU Bee dashboard"), 0x80000000, uintptr(x), uintptr(y), uintptr(W), uintptr(u.s(fullH)), 0, 0, 0, 0)
	call(user32, "SetLayeredWindowAttributes", d.h, 0, 238, 2)
	call(user32, "SetWindowDisplayAffinity", d.h, 0x11)
	aff := new(uint32)
	call(user32, "GetWindowDisplayAffinity", d.h, ptr(aff))
	d.hidden = *aff == 0x11 || os.Getenv("MIKU_DASH") != ""
	return d
}

func (d *Dash) show(on bool) {
	if on && !d.hidden {
		d.u.b.say("The dashboard can't open here", "This Windows can't hide it from the bot, and it would block the view")
		return
	}
	v := uintptr(0)
	if on {
		v = 4 // show without taking focus
	}
	call(user32, "ShowWindow", d.h, v)
}

func (d *Dash) paint(target uintptr) {
	u := d.u
	// borrow the main window's drawing tools for this canvas
	cv, dc := u.cv, u.dc
	u.cv, u.dc = d.cv, d.dc
	defer func() { u.cv, u.dc = cv, dc }()
	call(gdi32, "GdiFlush")
	for i := 0; i < len(d.cv.px); i += 4 {
		d.cv.px[i], d.cv.px[i+1], d.cv.px[i+2] = 0x22, 0x13, 0x0f
	}
	call(gdi32, "SetBkMode", u.dc, 1)
	if u.b.cfg().DashSmall {
		d.small(target)
	} else {
		d.full(target)
	}
}

func (d *Dash) small(target uintptr) {
	u, now := d.u, time.Now()
	b := u.b
	c := b.cfg()
	b.mu.Lock()
	status, why, bag, sp, bags, kills, probs, t0, p := b.Status, b.Why, b.Bag, b.SpeedNow, b.Bags, b.Kills, b.Problems, b.Started, b.peek
	b.mu.Unlock()
	run := b.running.Load()
	u.ink("comb", dashW-150, 0, .5)
	u.title("MIKU Bee", 16, 8, 160, 34, 22, cText, left)
	dur := "Stopped"
	if run {
		e := now.Sub(t0)
		dur = fmt.Sprintf("%dh %02dm", int(e.Hours()), int(e.Minutes())%60)
	}
	u.text(dur, 170, 8, dashW-186, 34, 12, 600, cDim, right)
	u.text(status, 16, 42, dashW-32, 24, 15, 600, cText, left)
	y := 66
	if h := u.para(why, 16, y, dashW-32, 34, 12, cDim); h > 0 {
		y += h
	} else {
		u.text(why, 16, y, dashW-32, 18, 12, 400, cDim, left)
		y += 18
	}
	y += 8
	u.boxA(16, y, dashW-32, 6, 3, 0xffffff, .16, 0xffffff, 0)
	if bag >= 2 {
		u.box(16, y, int(max(6, float64(dashW-32)*bag/100)), 6, 3, cGold, cGold)
	}
	y += 12
	bt, st, hr := "-", "-", "-"
	if bag >= 0 {
		bt = fmt.Sprintf("%.0f%%", bag)
	}
	if sp > 0 {
		st = fmt.Sprintf("%.0f", sp)
	}
	if e := now.Sub(t0).Hours(); run && e > .05 {
		hr = fmt.Sprintf("%.1f", float64(bags)/e)
	}
	for i, v := range [][2]string{{"Bag", bt}, {"Bags/hr", hr}, {"Bugs", fmt.Sprint(kills)}, {"Speed", st}, {"Issues", fmt.Sprint(probs)}} {
		u.text(v[1], 16+i*54, y, 52, 20, 14, 600, cText, left)
		u.text(v[0], 16+i*54, y+18, 54, 16, 11, 400, cDim, left)
	}
	y += 40
	bugs, other := b.timers(c, p, now)
	list := func(head string, ts []timer) {
		if len(ts) == 0 {
			return
		}
		u.text(head, 16, y, 200, 20, 12, 600, cGold, left)
		y += 20
		for _, t := range ts {
			if y > d.maxH-20 {
				return
			}
			s, col := left2(t.at, now)
			u.text(t.name, 16, y, 180, 18, 13, 400, cText, left)
			u.text(s, 180, y, dashW-196, 18, 13, 600, col, right)
			y += 18
		}
		y += 6
	}
	list("Bugs and bosses", bugs)
	list("Free stuff and boosts", other)
	var next []string
	for i, o := range p.Next {
		if i > 2 {
			break
		}
		n := fieldName(o.Key)
		if o.Kind == "hunt" {
			n = strings.Join(o.Bugs, ", ")
		}
		for _, ch := range choreList {
			if ch.Key == o.Key {
				n = ch.Name
			}
		}
		next = append(next, n)
	}
	if len(next) > 0 {
		u.text("Up next", 16, y, 200, 20, 12, 600, cGold, left)
		u.text(strings.Join(next, ", then "), 16, y+20, dashW-32, 18, 12, 400, cDim, left)
		y += 44
	}
	d.finish(target, dashW, y+4, run)
}

// finish resizes the window to fit and puts the picture on screen.
func (d *Dash) finish(target uintptr, w, h int, run bool) {
	u := d.u
	if h*10000+w != d.height {
		d.height = h*10000 + w
		call(user32, "SetWindowPos", d.h, 0, 0, 0, uintptr(u.s(w)), uintptr(u.s(h)), 0x16)
	}
	if run != d.pass { // click-through while it works, movable while it doesn't
		d.pass = run
		ex := call(user32, "GetWindowLongPtrW", d.h, ^uintptr(19))
		if run {
			ex |= 0x20
		} else {
			ex &^= 0x20
		}
		call(user32, "SetWindowLongPtrW", d.h, ^uintptr(19), ex)
	}
	call(gdi32, "BitBlt", target, 0, 0, uintptr(d.cv.W), uintptr(d.cv.H), d.dc, 0, 0, 0xCC0020)
}

func (d *Dash) proc(m uint32, w, l uintptr) uintptr {
	switch m {
	case 0x0F:
		var p paint
		dc := call(user32, "BeginPaint", d.h, ptr(&p))
		d.paint(dc)
		call(user32, "EndPaint", d.h, ptr(&p))
		return 0
	case 0x14:
		return 1
	case 0x84: // drag it from anywhere
		return 2
	case 0x232: // finished moving
		var r rect
		call(user32, "GetWindowRect", d.h, ptr(&r))
		d.u.b.edit(func(c *Config) { c.DashX, c.DashY = int(r.L), int(r.T) })
	case 0x10:
		d.u.b.edit(func(c *Config) { c.Dash = false })
		d.show(false)
		return 0
	}
	return call(user32, "DefWindowProcW", d.h, uintptr(m), w, l)
}

var phaseName = [4]string{"Gathering", "Converting", "Travel", "Other"}
var phaseColor = [4]int{0x9fdcb8, cGold, 0x8fb4ea, 0xb8a4dc}
var nectarColor = [5]int{0x8fc0dc, 0xb49ae0, 0xe0a9c4, 0x8fd48a, 0xe8877c}

// full shows everything at once.
func (d *Dash) full(target uintptr) {
	u, now := d.u, time.Now()
	b := u.b
	c := b.cfg()
	b.mu.Lock()
	status, why, bag, kills, t0, p, t := b.Status, b.Why, b.Bag, b.Kills, b.Started, b.peek, b.Tally
	t.Samples = t.Samples[:len(t.Samples):len(t.Samples)]
	b.mu.Unlock()
	run := b.running.Load()
	if run {
		t.Spent[t.doing] += now.Sub(t.since)
	}
	var total time.Duration
	for _, s := range t.Spent {
		total += s
	}
	card := func(x, y, w, h int) { u.boxA(x, y, w, h, 10, 0xffffff, .05, cLine, .14) }
	pair := func(x, y, w int, k, v string) {
		u.text(k, x, y, w, 20, 13, 400, cDim, left)
		u.text(v, x, y, w, 20, 13, 600, cText, right)
	}
	u.ink("comb", fullW-150, 0, .5)
	u.title("MIKU Bee", 14, 6, 150, 32, 22, cText, left)
	u.text(status, 150, 6, 300, 32, 13, 600, cGold, left)

	// honey and session numbers
	card(12, 40, 206, 72)
	hn, hh, bl := "-", "-", "-"
	if t.Honey > 0 {
		hn, bl = short(float64(t.Honey)), short(float64(t.Balloon))
		if r := t.perHour(t0, now); r > 0 && run {
			hh = short(r)
		}
	}
	pair(22, 45, 186, "Honey", hn)
	pair(22, 66, 186, "Honey / hr", hh)
	pair(22, 87, 186, "Balloon honey", bl)
	card(12, 118, 206, 72)
	pair(22, 123, 186, "Active time", fmt.Sprintf("%dh %02dm", int(total.Hours()), int(total.Minutes())%60))
	pair(22, 144, 186, "Planter harvests", fmt.Sprint(t.Harvests))
	pair(22, 165, 186, "Disconnects", fmt.Sprint(t.Drops))

	// honey per hour over time
	card(226, 40, fullW-238, 150)
	const gx, gy, gw, gh = 238, 64, fullW - 262, 74
	u.text("Honey / hr over time", gx, 44, 200, 18, 11, 600, cDim, left)
	pts := t.rates(60)
	if len(pts) < 2 {
		u.text("The graph starts after two minutes of running", gx, gy, gw, gh, 13, 400, cDim, mid)
	} else {
		top := 1.0
		for _, v := range pts {
			top = max(top, v)
		}
		u.text("Best "+short(top), gx, 44, gw, 18, 11, 600, cDim, right)
		call(gdi32, "GdiFlush")
		x0, y0, W, H := u.s(gx), u.s(gy), u.s(gw), u.s(gh)
		for x := 0; x < W; x++ {
			f := float64(x) / float64(W-1) * float64(len(pts)-1)
			i := min(int(f), len(pts)-2)
			v := pts[i] + (pts[i+1]-pts[i])*(f-float64(i))
			line := float64(H) * (1 - v/top*.94)
			for y := 0; y < H; y++ {
				at := ((y0+y)*u.cv.W + x0 + x) * 4
				if a := clamp(float64(y) - line + .5); a > 0 {
					u.cv.blend(at, cGold, a*.22*(1-float64(y)/float64(H)*.7))
				}
				if a := clamp(1.3 - abs(float64(y)-line)); a > 0 {
					u.cv.blend(at, cGold, a)
				}
			}
		}
	}
	// where the time went
	x := float64(gx)
	u.boxA(gx, 146, gw, 8, 4, 0xffffff, .12, 0xffffff, 0)
	for i, s := range t.Spent {
		part := 0.0
		if total > 0 {
			part = float64(s) / float64(total)
		}
		if w := part * gw; w >= 1 {
			u.boxA(int(x), 146, int(w+.5), 8, 2, phaseColor[i], 1, 0, 0)
			x += w
		}
		lx := gx + i*gw/4
		u.box(lx, 167, 8, 8, 2, phaseColor[i], phaseColor[i])
		u.text(fmt.Sprintf("%s %.0f%%", phaseName[i], part*100), lx+12, 161, gw/4-12, 20, 11, 600, cDim, left)
	}

	// status, planters, nectar
	card(12, 198, 150, 52)
	bt := "Bag -"
	if bag >= 0 {
		bt = fmt.Sprintf("Bag %.0f%%", bag)
	}
	st := "Stopped"
	if run {
		st = "Running"
	}
	u.text(st, 22, 201, 70, 24, 13, 600, cText, left)
	u.text(bt, 84, 201, 68, 24, 13, 600, cText, right)
	u.boxA(22, 232, 130, 6, 3, 0xffffff, .16, 0xffffff, 0)
	if bag >= 4 {
		u.box(22, 232, int(130*bag/100), 6, 3, cGold, cGold)
	}
	for i, pl := range c.Planters {
		x := 170 + i*100
		card(x, 198, 92, 52)
		if pl.Ready.IsZero() {
			u.text("No planter", x+4, 198, 84, 52, 12, 400, cDim, mid)
			continue
		}
		s, col := left2(pl.Ready, now)
		u.text(pl.Name, x+4, 200, 84, 18, 12, 600, cText, mid)
		u.text(fieldName(pl.Field), x+4, 215, 84, 16, 11, 400, cDim, mid)
		u.text(s, x+4, 230, 84, 18, 12, 600, col, mid)
	}
	card(470, 198, fullW-482, 52)
	for i, n := range nectars {
		x := 474 + i*34
		u.boxA(x+4, 203, 26, 22, 6, nectarColor[i], .25, nectarColor[i], .9)
		u.text(n.Name[:1], x+4, 203, 26, 22, 12, 600, cText, mid)
		u.text(fmt.Sprintf("%d%%", t.Nectar[i]), x, 227, 34, 18, 11, 600, cDim, mid)
	}

	// three lists
	head := func(s, r string, x, w int) {
		u.boxA(x, 258, w, 22, 6, 0xffffff, .09, 0xffffff, 0)
		u.text(s, x+8, 258, w-16, 22, 12, 600, cGold, left)
		u.text(r, x+8, 258, w-16, 22, 11, 600, cDim, right)
	}
	row := func(x, w int, y *int, n, s string, col int) {
		if *y > fullH-18 {
			return
		}
		u.text(n, x+8, *y, w-16, 16, 12, 400, cText, left)
		u.text(s, x+8, *y, w-16, 16, 12, 600, col, right)
		*y += 16
	}
	bugs, _ := b.timers(c, p, now)
	y := 283
	head("Bug run and bosses", fmt.Sprintf("%d kills", kills), 12, 204)
	for _, x := range bugs {
		s, col := left2(x.at, now)
		row(12, 204, &y, x.name, s, col)
	}
	y = 283
	head("Quests", fmt.Sprintf("%d done", t.Quests), 224, 204)
	last := ""
	for _, g := range p.Quests {
		if g.Quest != last {
			last = g.Quest
			row(224, 204, &y, g.Quest, "", cText)
		}
		row(232, 196, &y, "\u25CB "+strings.TrimSuffix(g.String(), " (do this one yourself)"), "", cDim)
	}
	if len(p.Quests) == 0 {
		row(224, 204, &y, "No quests switched on", "", cDim)
	}
	if y < fullH-44 {
		u.para(why, 232, max(y+6, fullH-54), 188, 48, 11, cDim)
	}
	y = 283
	head("Dispensers and matches", "", 436, fullW-448)
	w := fullW - 448
	for _, ch := range choreList {
		n := strings.TrimSuffix(strings.TrimSuffix(ch.Name, " Dispenser"), " Clock")
		if n == "Wealth" {
			n = "Wealth Clock"
		}
		s, col := "Off", 0x6d7699
		if c.Chores[ch.Key] {
			s, col = left2(p.Chores[ch.Key].Add(ch.Every), now)
		}
		row(436, w, &y, n, s, col)
	}
	for _, k := range []string{"glue", "sticker"} {
		s, col := "Off", 0x6d7699
		if at, ok := p.Boss[k]; ok {
			s, col = left2(at, now)
		}
		row(436, w, &y, track(k).Name, s, col)
	}
	// memory matches side by side, to save room
	u.boxA(444, 445, w-16, 1, 0, 0xffffff, .14, -1, 0)
	for i, k := range []string{"mmbasic", "mmmega", "mmextreme", "mmnight"} {
		s, col := "-", 0x6d7699
		if at, ok := p.Boss[k]; ok {
			s, col = left2(at, now)
		}
		x := 440 + i*(w-8)/4
		u.text([]string{"Basic", "Mega", "Extreme", "Night"}[i], x, 448, (w-8)/4, 16, 11, 400, cDim, mid)
		u.text(s, x, 462, (w-8)/4, 16, 11, 600, col, mid)
	}
	d.finish(target, fullW, fullH, run)
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
