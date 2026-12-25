package main

import (
	"image/png"
	"math"
	"os"
	"testing"
	"time"
)

func blank(w, h, c int) *Img {
	m := &Img{w, h, make([]byte, w*h*4)}
	for i := 0; i < len(m.P); i += 4 {
		m.P[i], m.P[i+1], m.P[i+2] = byte(c), byte(c>>8), byte(c>>16)
	}
	return m
}
func (m *Img) set(x, y, r, g, b int) {
	i := (y*m.W + x) * 4
	m.P[i], m.P[i+1], m.P[i+2] = byte(b), byte(g), byte(r)
}
func (m *Img) stamp(n string, x, y int) {
	for _, p := range tmpl[n].px {
		m.set(x+p.x, y+p.y, p.r, p.g, p.b)
	}
}

func TestHUDPosition(t *testing.T) {
	for _, off := range []int{2, 22, 36} {
		for _, c := range bagCurve {
			m := blank(90, 100, 0x3f7a35)
			for y := off - 1; y < off+36; y++ {
				for x := 0; x < 90; x++ {
					m.set(x, y, 222, 221, 220)
				}
			}
			if _, ok := m.hudOffset(); ok {
				t.Fatal("a plain light panel must not count")
			}
			for y := off + 3; y < off+32; y++ {
				for x := 39; x < 90; x++ {
					m.set(x, y, min(c.r+12, 255), max(c.g-15, 0), c.b)
				}
			}
			if o, ok := m.hudOffset(); !ok || o != off {
				t.Fatalf("offset %d, bag %d%%: got %d %v", off, c.pct, o, ok)
			}
		}
	}
}

// Runs against real game screenshots when they are around (they stay private).
func TestRealScreens(t *testing.T) {
	f, err := os.Open("testdata/field.png")
	if err != nil {
		t.Skip("no screenshot here")
	}
	src, _ := png.Decode(f)
	f.Close()
	full := fromGo(src)
	cut := func(x, y, w, h int) *Img {
		m := blank(w, h, 0)
		for yy := 0; yy < h; yy++ {
			copy(m.P[yy*w*4:(yy+1)*w*4], full.P[((y+yy)*full.W+x)*4:])
		}
		return m
	}
	off, ok := cut(full.W/2+20, 0, 90, 100).hudOffset()
	if !ok || off != 22 {
		t.Fatal("bar", off, ok)
	}
	if v := bagPercent(cut(full.W/2+62, off+6, 1, 1).at(0, 0)); v < 26 || v > 31 {
		t.Error("bag should be 28%, read", v)
	}
	for i, want := range []int{0, 0, -1, 6, 0, 3} { // x29 and x84 are too big to be haste
		if want < 0 {
			continue
		}
		if got := cut(0, 78, 228, 18).stack(i*38, 0, i*38+38, 18); got != want {
			t.Errorf("icon %d: read %d, want %d", i, got, want)
		}
	}
	v, why := Speed{Base: 20}.now(cut(0, off+48, full.W, 30))
	t.Logf("speed x%.2f %s", v/20, why)
	if v != 26 {
		t.Error("haste x3 should give 26, got", v, why)
	}
}

func TestBag(t *testing.T) {
	for _, c := range bagCurve {
		if v := bagPercent(c.r, c.g, c.b); math.Abs(v-float64(c.pct)) > 1.5 {
			t.Errorf("%d%% read as %.1f", c.pct, v)
		}
	}
	for _, c := range [][3]int{{0, 0, 0}, {255, 255, 255}, {0x12, 0x15, 0x17}, {60, 60, 200}, {222, 221, 220}} {
		if v := bagPercent(c[0], c[1], c[2]); v != -1 {
			t.Errorf("%v should be unreadable, got %.1f", c, v)
		}
	}
}
func TestSpeedSetting(t *testing.T) {
	for in, want := range map[float64]float64{16: 16, 28: 28, 30.8: 28, 32.2: 28, 35.42: 28, 25.3: 20} {
		if s := newSpeed(in); s.Base != want && s.Base*1.1 != in {
			t.Errorf("%v -> %+v", in, s)
		} else if v, _ := s.now(nil); math.Abs(v-in) > 0.01 {
			t.Errorf("%v comes back as %v", in, v)
		}
	}
}
func TestPromptsDontMixUp(t *testing.T) {
	names := []string{"makehoney", "collectpollen", "redcannon", "claimhive", "colhey"}
	for _, a := range names {
		m := blank(400, 125, 0x3f7a35)
		m.stamp(a, 150, 40)
		for _, b := range names {
			if got := m.has(b, 5); got != (a == b) {
				t.Errorf("%s on screen, looking for %s: %v", a, b, got)
			}
		}
	}
}
func TestRoutesAllParse(t *testing.T) {
	es, _ := assets.ReadDir("assets/routes")
	for _, e := range es {
		raw, _ := assets.ReadFile("assets/routes/" + e.Name())
		if r, err := parseRoute(string(raw)); err != nil || len(r) < 3 {
			t.Error(e.Name(), len(r), err)
		}
	}
	for _, f := range fieldList {
		if _, err := assets.ReadFile("assets/routes/" + f.Key + ".walk.txt"); err != nil {
			t.Error(err)
		}
	}
	if len(es) < 30 {
		t.Error("routes missing", len(es))
	}
	for _, bad := range []string{"walk x w", "walk 3 q", "fly 3", "turn up 2", "tap f4", "walk -3 w"} {
		if _, err := parseRoute(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
}
func TestLearning(t *testing.T) {
	m, now := newMemory(), time.Now()
	c := Config{Learn: true, Cannon: true, Fields: map[string]bool{"sunflower": true, "mushroom": true, "clover": true}}
	n := map[string]int{}
	for i := 0; i < 120; i++ {
		k, _ := m.choose(c, now)
		n[k]++
		if k == "clover" {
			m.failed(k, true, true, now)
		} else {
			m.worked(k, map[string]float64{"sunflower": 40, "mushroom": 90}[k], 10)
		}
		now = now.Add(5 * time.Minute)
	}
	t.Log(n)
	if n["mushroom"] < 60 || n["sunflower"] < 2 || n["clover"] > 45 {
		t.Error("learned badly", n)
	}
	f := newMemory()
	for i := 1; i <= 4; i++ {
		f.failed("clover", true, true, now)
		if f.field("clover").Walk != (i == 4) {
			t.Error("the cannon should only be given up after four misses, got", i)
		}
	}
	if !defaultConfig().Cannon {
		t.Error("the cannon should be on by default")
	}
}
func TestLinks(t *testing.T) {
	if joinLink("https://www.roblox.com/games/1537690962/x?privateServerLinkCode=123abc") != "roblox://placeID=1537690962&linkcode=123abc" ||
		joinLink("") != "roblox://placeID=1537690962" ||
		joinLink("https://www.roblox.com/share?code=ab12&type=Server") != "roblox://navigation/share_links?code=ab12&type=Server" {
		t.Error("bad link")
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.2.1", "0.2.0", true}, {"0.10.0", "0.9.9", true}, {"0.2.0", "0.2.0", false}, {"0.1.9", "0.2.0", false}, {"", "0.2.0", false}, {"junk", "0.2.0", false}} {
		if newer(c.a, c.b) != c.want {
			t.Error(c)
		}
	}
	for _, f := range []string{"../x.exe", "MIKU-Bee-1.2.3.exe/../a", "http://evil/MIKU-Bee-1.2.3.exe", "MIKU-Bee-1.2.exe"} {
		if safeFile.MatchString(f) {
			t.Error("accepted", f)
		}
	}
}

func shotFile(t *testing.T, name string) func(x, y, w, h int) *Img {
	f, err := os.Open("testdata/" + name + ".png")
	if err != nil {
		t.Skip("no screenshot here")
	}
	src, _ := png.Decode(f)
	f.Close()
	full := fromGo(src)
	return func(x, y, w, h int) *Img {
		m := blank(w, h, 0)
		for yy := 0; yy < h; yy++ {
			copy(m.P[yy*w*4:(yy+1)*w*4], full.P[((y+yy)*full.W+x)*4:])
		}
		return m
	}
}

func TestNoFalsePrompt(t *testing.T) {
	cut := shotFile(t, "field")
	m := cut(760, 22, 400, 125)
	if m.eButton() || m.blueBox() || m.has("redcannon", 2) || m.has("makehoney", 2) {
		t.Error("saw a prompt that isn't there")
	}
	t.Logf("gold in the field %.2f", cut(960-274, 122, 548, 252).gold())
}

func TestAtHive(t *testing.T) {
	for _, n := range []string{"hive1", "hive2"} {
		cut := shotFile(t, n)
		off, ok := cut(980, 0, 90, 100).hudOffset()
		if !ok || off != 22 {
			t.Fatal(n, "bar", off, ok)
		}
		if v := bagPercent(cut(1022, off+6, 1, 1).at(0, 0)); v != 0 {
			t.Error(n, "empty bag read as", v)
		}
		if !cut(760, off, 400, 125).blueBox() {
			t.Error(n, "missed the hive message")
		}
		v, why := Speed{Base: 20}.now(cut(0, off+48, 1920, 30))
		t.Logf("%s: speed %.1f%s, gold %.2f", n, v, why, cut(960-274, off+100, 548, 252).gold())
	}
}

func TestHoney(t *testing.T) {
	for n, want := range map[string]int64{"field": 6940038364, "hive1": 6946466736, "hive2": 6946466736} {
		cut := shotFile(t, n)
		if v := cut(960-240, 25, 218, 29).honey(); v != want {
			t.Errorf("%s: read %d, want %d", n, v, want)
		}
		t.Log(n, "nectar", cut(0, 52, 860, 120).nectar())
		l, r := cut(960-548, 122, 548, 252).gold(), cut(960, 122, 548, 252).gold()
		t.Logf("%s gold left %.2f right %.2f", n, l, r)
	}
}

func TestTally(t *testing.T) {
	var y Tally
	t0 := time.Now()
	for i := 0; i <= 120; i++ {
		h := int64(1_000_000_000 + i*10_000_000)
		if i == 50 {
			h = 91_000_000_000 // a misread
		}
		if i == 70 {
			h = -1
		}
		y.saw(h, t0.Add(time.Duration(i)*time.Minute))
	}
	if r := y.perHour(t0, t0.Add(2*time.Hour)); math.Abs(r-600e6) > 1e6 {
		t.Error("per hour", r)
	}
	if len(y.rates(40)) < 20 || short(6940038364) != "6.94B" {
		t.Error(len(y.rates(40)), short(6940038364))
	}
	y.saw(500_000_000, t0) // spent honey: has to be seen twice, and isn't a loss
	y.saw(500_000_000, t0)
	if got := y.Honey - y.First; got != 1_200_000_000 {
		t.Error("spending counted against you", got)
	}
}

// Real pictures from the game, looking straight down with the camera turned.
func TestPlotsFromAbove(t *testing.T) {
	for name, side := range map[string]int{"h0": 0, "h1": 7, "h4": 4, "h5": 3, "h6": 2, "h7": 1, "left": 0, "right": 0, "far": -1, "back": 0} {
		f, err := os.Open("testdata/top/" + name + ".png")
		if err != nil {
			t.Skip("private pictures not here")
		}
		p, _ := png.Decode(f)
		f.Close()
		m := fromGo(p)
		s := m.plots()
		got := hiveSide(s)
		r, d, ok := myPlot(s, m.W, m.H, 1)
		t.Logf("%-5s %d plots, hive side %d, walk %.1f right %.1f down, sure=%v", name, len(s), got, r, d, ok)
		mine := math.Inf(1) // ours has to be found every time, it's the one under or near the player
		for _, q := range s {
			mine = math.Min(mine, math.Hypot(float64(q.X-m.W/2), float64(q.Y-m.H/2))/(tileSize*float64(m.H)))
		}
		if name[0] == 'h' && mine > 1.5 {
			t.Errorf("%s: missed our own plot, nearest is %.1f tiles off", name, mine)
		}
		if got != side {
			t.Errorf("%s: hive side %d, want %d", name, got, side)
		}
		want := map[string][2]float64{"h0": {.6, .3}, "left": {6.3, .1}, "right": {-4, .6}, "far": {-3.5, -7}, "back": {-1.4, -2.4}}[name]
		if want != [2]float64{} && (!ok || math.Hypot(r-want[0], d-want[1]) > 1) {
			t.Errorf("%s: walk %.1f,%.1f, want about %v", name, r, d, want)
		}
	}
	for _, name := range []string{"field.png", "hive1.png", "hive2.png"} { // normal views aren't mistaken for one from above
		f, err := os.Open("testdata/" + name)
		if err != nil {
			continue
		}
		p, _ := png.Decode(f)
		f.Close()
		t.Log(name, len(fromGo(p).plots()))
	}
}

func pic(t *testing.T, name string) *Img {
	f, err := os.Open("testdata/" + name + ".png")
	if err != nil {
		t.Skip("private pictures not here")
	}
	defer f.Close()
	p, _ := png.Decode(f)
	return fromGo(p)
}
func (m *Img) cut(x, y, w, h int) *Img {
	o := &Img{w, h, make([]byte, w*h*4)}
	for yy := 0; yy < h; yy++ {
		copy(o.P[yy*w*4:(yy+1)*w*4], m.P[((y+yy)*m.W+x)*4:])
	}
	return o
}

// More real pictures: at the cannon, next to Black Bear, Shift Lock on and off.
func TestRealTravel(t *testing.T) {
	for name, want := range map[string]bool{"cannon": true, "ramp": true, "bear": false} {
		m := pic(t, name)
		red := m.cut(340, m.H/5, m.W-340, m.H*3/5).redNear()
		t.Logf("%s: %.0f%% red", name, red*100)
		if (red >= .05) != want {
			t.Errorf("%s: cannon=%v", name, !want)
		}
	}
	for name, want := range map[string]bool{"lockon": true, "lockoff": false, "bear": false, "cannon": false, "field": false, "top/h0": false, "top/h4": false} {
		m := pic(t, name)
		if got := m.cut(5, m.H-54, 50, 50).shiftLocked(); got != want {
			t.Errorf("%s: shift lock %v", name, got)
		}
	}
	for name, want := range map[string]string{"bear": "0714845424", "hive1": "0714036539", "hive2": "0714036539"} {
		m := pic(t, name)
		if got := m.cut(m.W/2+60, 25, 218, 29).pollen(); got != want {
			t.Errorf("%s: pollen reads %q", name, got)
		}
	}
}
