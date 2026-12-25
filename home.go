package main

import (
	"fmt"
	"sort"
	"time"
)

// walkHome is used when we've just been started. If we're on our hive pad, or
// anywhere along the hives, it walks into place instead of resetting. It gives
// up (false) when we're somewhere else, and then the normal reset takes over.
func (b *Bot) walkHome() bool {
	b.focus()
	b.clearPopups()
	b.park()
	on := b.hivePrompt()
	if on {
		b.say("Already at the hive", "Lining myself up in the middle")
	}
	tries := b.headings(on)
	if len(tries) == 0 {
		return false // no hives in sight
	}
	if !on {
		b.say("Near the hives", "Walking to mine instead of resetting")
	}
	facing := 0
	face := func(to int) {
		b.taps("right", (to-facing+8)%8)
		facing = to
		b.ms(150)
	}
	best, least := 0, 2.0
	for n, to := range tries {
		face(to)
		if on {
			// Push forward, then come back 4. If the hive stopped us we're standing
			// on the pad again and the message shows. If not, this was the wrong
			// way, so undo the rest of the step.
			b.walk(6, "w")
			s, more := b.slip(), 2+.45*b.speedNow()/4
			b.walk(4, "s")
			b.ms(150)
			if !b.hivePrompt() {
				b.walk(more, "s")
				b.ms(150)
				if !b.hivePrompt() {
					break // not where we thought, don't wander
				}
				continue
			}
			if s < least {
				best, least = to, s
			}
			if s < .02 {
				break // dead still against the hive, that's the one
			}
			continue
		}
		if n == 0 {
			b.walk(14, "w") // up against the hives
		} else {
			b.walk(5, "w")
		}
		if s := b.slip(); s < least {
			best, least = to, s
		}
	}
	if least > 1 {
		b.say("Couldn't tell which way the hive is", "Resetting instead")
		return false
	}
	face(best)
	b.walk(3, "w")
	b.walk(4, "s")
	b.ms(300)
	near, far := 26.0, 52.0 // the tries above can't have carried us further from our pad
	if !on {
		near, far = 58, 64
	}
	if (b.hivePrompt() || b.slide("a", near) || b.slide("d", far)) && b.center() {
		b.taps("o", 5)
		b.say("In position", "In the middle of my hive")
		return true
	}
	b.say("Couldn't line up at the hive", "Resetting instead")
	return false
}

// slip pushes forward against the hives and measures how much the picture
// moves. Facing them squarely nothing moves; at an angle we slide sideways.
func (b *Bot) slip() float64 {
	w, h := b.size()
	look := func() *Img { return b.view(w/2-w/4, b.off+100, w/2, h/4) }
	b.down("w")
	b.ms(200)
	one := look()
	if one == nil {
		return 1
	}
	before := append([]byte(nil), one.P...) // the next look reuses the same picture
	b.ms(250)
	two := look()
	b.up("w")
	moved, all := 0, 0
	for i := 0; two != nil && i+2 < len(before) && i+2 < len(two.P); i += 4 * 7 {
		all++
		if !near(int(before[i]), int(two.P[i]), 20) || !near(int(before[i+1]), int(two.P[i+1]), 20) || !near(int(before[i+2]), int(two.P[i+2]), 20) {
			moved++
		}
	}
	return float64(moved) / float64(max(all, 1))
}

// slide walks sideways until the hive message shows up.
func (b *Bot) slide(dir string, far float64) bool {
	b.down(dir)
	got := b.goUntil(far, b.hivePrompt)
	b.up(dir)
	return got
}

// center finds both edges of the pad by watching the hive message appear and
// disappear, then stands halfway. After that it goes forward to the hive and
// steps back, so it always starts from the very same spot.
func (b *Bot) center() bool {
	edge := func(dir string) float64 { // how far until the message goes away
		v, t := 0.0, time.Now()
		b.down(dir)
		b.goUntil(14, func() bool { return !b.hivePrompt() })
		b.up(dir)
		v = time.Since(t).Seconds() * b.speedNow() / 4
		return v
	}
	if edge("a") >= 13.5 {
		return false // it never went away, so this isn't a hive pad
	}
	if !b.slide("d", 4) {
		return false
	}
	wide := edge("d")
	if wide >= 13.5 {
		return false
	}
	b.walk(wide/2, "a")
	b.walk(6, "w")
	b.walk(4, "s")
	b.ms(300)
	return b.hivePrompt()
}

// headings looks around once and lists the directions that could be facing the
// hives, best first, as taps to the right from here. The camera keys snap to
// eighths of a turn, which also straightens out a camera you moved by hand.
func (b *Bot) headings(on bool) (out []int) {
	w, h := b.size()
	var gold [8]float64
	b.tap("right") // snap
	for i := 0; i < 8; i++ {
		b.ms(260)
		gold[i] = b.view(w/2-w/7, b.off+100, 2*w/7, h/4).gold()
		out = append(out, i)
		b.tap("right")
	}
	sort.SliceStable(out, func(i, j int) bool { return gold[out[i]] > gold[out[j]] })
	b.sawGold = fmt.Sprintf("%.0f%% gold", gold[out[0]]*100)
	if on {
		return // each try is one short step and back, so check them all if needed
	}
	need := .30
	for n, i := range out {
		if gold[i] < need || n == 3 {
			return out[:n]
		}
	}
	return
}
