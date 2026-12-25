package main

import (
	"fmt"
	"strings"
	"time"
)

// boosts presses hotbar items you switched on. now is what we're doing: an
// index into boostWhen. Nothing is ever used unless its switch is on.
func (b *Bot) boosts(now int) {
	c := b.cfg()
	for i, s := range c.Slots {
		if !s.On || (s.When != now && s.When != 3) || time.Since(b.mem.Used[i]) < time.Duration(s.Mins)*time.Minute {
			continue
		}
		b.tap(fmt.Sprint(i + 2))
		b.mem.Used[i] = time.Now()
		name := s.Item
		if name == "" {
			name = fmt.Sprintf("hotbar slot %d", i+2)
		}
		b.say("Used "+name, fmt.Sprintf("Next one in %d min", s.Mins))
		b.remember()
		return // one at a time
	}
}

// back says whether we suddenly stand at our hive again, which means we died.
func (b *Bot) back() bool {
	w, h := b.size()
	return b.hivePrompt() && b.view(w/2-w/7, b.off+100, 2*w/7, h/4).gold() >= .25
}

// hunt clears one field of bugs and picks up what they drop.
func (b *Bot) hunt(o Option) {
	names := strings.Join(o.Bugs, " and ")
	b.say("Hunting "+names, o.Why)
	c, t0 := b.cfg(), time.Now()
	found, died := false, false
	done := func() {
		if l := b.mem.hunted(c, o.Key, found, died, time.Since(t0).Minutes(), time.Now()); l != "" {
			b.say("Noted", l)
		}
		b.remember()
	}
	defer func() { // getting lost still counts as a try, so we don't loop on it
		if r := recover(); r != nil {
			if _, lost := r.(lostSig); lost {
				b.mem.hunt(o.Key).Next = time.Now().Add(5 * time.Minute)
				b.mem.hunt(o.Key).Tries++
				b.remember()
			}
			panic(r)
		}
	}()
	b.travel(o.Key, b.mem.field(o.Key))
	b.say("Looking for "+names, "At "+fieldName(o.Key))
	b.tool(true)
	b.phase(inOther)
	defer b.phase(inTravel)
	arrived, last := time.Now(), time.Time{}
	for time.Since(arrived) < 75*time.Second {
		b.ms(200)
		if b.disconnected() {
			b.lost("got disconnected")
		}
		if b.back() {
			died = true
			break
		}
		if len(b.view(0, b.off+60, 1<<15, 1<<15).hurtBars()) > 0 {
			if !found {
				found = true
				b.say("Fighting "+names, "")
			}
			last = time.Now()
			b.boosts(1)
			continue
		}
		if found && time.Since(last) > 4*time.Second {
			break // everything here is dead
		}
		if !found && time.Since(arrived) > 12*time.Second {
			break
		}
	}
	if found && !died {
		b.say("Picking up the loot", "")
		b.sweep()
		b.mu.Lock()
		b.Kills++
		b.mu.Unlock()
	}
	b.tool(false)
	done()
}

// sweep walks tight lanes around where we stand and ends where it began.
func (b *Bot) sweep() {
	b.walk(4.5, "s")
	b.walk(4.5, "a")
	for i := 0; i < 3; i++ {
		b.walk(9, "w")
		b.walk(1.5, "d")
		b.walk(9, "s")
		b.walk(1.5, "d")
	}
	b.walk(4.5, "a")
	b.walk(4.5, "w")
}
