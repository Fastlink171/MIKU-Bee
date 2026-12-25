package main

import (
	"fmt"
	"math"
)

// Everything here works from a straight-down view, where nothing blocks the
// plots. The sizes were measured in the real game and grow with the window.
const (
	discSize  = 103.0 / 1009 // radius of the white circle on a plot
	tileSize  = 44.7 / 1009  // one tile
	plotApart = 9.2          // tiles between two plots
)

// Spot is a hive plot seen from above. Toward says how much hive there is in
// each of 8 directions around it, starting at the top and going clockwise.
type Spot struct {
	X, Y   int
	score  float64
	Toward [8]float64
}

// plots finds the hive plots in a picture of the whole window taken from above:
// a white circle with a yellow rim.
func (m *Img) plots() (out []Spot) {
	if m == nil {
		return
	}
	r := discSize * float64(m.H)
	const panel = 330 // the quest list and buttons on the left
	on := func(x, y float64) bool { return x >= panel && y >= 0 && int(x) < m.W && int(y) < m.H }
	white := func(x, y float64) bool {
		if !on(x, y) {
			return false
		}
		r, g, b := m.at(int(x), int(y))
		return r >= 225 && g >= 225 && b >= 200
	}
	yellow := func(x, y float64) bool {
		if !on(x, y) {
			return false
		}
		r, g, b := m.at(int(x), int(y))
		return r >= 170 && r >= g && g*100 >= r*68 && b*100 <= r*62
	}
	hive := func(x, y float64) bool {
		r, g, b := m.at(int(x), int(y))
		return r >= 70 && g*100 >= r*50 && g*100 <= r*97 && b*100 <= r*40
	}
	var circle [32][2]float64
	for i := range circle {
		s, c := math.Sincos(float64(i) * math.Pi / 16)
		circle[i] = [2]float64{c * r, s * r}
	}
	share := func(x, y float64, is func(x, y float64) bool, rings ...float64) float64 {
		n := 0
		for _, q := range rings {
			for _, c := range circle {
				if is(x+c[0]*q, y+c[1]*q) {
					n++
				}
			}
		}
		return float64(n) / float64(len(rings)*len(circle))
	}
	var all []Spot
	for y := 60; y < m.H-40; y += 12 {
		for x := panel + 10; x < m.W-60; x += 12 {
			fx, fy := float64(x), float64(y)
			w := share(fx, fy, white, .35, .6, .85) // bees can cover a good part of it
			if w < .3 {
				continue
			}
			if rim := share(fx, fy, yellow, 1.12, 1.22); rim >= .45 {
				all = append(all, Spot{X: x, Y: y, score: w + rim})
			}
		}
	}
	for len(all) > 0 { // best one first, then drop everything that overlaps it
		best := all[0]
		for _, s := range all {
			if s.score > best.score {
				best = s
			}
		}
		// several spots can tie, the middle of them is the real center
		sx, sy, n := 0, 0, 0
		rest := all[:0:0]
		for _, s := range all {
			if math.Hypot(float64(s.X-best.X), float64(s.Y-best.Y)) > 2.2*r {
				rest = append(rest, s)
			} else if s.score >= best.score-.08 {
				sx, sy, n = sx+s.X, sy+s.Y, n+1
			}
		}
		all = rest
		best.X, best.Y = sx/n, sy/n
		out = append(out, best)
	}
	// Bees crowd our own plot and can hide most of it. Plots are evenly spaced,
	// so look harder right where the next one has to be.
	apart := plotApart * tileSize * float64(m.H)
	for i := 0; i < len(out) && len(out) < 8; i++ {
		for d := 0; d < 8; d++ {
			sin, cos := math.Sincos(float64(d) * math.Pi / 4)
			ex, ey := float64(out[i].X)+apart*cos, float64(out[i].Y)+apart*sin
			var best Spot
			for dy := -36.0; dy <= 36; dy += 6 {
				for dx := -36.0; dx <= 36; dx += 6 {
					w, rim := share(ex+dx, ey+dy, white, .35, .6, .85), share(ex+dx, ey+dy, yellow, 1.12, 1.22)
					if w >= .15 && rim >= .25 && w+rim >= .55 && w+rim > best.score {
						best = Spot{X: int(ex + dx), Y: int(ey + dy), score: w + rim}
					}
				}
			}
			known := best.score == 0
			for _, s := range out {
				known = known || math.Hypot(float64(s.X-best.X), float64(s.Y-best.Y)) < 2.2*r
			}
			if !known {
				out = append(out, best)
			}
		}
	}
	for i := range out {
		best := &out[i]
		for d := range best.Toward {
			sin, cos := math.Sincos(float64(d)*math.Pi/4 - math.Pi/2)
			seen, yes, asked := 0, 0, 0
			for f := 2.2; f < 3.6; f += .1 {
				for s := -.8; s < .81; s += .2 {
					x, y := float64(best.X)+r*(f*cos-s*sin), float64(best.Y)+r*(f*sin+s*cos)
					asked++
					if on(x, y) {
						seen++
						if hive(x, y) {
							yes++
						}
					}
				}
			}
			best.Toward[d] = -1 // off the screen
			if seen*10 > asked*3 {
				best.Toward[d] = float64(yes) / float64(seen)
			}
		}
	}
	return
}

// hiveSide works out which way the hives are, 0 to 7 clockwise from the top,
// or -1 when the picture doesn't clearly show it.
func hiveSide(spots []Spot) int {
	best, second, side := 0.0, 0.0, -1
	for d := 0; d < 8; d++ {
		sum, n := 0.0, 0
		for _, s := range spots {
			if s.Toward[d] >= 0 {
				sum += s.Toward[d]
				n++
			}
		}
		if n == 0 {
			continue
		}
		if v := sum / float64(n); v > best {
			best, second, side = v, best, d
		} else if v > second {
			second = v
		}
	}
	if best < .5 || best-second < .08 {
		return -1
	}
	return side
}

// myPlot picks our plot once the hives are at the top. Plot 1 is the last one
// on the right, next to the ramp. It returns how far to walk, in tiles right
// and down. ok is false when the end of the row isn't in the picture yet.
func myPlot(spots []Spot, w, h, slot int) (right, down float64, ok bool) {
	if len(spots) == 0 {
		return
	}
	tile := tileSize * float64(h)
	last := spots[0]
	for _, s := range spots {
		if s.X > last.X {
			last = s
		}
	}
	ok = float64(last.X)+plotApart*tile+discSize*float64(h) < float64(w) // the next one would have shown
	right = (float64(last.X)-float64(w)/2)/tile - plotApart*float64(slot-1)
	down = (float64(last.Y) - float64(h)*.511) / tile
	return
}

func (b *Bot) fast(k string, n int) {
	for ; n > 0; n-- {
		b.press(k, 35)
		b.ms(35)
	}
}

// walkHome is used when we've just been started. It looks straight down, finds
// the hive plots, and walks to the middle of ours, checking after every move.
// It gives up (false) without walking off when it can't see them, and then the
// normal reset takes over.
func (b *Bot) walkHome() bool {
	b.focus()
	b.clearPopups()
	b.park()
	b.unlock()
	if b.fresh {
		b.say("Looking for my hive", "")
	}
	w, h := b.size()
	b.fast("i", 15)
	b.fast("o", 11)
	b.fast("up", 14)
	b.tap("right") // the first turn also straightens out a camera you moved by hand
	b.ms(500)
	defer b.fast("down", 4) // back to a normal view
	look := func() []Spot { return b.view(0, 0, w, h).plots() }

	side := -1
	for try := 0; try < 4; try++ {
		s := look()
		if side = hiveSide(s); side >= 0 {
			break
		}
		if len(s) == 0 && try == 1 {
			break // no plots around here
		}
		b.fast("right", 2) // a quarter turn shows more to that side
		b.ms(450)
	}
	if side < 0 {
		if b.fresh {
			b.say("I'm not near my hive", "Resetting to get there")
		}
		return false
	}
	b.fast("right", side) // now the hives are at the top
	b.ms(450)

	var right, down float64 // how far our plot is, in tiles
	locked := false         // once we know which plot is ours we keep track of it
	was, stuck, ahead := 1e9, 0, 0
	for move := 0; move < 14; move++ {
		s := look()
		if d := hiveSide(s); d > 0 {
			break // not what we expected, don't walk blind
		}
		if len(s) == 0 { // the hives are ahead but out of the picture, get closer
			if ahead++; ahead > 4 || locked {
				break
			}
			b.walk(5, "w")
			b.ms(350)
			continue
		}
		if !locked && b.hivePrompt() { // standing on it already, so it's the nearest one
			right, down = 0, 0
			locked = nearest(s, w, h, &right, &down, 5)
		} else if locked {
			nearest(s, w, h, &right, &down, 4)
		}
		if !locked {
			if right, down, locked = myPlot(s, w, h, b.cfg().HiveSlot); !locked { // follow the row to its end
				b.walk(6, "d")
				b.ms(350)
				continue
			}
		}
		far := math.Hypot(right, down)
		if far < .45 {
			if !b.hivePrompt() {
				b.say("This plot isn't mine", fmt.Sprintf("Check the hive slot in Settings, it's set to %d", b.cfg().HiveSlot))
				return false
			}
			b.say("In position", "In the middle of my hive")
			return true
		}
		if far > was*.8 {
			if stuck++; stuck == 2 {
				break // something is in the way
			}
		}
		was = far
		right -= b.step(right, "d", "a")
		down -= b.step(down, "s", "w")
		b.ms(350)
	}
	b.say("Couldn't get to my hive", "Resetting instead")
	return false
}

// nearest corrects where we think our plot is with the closest plot we can see.
func nearest(spots []Spot, w, h int, right, down *float64, within float64) bool {
	tile := tileSize * float64(h)
	best, r, d := within, 0.0, 0.0
	for _, s := range spots {
		x, y := (float64(s.X)-float64(w)/2)/tile, (float64(s.Y)-float64(h)*.511)/tile
		if far := math.Hypot(x-*right, y-*down); far < best {
			best, r, d = far, x, y
		}
	}
	if best < within {
		*right, *down = r, d
		return true
	}
	return false
}

// step walks a little one way or the other and says how far it went. Long ones
// are split up so we look again in between.
func (b *Bot) step(tiles float64, plus, minus string) float64 {
	k := plus
	if tiles < 0 {
		k = minus
	}
	d := math.Min(math.Abs(tiles), 10)
	if d <= .2 {
		return 0
	}
	b.walk(d, k)
	b.ms(60)
	return math.Copysign(d, tiles)
}

// unlock turns Shift Lock off. With it on, the mouse swings the camera and
// every direction after that is wrong. The icon at the bottom left is blue then.
func (b *Bot) unlock() {
	_, h := b.size()
	if b.view(5, h-54, 50, 50).shiftLocked() {
		b.tap("shift")
		b.ms(200)
	}
}

func (m *Img) shiftLocked() bool {
	n := 0
	for y := 0; m != nil && y < m.H; y++ {
		for x := 0; x < m.W; x++ {
			if r, g, b := m.at(x, y); r <= 60 && g >= 135 && g <= 190 && b >= 220 {
				n++
			}
		}
	}
	return n >= 30
}

// redNear is how much of the view is the bright red of the cannon.
func (m *Img) redNear() float64 {
	if m == nil {
		return 0
	}
	n, all := 0, 0
	for y := 0; y < m.H; y += 4 {
		for x := 0; x < m.W; x += 4 {
			all++
			if r, g, b := m.at(x, y); r >= 110 && g*100 <= r*42 && b*100 <= r*42 {
				n++
			}
		}
	}
	return float64(n) / float64(max(all, 1))
}
