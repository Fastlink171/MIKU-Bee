package main

// The eyes: everything here works on a plain screenshot. Nothing reads or
// touches Roblox's memory.

import (
	"bytes"
	"embed"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"strings"
)

//go:embed assets
var assets embed.FS

// Img is a BGRA picture.
type Img struct {
	W, H int
	P    []byte
}

func (m *Img) at(x, y int) (r, g, b int) {
	i := (y*m.W + x) * 4
	return int(m.P[i+2]), int(m.P[i+1]), int(m.P[i])
}

func fromGo(src image.Image) *Img {
	b := src.Bounds()
	n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(n, n.Bounds(), src, b.Min, draw.Src)
	m := &Img{b.Dx(), b.Dy(), make([]byte, b.Dx()*b.Dy()*4)}
	for i := 0; i < len(n.Pix); i += 4 {
		m.P[i], m.P[i+1], m.P[i+2], m.P[i+3] = n.Pix[i+2], n.Pix[i+1], n.Pix[i], n.Pix[i+3]
	}
	return m
}

func (m *Img) savePNG(path string) error {
	n := image.NewNRGBA(image.Rect(0, 0, m.W, m.H))
	for i := 0; i < len(m.P); i += 4 {
		n.Pix[i], n.Pix[i+1], n.Pix[i+2], n.Pix[i+3] = m.P[i+2], m.P[i+1], m.P[i], 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, n); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// Tmpl is a small reference picture; fully transparent pixels match anything.
type Tmpl struct {
	W, H int
	px   []tpx
}
type tpx struct{ x, y, r, g, b int }

var tmpl = map[string]*Tmpl{}

func init() {
	es, _ := assets.ReadDir("assets/img")
	for _, e := range es {
		raw, _ := assets.ReadFile("assets/img/" + e.Name())
		p, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			panic(e.Name() + ": " + err.Error())
		}
		b := p.Bounds()
		t := &Tmpl{W: b.Dx(), H: b.Dy()}
		for y := 0; y < t.H; y++ {
			for x := 0; x < t.W; x++ {
				c := color.NRGBAModel.Convert(p.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
				if c.A > 0 {
					t.px = append(t.px, tpx{x, y, int(c.R), int(c.G), int(c.B)})
				}
			}
		}
		tmpl[strings.TrimSuffix(e.Name(), ".png")] = t
	}
}

func near(a, b, tol int) bool { d := a - b; return d <= tol && d >= -tol }

func (m *Img) matchAt(t *Tmpl, x, y, tol int) bool {
	for _, p := range t.px {
		i := ((y+p.y)*m.W + x + p.x) * 4
		if !near(int(m.P[i+2]), p.r, tol) || !near(int(m.P[i+1]), p.g, tol) || !near(int(m.P[i]), p.b, tol) {
			return false
		}
	}
	return true
}

// find looks for a template fully inside [x0,x1) x [y0,y1).
func (m *Img) find(name string, x0, y0, x1, y1, tol int) (int, int, bool) {
	t := tmpl[name]
	if m == nil || t == nil {
		return 0, 0, false
	}
	x0, y0 = max(0, x0), max(0, y0)
	x1, y1 = min(x1, m.W), min(y1, m.H)
	for y := y0; y+t.H <= y1; y++ {
		for x := x0; x+t.W <= x1; x++ {
			if m.matchAt(t, x, y, tol) {
				return x, y, true
			}
		}
	}
	return 0, 0, false
}

func (m *Img) has(name string, tol int) bool {
	if m == nil {
		return false
	}
	_, _, ok := m.find(name, 0, 0, m.W, m.H, tol)
	return ok
}

// nearest returns the match closest to (cx,cy).
func (m *Img) nearest(name string, cx, cy, tol int) (int, int, bool) {
	t := tmpl[name]
	if m == nil || t == nil {
		return 0, 0, false
	}
	best, bx, by := math.MaxInt, 0, 0
	for y := 0; y+t.H <= m.H; y++ {
		for x := 0; x+t.W <= m.W; x++ {
			dx, dy := x+t.W/2-cx, y+t.H/2-cy
			if d := dx*dx + dy*dy; d < best && m.matchAt(t, x, y, tol) {
				best, bx, by = d, x+t.W/2, y+t.H/2
			}
		}
	}
	return bx, by, best != math.MaxInt
}

// countBlocks counts positions where a w x h block is one flat color.
func (m *Img) countBlocks(rgb, tol, w, h, limit int) int {
	r, g, b := rgb>>16&255, rgb>>8&255, rgb&255
	col := make([]int, m.W) // consecutive rows whose horizontal run is long enough
	n := 0
	for y := 0; y < m.H; y++ {
		run := 0
		for x := m.W - 1; x >= 0; x-- {
			i := (y*m.W + x) * 4
			if near(int(m.P[i+2]), r, tol) && near(int(m.P[i+1]), g, tol) && near(int(m.P[i]), b, tol) {
				run++
			} else {
				run = 0
			}
			if run >= w {
				col[x]++
				if col[x] >= h {
					if n++; n >= limit {
						return n
					}
				}
			} else {
				col[x] = 0
			}
		}
	}
	return n
}

var hiveColors = []int{0xd28f0c, 0xc08200, 0x916507, 0x845c00, 0xb97e03, 0xaa7400, 0xffb325, 0x694a00, 0xe39d1f, 0xa28645}
var spawnColors = []int{0x937B1F, 0x796615, 0xC1AE55, 0x957A70, 0x988a55, 0xc3bca5}

func (m *Img) seesAny(colors []int, tol, screenW int) bool {
	if m == nil {
		return false
	}
	need := screenW * screenW / 3200
	for _, c := range colors {
		if m.countBlocks(c, tol, 22, 4, need) >= need {
			return true
		}
	}
	return false
}

func (m *Img) allBlack() bool {
	for i := 0; i < len(m.P); i += 4 * 97 {
		if m.P[i] > 3 || m.P[i+1] > 3 || m.P[i+2] > 3 {
			return false
		}
	}
	return true
}

// hudOffset finds the honey/pollen bar in a 60x100 strip starting at the
// middle of the window. ok=false means the game HUD is not on screen.
func (m *Img) hudOffset() (int, bool) {
	t := tmpl["toppollen"]
	best, off := math.MaxInt, 0 // the closest match wins, a loose one can be a few pixels out
	for y := 0; y+t.H <= m.H; y++ {
		for x := 0; x+t.W <= m.W; x++ {
			if !m.matchAt(t, x, y, 20) {
				continue
			}
			flat := true // a plain dark panel would match too, so rule it out
			for yy := y; yy < y+t.H && flat; yy++ {
				for xx := x; xx < x+t.W; xx++ {
					r, g, b := m.at(xx, yy)
					if !near(r, 0x12, 20) || !near(g, 0x15, 20) || !near(b, 0x17, 20) {
						flat = false
						break
					}
				}
			}
			if !flat {
				d := 0
				for _, p := range t.px {
					r, g, b := m.at(x+p.x, y+p.y)
					d += max(r-p.r, p.r-r) + max(g-p.g, p.g-g) + max(b-p.b, p.b-b)
				}
				if d < best {
					best, off = d, y-14
				}
			}
		}
	}
	return off, best != math.MaxInt
}

// The bag bar changes color smoothly from green (empty) to red (full).
var bagCurve = []struct{ pct, r, g, b int }{
	{0, 0x41, 0xFF, 0x80}, {5, 0x42, 0xFE, 0x85}, {10, 0x43, 0xFC, 0x85}, {15, 0x45, 0xF9, 0x84}, {20, 0x47, 0xF5, 0x82},
	{25, 0x4B, 0xF0, 0x80}, {30, 0x4F, 0xEA, 0x7D}, {35, 0x55, 0xE3, 0x7A}, {40, 0x5B, 0xDA, 0x76}, {45, 0x62, 0xD0, 0x72},
	{50, 0x69, 0xC6, 0x6D}, {55, 0x72, 0xBA, 0x68}, {60, 0x7B, 0xAD, 0x62}, {65, 0x85, 0x9E, 0x5C}, {70, 0x90, 0x8F, 0x55},
	{75, 0x9C, 0x7E, 0x4E}, {80, 0xA9, 0x6C, 0x46}, {85, 0xB6, 0x5A, 0x3F}, {90, 0xC4, 0x46, 0x37}, {95, 0xD3, 0x32, 0x2E},
	{100, 0xF7, 0x00, 0x17},
}

// bagPercent turns the bar color into 0..100, or -1 if the color is not
// anywhere on the curve (something is covering the bar).
func bagPercent(r, g, b int) float64 {
	best, pct := math.MaxFloat64, -1.0
	for i := 0; i+1 < len(bagCurve); i++ {
		a, c := bagCurve[i], bagCurve[i+1]
		dr, dg, db := float64(c.r-a.r), float64(c.g-a.g), float64(c.b-a.b)
		t := (float64(r-a.r)*dr + float64(g-a.g)*dg + float64(b-a.b)*db) / (dr*dr + dg*dg + db*db)
		t = math.Max(0, math.Min(1, t))
		er, eg, eb := float64(r)-float64(a.r)-t*dr, float64(g)-float64(a.g)-t*dg, float64(b)-float64(a.b)-t*db
		if d := er*er + eg*eg + eb*eb; d < best {
			best, pct = d, float64(a.pct)+t*float64(c.pct-a.pct)
		}
	}
	if best > 18*18 {
		return -1
	}
	return pct
}

// Speed reads the buff icons so walking distance stays right with haste.
type Speed struct {
	Base          float64
	Guard, Gifted bool
}

func newSpeed(shown float64) Speed {
	div := func(k float64) bool { // is shown = whole number * k (allowing the game's rounding)?
		n := math.Round(shown / k)
		return n > 0 && math.Abs(n*k-shown) < 0.006
	}
	if shown == math.Trunc(shown) && !div(1.265) {
		return Speed{Base: shown}
	}
	switch {
	case div(1.265):
		return Speed{math.Round(shown / 1.265), true, true}
	case div(1.1):
		return Speed{math.Round(shown / 1.1), true, false}
	case div(1.15):
		return Speed{math.Round(shown / 1.15), false, true}
	}
	return Speed{Base: shown}
}

func flat(m *Img, x, y, w, rgb, tol int) bool {
	if r, _, _ := m.at(x+w-1, y); !near(r, rgb>>16&255, tol) { // far end first: skips most spots at once
		return false
	}
	for i := 0; i < w; i++ {
		r, g, b := m.at(x+i, y)
		if !near(r, rgb>>16&255, tol) || !near(g, rgb>>8&255, tol) || !near(b, rgb&255, tol) {
			return false
		}
	}
	return true
}

// now gets the current speed from the 30px strip that holds the buff icons.
func (s Speed) now(m *Img) (float64, string) {
	haste, x1, y1, x := 0, 0, 0, 0
	for k := 0; k < 3 && m != nil && m.H >= 30; k++ {
		fx, fy := -1, 0
	scan:
		for cx := x; cx+10 <= m.W; cx++ {
			for cy := 29; cy >= 14; cy-- {
				if flat(m, cx, cy, 10, 0xf0f0f0, 0) {
					fx, fy = cx, cy
					break scan
				}
			}
		}
		if fx < 0 {
			break
		}
		melody := false
		for yy := 0; yy+2 <= fy && !melody; yy++ {
			for xx := fx + 2; xx+3 <= min(m.W, fx+max(16, 2*fy-24)); xx++ {
				if flat(m, xx, yy, 3, 0x242424, 12) && flat(m, xx, yy+1, 3, 0x242424, 12) {
					melody = true
					break
				}
			}
		}
		if !melody {
			if haste++; haste == 1 {
				x1, y1 = fx, fy
			}
		}
		x = fx + max(10, 2*fy-14)
	}
	coconut := haste >= 2
	if haste > 0 {
		stack := 1
		for d := 9; d >= 1; d-- {
			if _, _, ok := m.find("d"+string(rune('0'+d)), x1+2*y1-44, max(0, y1-18), x1+2*y1-14, y1-1, 0); ok {
				if stack = d; d == 1 {
					stack = 10
				}
				break
			}
		}
		haste = stack
	}
	bear, plus, oil, smoothie := false, false, false, false
	if m != nil && m.H >= 27 {
		for cx := 0; cx+20 <= m.W && !plus; cx++ {
			plus = flat(m, cx, 25, 20, 0xeddb4c, 0) || flat(m, cx, 26, 20, 0xeddb4c, 0)
		}
		_, _, oil = m.find("pbmoil", 0, 25, m.W, 27, 4)
		_, _, smoothie = m.find("pbmsmoothie", 0, 25, m.W, 27, 4)
		for _, b := range []string{"brown", "black", "panda", "polar", "gummy", "science", "mother"} {
			if _, _, bear = m.find("pbmbear"+b, 0, 25, m.W, 27, 8); bear {
				break
			}
		}
	}
	v, why := s.Base, ""
	add := func(on bool, n string) bool {
		if on {
			why += " " + n
		}
		return on
	}
	if add(coconut, "coconut") {
		v += 10
	}
	if add(bear, "bear") {
		v += 4
	}
	if s.Guard {
		v *= 1.1
	}
	if s.Gifted {
		v *= 1.15
	}
	if add(haste > 0, "haste") {
		v *= 1 + float64(haste)*0.1
	}
	if add(plus, "haste+") {
		v *= 2
	}
	if add(oil, "oil") {
		v *= 1.2
	}
	if add(smoothie, "smoothie") {
		v *= 1.25
	}
	return v, why
}
