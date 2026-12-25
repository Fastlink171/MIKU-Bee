package main

import (
	"fmt"
	"time"
)

const (
	inField = iota
	inHoney
	inTravel
	inOther
)

type Sample struct {
	At    time.Time
	Honey int64
}

// Tally is everything counted since you pressed Start.
type Tally struct {
	Honey, First, Balloon int64
	Spent                 [4]time.Duration // time per phase
	Samples               []Sample
	Drops                 int // disconnects
	Quests, Harvests      int
	Nectar                [5]int
	doing                 int
	since, read           time.Time
	maybe                 int64
}

func (b *Bot) phase(p int) {
	b.mu.Lock()
	t := &b.Tally
	t.Spent[t.doing] += time.Since(t.since)
	t.doing, t.since = p, time.Now()
	b.mu.Unlock()
}

func (b *Bot) honeyNow() int64 { b.mu.Lock(); defer b.mu.Unlock(); return b.Tally.Honey }

// watch reads the numbers the dashboard shows. It's cheap, but no need to do it
// more than every few seconds.
func (b *Bot) watch() {
	if time.Since(b.Tally.read) < 3*time.Second {
		return
	}
	w, _ := b.size()
	h := b.view(w/2-240, b.off+3, 218, 29).honey()
	nec := b.view(0, b.off+30, 860, 120).nectar()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Tally.read = time.Now()
	b.Tally.Nectar = nec
	b.Tally.saw(h, time.Now())
}

// saw takes one reading. A big jump has to be seen twice before it counts, so
// one misread digit can't ruin the numbers.
func (t *Tally) saw(h int64, now time.Time) {
	if h < 0 {
		return
	}
	close := func(a, b int64) bool { return b > 0 && a >= b-b/20 && a <= b+b/5 }
	if t.Honey > 0 && !close(h, t.Honey) && !close(h, t.maybe) {
		t.maybe = h
		return
	}
	if t.First == 0 || h < t.Honey-t.Honey/20 { // first look, or you spent some
		t.First += h - t.Honey
	}
	t.Honey, t.maybe = h, 0
	if n := len(t.Samples); n == 0 || now.Sub(t.Samples[n-1].At) >= time.Minute {
		t.Samples = append(t.Samples, Sample{now, h - t.First})
		if len(t.Samples) > 24*60 {
			t.Samples = t.Samples[1:]
		}
	}
}

func (t Tally) perHour(started, now time.Time) float64 {
	e := now.Sub(started).Hours()
	if e < 1.0/60 || t.First == 0 {
		return 0
	}
	return float64(t.Honey-t.First) / e
}

// rates turns the samples into honey per hour, at most n points.
func (t Tally) rates(n int) (out []float64) {
	s := t.Samples
	step := max(1, (len(s)+n-1)/n)
	for i := step; i < len(s); i += step {
		h := s[i].At.Sub(s[i-step].At).Hours()
		out = append(out, max(0, float64(s[i].Honey-s[i-step].Honey)/h))
	}
	return
}

func short(v float64) string {
	neg := ""
	if v < 0 {
		neg, v = "-", -v
	}
	for _, u := range []struct {
		n float64
		s string
	}{{1e15, "Qd"}, {1e12, "T"}, {1e9, "B"}, {1e6, "M"}, {1e3, "K"}} {
		if v >= u.n {
			return fmt.Sprintf("%s%.2f%s", neg, v/u.n, u.s)
		}
	}
	return fmt.Sprintf("%s%.0f", neg, v)
}
