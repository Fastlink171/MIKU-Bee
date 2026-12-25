package main

// The hands: moving, pressing keys, and keeping them on the Roblox window only.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Signals that unwind whatever the bot is doing.
type stopSig struct{}
type takeoverSig struct{}
type lostSig struct{ why string }

func (b *Bot) lost(f string, a ...any) { panic(lostSig{fmt.Sprintf(f, a...)}) }

// check runs constantly: stop button, you touching the PC, focus stolen.
func (b *Bot) check() {
	if b.stopping.Load() {
		panic(stopSig{})
	}
	if b.cfg().PauseOnTouch && b.humanTouched() && time.Now().After(b.quietTil) {
		panic(takeoverSig{})
	}
}

// humanTouched spots real use: the mouse moved a clear distance, or a key or
// button is down that isn't ours. A mouse sensor twitching on the desk or some
// other program poking Windows doesn't count.
func (b *Bot) humanTouched() bool {
	t := lastInputTick()
	if t == b.lastSeen && b.humanN == 0 {
		return false
	}
	b.lastSeen = t
	now := time.Now()
	x, y := cursor()
	if !b.curSet || now.Sub(b.curAt) > 2*time.Second {
		far := b.curSet && moved(x-b.curX, y-b.curY)
		b.curX, b.curY, b.curAt, b.curSet = x, y, now, true // slow drift never adds up
		if far {
			b.touch = "You moved the mouse"
			return true
		}
	}
	if moved(x-b.curX, y-b.curY) {
		b.touch, b.curSet = "You moved the mouse", false
		return true
	}
	c := b.cfg()
	key := b.foreignKey(c.StartKey.Key, c.StopKey.Key)
	if key == 0 {
		b.humanN = 0
		return false
	}
	if b.humanN++; b.humanN < 3 { // still down on the third look, so not a blip
		return false
	}
	b.humanN = 0
	b.touch = "You pressed " + pressName(key)
	return true
}

func moved(dx, dy int) bool { return dx*dx+dy*dy > 60*60 }

func pressName(vk int) string {
	if vk <= 6 {
		return "a mouse button"
	}
	return Hotkey{Key: vk}.String()
}

// foreignKey finds a key that is down without us holding it.
func (b *Bot) foreignKey(skip ...int) int {
	fresh := int32(tick()-b.lastSent) < 250 // our own key may still be on its way up
	ours := map[int]bool{}
	for k := range scan {
		if fresh || b.held[k] {
			ours[vkOf(k)] = true
		}
	}
	for _, k := range skip {
		ours[k] = true
	}
	// The left button is left out: we click too, and you'd move the mouse anyway.
	for vk := 2; vk < 0xDF; vk++ {
		if vk == 3 || vk == 7 || vk >= 0x0E && vk <= 0x12 || vk >= 0xA0 && vk <= 0xB7 || ours[vk] {
			continue // modifiers come with other keys, media keys don't matter
		}
		if keyDown(vk) {
			return vk
		}
	}
	return 0
}

func (b *Bot) sleep(d time.Duration) {
	end := time.Now().Add(d)
	for {
		b.check()
		left := time.Until(end)
		if left <= 0 {
			return
		}
		time.Sleep(min(left, 15*time.Millisecond))
	}
}
func (b *Bot) ms(n int) { b.sleep(time.Duration(n) * time.Millisecond) }

// focus makes sure keys can only ever go to Roblox.
func (b *Bot) focus() {
	if b.hwnd == 0 {
		b.lost("Roblox is not open")
	}
	if foreground() == b.hwnd {
		return
	}
	// Another window came up. Go back to the game and pick up the same keys.
	var keys []string
	for k := range b.held {
		keys = append(keys, k)
	}
	mouse := b.mouse
	b.releaseAll()
	for try := 0; !activate(b.hwnd); try++ {
		if try == 20 {
			b.lost("could not bring Roblox to the front")
		}
		b.ms(250)
	}
	b.ms(120)
	for _, k := range keys {
		rawKey(k, true)
		b.held[k] = true
	}
	if mouse {
		b.park()
		rawMouse(2)
		b.mouse = true
	}
	b.lastSent = tick()
}

func (b *Bot) down(k string) {
	b.check()
	b.focus()
	rawKey(k, true)
	b.lastSent = tick()
	b.held[k] = true
}
func (b *Bot) up(k string) {
	rawKey(k, false)
	b.lastSent = tick()
	delete(b.held, k)
}
func (b *Bot) tap(k string) { b.press(k, 50); b.ms(50) }
func (b *Bot) press(k string, hold int) {
	b.down(k)
	b.ms(hold)
	b.up(k)
}
func (b *Bot) taps(k string, n int) {
	for ; n > 0; n-- {
		b.tap(k)
	}
}
func (b *Bot) releaseAll() {
	for k := range b.held {
		b.up(k)
	}
	if b.mouse {
		rawMouse(4)
		b.lastSent = tick()
		b.mouse = false
	}
}
func (b *Bot) tool(on bool) {
	if on == b.mouse {
		return
	}
	if on {
		b.focus()
		b.park()
		rawMouse(2)
	} else {
		rawMouse(4)
	}
	b.lastSent = tick()
	b.mouse = on
}

func (b *Bot) moveTo(x, y int) { // window coordinates
	wx, wy, _, _ := clientRect(b.hwnd)
	call(user32, "SetCursorPos", uintptr(wx+x), uintptr(wy+y))
	b.curX, b.curY, b.curAt, b.curSet = wx+x, wy+y, time.Now(), true
	b.lastSent = tick()
}
func (b *Bot) park() { b.moveTo(350, b.off+100) } // a spot with no buttons
func (b *Bot) click(x, y int) {
	b.focus()
	b.moveTo(x, y)
	b.ms(80)
	rawMouse(2)
	b.ms(40)
	rawMouse(4)
	b.lastSent = tick()
	b.ms(80)
	b.park()
}

// goTiles waits until the held keys have carried us this many tiles, adding up
// real speed as buffs come and go.
func (b *Bot) goTiles(tiles float64) { b.goUntil(tiles, nil) }

func (b *Bot) goUntil(tiles float64, seen func() bool) bool {
	target := tiles * 4
	v := b.speedNow()
	last := time.Now()
	read, dist := last, 0.0
	for dist < target {
		b.check()
		if foreground() != b.hwnd {
			b.focus()
			last = time.Now() // we stood still meanwhile
			read = last
			continue
		}
		if seen != nil && seen() {
			return true
		}
		left := (target - dist) / v
		if left > 0.06 {
			time.Sleep(20 * time.Millisecond)
		} else {
			time.Sleep(time.Millisecond)
		}
		nv := v
		if left > 0.06 && time.Since(read) > 45*time.Millisecond { // 20 looks a second is plenty
			nv = b.speedNow()
			read = time.Now()
		}
		now := time.Now()
		dt := now.Sub(last).Seconds()
		if dt > 1.5 {
			b.lost("the PC froze for %.1fs while walking", dt)
		}
		dist += (v + nv) / 2 * dt
		v, last = nv, now
	}
	return false
}

func (b *Bot) speedNow() float64 {
	x, y, w, _ := clientRect(b.hwnd)
	if w == 0 {
		b.lost("Roblox closed")
	}
	strip, _ := grab(x, y+b.off+48, w, 30)
	v, why := b.speed.now(strip)
	b.setSpeed(v, why)
	return v
}

func (b *Bot) walk(tiles float64, dirs string) {
	ks := strings.Split(dirs, "+")
	for _, k := range ks {
		b.down(k)
	}
	b.goTiles(tiles)
	for _, k := range ks {
		b.up(k)
	}
}

type step struct {
	op, arg string
	n       float64
}

func parseRoute(txt string) ([]step, error) {
	var out []step
	for i, l := range strings.Split(strings.ReplaceAll(txt, "\r", ""), "\n") {
		l, _, _ = strings.Cut(l, "#")
		f := strings.Fields(strings.ToLower(l))
		if len(f) == 0 {
			continue
		}
		s := step{op: f[0]}
		num := func(t string) bool {
			v, e := strconv.ParseFloat(t, 64)
			s.n = v
			return e == nil && v >= 0 && v < 60000
		}
		ok := false
		switch s.op {
		case "ramp", "cannon", "jump":
			ok = len(f) == 1
		case "walk":
			if ok = len(f) == 3 && num(f[1]); ok {
				s.arg = f[2]
				for _, k := range strings.Split(s.arg, "+") {
					ok = ok && strings.Contains("|w|a|s|d|", "|"+k+"|")
				}
			}
		case "go", "wait":
			ok = len(f) == 2 && num(f[1])
		case "turn":
			ok = len(f) == 3 && (f[1] == "left" || f[1] == "right") && num(f[2])
			if ok {
				s.arg = f[1]
			}
		case "down", "up", "tap":
			if ok = len(f) == 2; ok {
				_, ok = scan[f[1]]
				s.arg = f[1]
			}
		}
		if !ok {
			return nil, fmt.Errorf("line %d: %q", i+1, strings.TrimSpace(l))
		}
		out = append(out, s)
	}
	return out, nil
}

func (b *Bot) run(route []step) {
	for _, s := range route {
		switch s.op {
		case "ramp":
			b.toRamp()
		case "cannon":
			for try := 1; !b.toCannon(); try++ { // start over from the hive, same as a player would
				if try == 3 {
					b.lost("couldn't find the red cannon in 3 tries")
				}
				b.releaseAll()
				b.say("Missed the red cannon", "Going back to the hive for another run at it")
				b.goHome()
				b.toRamp()
			}
		case "walk":
			b.walk(s.n, s.arg)
		case "go":
			b.goTiles(s.n)
		case "wait":
			b.sleep(time.Duration(s.n * float64(time.Millisecond)))
		case "turn":
			b.taps(s.arg, int(s.n))
		case "down":
			b.down(s.arg)
		case "up":
			b.up(s.arg)
		case "tap":
			b.press(s.arg, 60)
			b.ms(60)
		case "jump":
			b.press("space", 100)
		}
	}
	b.releaseAll()
}
