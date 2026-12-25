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
	dashW   = 300
	dashTop = 178 // height without the timer list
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
	for _, x := range bosses {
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
	d := &Dash{u: u, maxH: 560}
	W, H := u.s(dashW), u.s(d.maxH)
	d.dc = call(gdi32, "CreateCompatibleDC", 0)
	_, px := dib(d.dc, W, H)
	d.cv = Canvas{W, H, px, d.dc}
	const ex = 0x80000 | 0x8 | 0x80 | 0x8000000 // layered, on top, not in the taskbar, never takes focus
	c := u.b.cfg()
	x, y := c.DashX, c.DashY
	if x == 0 && y == 0 {
		x, y = int(call(user32, "GetSystemMetrics", 0))-W-24, 120
	}
	d.h = call(user32, "CreateWindowExW", ex, u16("MikuBeeWindow"), u16("MIKU Bee dashboard"), 0x80000000, uintptr(x), uintptr(y), uintptr(W), uintptr(u.s(dashTop)), 0, 0, 0, 0)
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
	u, now := d.u, time.Now()
	b := u.b
	c := b.cfg()
	b.mu.Lock()
	status, why, bag, sp, bags, kills, probs, t0, p := b.Status, b.Why, b.Bag, b.SpeedNow, b.Bags, b.Kills, b.Problems, b.Started, b.peek
	b.mu.Unlock()
	run := b.running.Load()

	// borrow the main window's drawing tools for this canvas
	cv, dc := u.cv, u.dc
	u.cv, u.dc = d.cv, d.dc
	defer func() { u.cv, u.dc = cv, dc }()
	call(gdi32, "GdiFlush")
	for i := 0; i < len(d.cv.px); i += 4 {
		d.cv.px[i], d.cv.px[i+1], d.cv.px[i+2] = 0x22, 0x13, 0x0f
	}
	call(gdi32, "SetBkMode", u.dc, 1)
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
	y += 4
	if y != d.height {
		d.height = y
		call(user32, "SetWindowPos", d.h, 0, 0, 0, uintptr(u.s(dashW)), uintptr(u.s(y)), 0x16)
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
