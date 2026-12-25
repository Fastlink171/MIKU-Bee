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

// hudOffset finds the pollen bar in a 90x100 strip that starts 20px right of
// the window's middle. It goes by shape and color, not by the word "Pollen",
// because Roblox doesn't draw text the same way on every PC.
// The strip must show: light label, then the bar's own colored block about 29px
// tall with the label's light frame above and below it.
func (m *Img) hudOffset() (int, bool) {
	const label, bar = 35, 42 // columns: x=mid+55 is the label, x=mid+62 the bar
	light := func(x, y int) bool {
		if y < 0 || y >= m.H {
			return false
		}
		r, g, b := m.at(x, y)
		return min(r, g, b) >= 185 // white at 80%, so whatever is behind can only tint it
	}
	inBar := func(y int) bool {
		r, g, b := m.at(bar, y)
		return bagPercent(r, g, b) >= 0
	}
	for y := 1; y < m.H; y++ {
		if !inBar(y) || inBar(y-1) {
			continue
		}
		end := y
		for end < m.H && inBar(end) {
			end++
		}
		h, side := end-y, 0
		for k := y; k < end; k++ {
			if light(label, k) {
				side++
			}
		}
		if h >= 24 && h <= 34 && side >= h*8/10 && light(bar, y-2) && light(bar, end+1) {
			return y - 3, true
		}
	}
	return 0, false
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
	if min(r, g, b) >= 86 && max(r, g, b) <= 130 && max(r, g, b)-min(r, g, b) <= 34 {
		return 0 // no color at all: the empty bar is see-through gray
	}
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
	if best > 24*24 {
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

// Shapes of the numbers on buff icons, 6x9 cells of how filled each part is.
var digitShapes = [10][54]uint8{
	{0, 34, 99, 69, 19, 0, 19, 79, 49, 69, 89, 19, 84, 79, 0, 9, 84, 39, 99, 19, 0, 0, 79, 54, 99, 19, 0, 0, 79, 99, 99, 19, 0, 0, 79, 54, 84, 79, 0, 9, 84, 39, 39, 89, 49, 69, 89, 19, 9, 39, 99, 99, 34, 0},       // 0
	{99, 99, 99, 99, 99, 99, 49, 49, 79, 99, 99, 99, 0, 0, 14, 54, 99, 99, 0, 0, 0, 39, 99, 99, 0, 0, 0, 39, 99, 99, 0, 0, 0, 39, 99, 99, 0, 0, 0, 39, 99, 99, 0, 0, 0, 39, 99, 99, 0, 0, 0, 39, 99, 99},             // 1
	{6, 24, 80, 80, 24, 6, 61, 74, 49, 49, 74, 24, 24, 12, 0, 0, 49, 80, 0, 0, 0, 24, 61, 24, 0, 0, 37, 86, 49, 12, 0, 37, 92, 18, 0, 0, 43, 86, 18, 0, 0, 0, 99, 74, 49, 49, 49, 49, 99, 99, 99, 99, 99, 99},        // 2
	{3, 45, 99, 99, 45, 3, 14, 84, 49, 49, 84, 56, 3, 17, 0, 0, 70, 99, 0, 0, 0, 56, 99, 35, 0, 0, 0, 28, 84, 99, 0, 0, 0, 0, 17, 88, 24, 17, 0, 0, 17, 88, 99, 84, 49, 49, 84, 56, 24, 45, 99, 99, 45, 3},           // 3
	{0, 0, 0, 16, 99, 33, 0, 0, 16, 82, 99, 33, 0, 0, 82, 49, 99, 33, 0, 16, 66, 0, 99, 33, 16, 82, 33, 0, 99, 33, 82, 99, 0, 0, 99, 33, 74, 74, 74, 74, 99, 82, 0, 0, 0, 0, 99, 33, 0, 0, 0, 0, 99, 33},             // 4
	{24, 99, 99, 99, 99, 99, 24, 99, 61, 49, 49, 49, 24, 99, 24, 0, 0, 0, 43, 99, 43, 24, 24, 6, 61, 99, 99, 99, 99, 61, 6, 24, 24, 24, 61, 99, 18, 0, 0, 0, 49, 99, 86, 49, 49, 49, 74, 99, 43, 99, 99, 99, 61, 24}, // 5
	{0, 5, 52, 88, 23, 0, 5, 54, 83, 26, 0, 0, 14, 83, 25, 0, 0, 0, 75, 91, 71, 71, 20, 0, 97, 90, 90, 90, 83, 88, 84, 0, 0, 0, 0, 84, 91, 32, 0, 0, 32, 91, 44, 88, 63, 63, 88, 99, 2, 41, 99, 99, 41, 17},          // 6
	{99, 99, 99, 99, 99, 99, 99, 66, 49, 49, 99, 66, 99, 33, 0, 0, 99, 33, 0, 0, 0, 66, 90, 24, 0, 0, 16, 82, 66, 0, 0, 0, 33, 99, 16, 0, 0, 0, 99, 82, 0, 0, 0, 0, 99, 33, 0, 0, 0, 49, 74, 8, 0, 0},                // 7
	{3, 45, 99, 99, 45, 3, 56, 84, 49, 49, 84, 56, 99, 70, 0, 0, 70, 99, 14, 99, 99, 99, 99, 14, 56, 84, 49, 49, 84, 56, 88, 17, 0, 0, 17, 88, 88, 17, 0, 0, 17, 88, 56, 84, 49, 49, 84, 56, 3, 45, 99, 99, 45, 3},   // 8
	{6, 24, 80, 80, 24, 6, 61, 74, 49, 49, 74, 61, 99, 49, 0, 0, 49, 99, 80, 61, 24, 24, 61, 99, 12, 49, 86, 99, 99, 61, 0, 0, 18, 43, 99, 24, 0, 0, 0, 43, 86, 18, 0, 0, 37, 86, 24, 0, 0, 0, 74, 18, 0, 0},         // 9
}

var honeyShapes = [10][54]uint8{
	{5, 25, 99, 99, 25, 5, 26, 92, 58, 58, 92, 26, 63, 91, 2, 2, 91, 63, 66, 66, 0, 0, 65, 65, 88, 66, 0, 0, 65, 88, 66, 66, 0, 0, 65, 65, 63, 91, 2, 2, 91, 63, 26, 92, 58, 58, 92, 26, 5, 25, 99, 99, 25, 5},        // 0
	{11, 35, 99, 99, 0, 0, 73, 91, 99, 99, 0, 0, 0, 0, 99, 99, 0, 0, 0, 0, 99, 99, 0, 0, 0, 0, 99, 99, 0, 0, 0, 0, 99, 99, 0, 0, 0, 0, 99, 99, 0, 0, 28, 28, 99, 99, 28, 28, 99, 99, 99, 99, 99, 99},                  // 1
	{11, 77, 99, 99, 35, 11, 75, 94, 91, 91, 99, 80, 18, 18, 0, 0, 99, 99, 0, 0, 0, 9, 99, 89, 0, 0, 0, 65, 99, 32, 0, 0, 42, 94, 56, 4, 0, 37, 99, 61, 0, 0, 49, 96, 99, 51, 28, 28, 99, 99, 99, 99, 99, 99},         // 2
	{30, 64, 99, 87, 41, 7, 83, 68, 38, 83, 99, 39, 5, 3, 0, 39, 99, 49, 0, 26, 53, 87, 72, 22, 0, 41, 83, 87, 68, 13, 0, 0, 0, 20, 91, 72, 7, 3, 0, 20, 83, 99, 99, 68, 38, 83, 99, 70, 41, 87, 99, 87, 41, 7},       // 3
	{0, 0, 48, 99, 74, 8, 0, 0, 92, 99, 74, 8, 0, 49, 74, 59, 74, 8, 13, 79, 39, 49, 74, 8, 76, 90, 2, 49, 74, 8, 99, 72, 45, 72, 85, 50, 91, 91, 91, 95, 97, 92, 0, 0, 0, 49, 74, 8, 0, 0, 0, 49, 74, 8},             // 4
	{33, 99, 99, 99, 99, 32, 33, 99, 70, 28, 28, 9, 61, 99, 0, 0, 0, 0, 99, 99, 77, 77, 14, 4, 66, 66, 49, 82, 99, 65, 4, 4, 0, 9, 99, 99, 0, 0, 0, 0, 99, 99, 91, 91, 49, 91, 99, 37, 35, 77, 99, 99, 35, 11},        // 5
	{3, 24, 91, 99, 71, 18, 22, 91, 67, 38, 74, 30, 67, 79, 3, 0, 4, 0, 99, 57, 27, 53, 31, 0, 99, 86, 76, 85, 92, 29, 99, 60, 0, 5, 89, 78, 96, 70, 0, 0, 79, 69, 41, 91, 44, 44, 99, 49, 3, 24, 91, 99, 45, 9},      // 6
	{99, 99, 99, 99, 99, 99, 38, 38, 38, 53, 99, 53, 0, 0, 0, 41, 87, 19, 0, 0, 0, 99, 49, 0, 0, 0, 62, 78, 7, 0, 0, 0, 74, 74, 0, 0, 0, 38, 93, 74, 0, 0, 0, 49, 99, 45, 0, 0, 0, 49, 99, 0, 0, 0},                   // 7
	{7, 30, 81, 99, 64, 7, 24, 99, 53, 38, 68, 70, 24, 99, 24, 0, 49, 99, 24, 99, 64, 53, 76, 59, 7, 64, 87, 99, 99, 36, 59, 76, 13, 53, 76, 99, 99, 53, 1, 0, 49, 99, 70, 99, 53, 38, 68, 99, 7, 64, 99, 99, 64, 30}, // 8
	{10, 30, 99, 99, 20, 0, 33, 99, 38, 38, 86, 20, 93, 99, 0, 0, 83, 93, 63, 99, 0, 0, 68, 99, 27, 93, 83, 73, 88, 99, 0, 35, 53, 17, 63, 99, 2, 7, 0, 5, 99, 48, 33, 99, 38, 78, 86, 20, 10, 76, 99, 99, 20, 0},     // 9
}

type glyph struct {
	px         []int // y*w+x of every pixel
	l, t, r, b int
}

// glyphs finds connected light shapes, left to right.
func (m *Img) glyphs(x0, y0, x1, y1 int, light func(r, g, b int) bool) (out []glyph, w, h int) {
	x0, y0, x1, y1 = max(0, x0), max(0, y0), min(x1, m.W), min(y1, m.H)
	w, h = x1-x0, y1-y0
	if w < 3 || h < 3 {
		return
	}
	on := func(x, y int) bool { return light(m.at(x0+x, y0+y)) }
	seen := make([]bool, w*h)
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			if seen[y*w+x] || !on(x, y) {
				continue
			}
			s := glyph{px: []int{y*w + x}, l: x, t: y, r: x, b: y}
			seen[y*w+x] = true
			for k := 0; k < len(s.px); k++ {
				cx, cy := s.px[k]%w, s.px[k]/w
				s.l, s.r, s.t, s.b = min(s.l, cx), max(s.r, cx), min(s.t, cy), max(s.b, cy)
				for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					nx, ny := cx+d[0], cy+d[1]
					if nx >= 0 && ny >= 0 && nx < w && ny < h && !seen[ny*w+nx] && on(nx, ny) {
						seen[ny*w+nx] = true
						s.px = append(s.px, ny*w+nx)
					}
				}
			}
			out = append(out, s)
		}
	}
	return
}

// digit names the shape, or -1 if it looks like none of them.
func (s glyph) digit(w int, shapes *[10][54]uint8) int {
	sw, sh := float64(s.r-s.l+1), float64(s.b-s.t+1)
	var cell [54]float64
	for _, p := range s.px { // share each pixel out over the 6x9 cells it touches
		x, y := p%w, p/w
		xa, xb := float64(x-s.l)*6/sw, float64(x-s.l+1)*6/sw
		ya, yb := float64(y-s.t)*9/sh, float64(y-s.t+1)*9/sh
		for j := int(ya); float64(j) < yb && j < 9; j++ {
			for i := int(xa); float64(i) < xb && i < 6; i++ {
				cell[j*6+i] += 99 * (math.Min(xb, float64(i+1)) - math.Max(xa, float64(i))) * (math.Min(yb, float64(j+1)) - math.Max(ya, float64(j)))
			}
		}
	}
	best, d := math.MaxFloat64, -1
	for k, ref := range shapes {
		e := 0.0
		for i, v := range ref {
			e += math.Abs(cell[i] - float64(v))
		}
		if e < best {
			best, d = e, k
		}
	}
	if best/54 > 36 {
		return -1
	}
	return d
}

// stack reads the "x3" on a buff icon. The icon can be as white as the number,
// so it looks for light shapes closed in by the number's dark outline.
// 0 means there is no number.
func (m *Img) stack(x0, y0, x1, y1 int) int {
	all, w, h := m.glyphs(x0, y0, x1, y1, func(r, g, b int) bool { return min(r, g, b) >= 190 })
	n, tall := 0, 0
	var found []glyph
	for _, s := range all {
		if len(s.px) >= 8 && s.l > 0 && s.t > 0 && s.r < w-1 && s.b < h-1 {
			found = append(found, s)
			tall = max(tall, s.b-s.t+1)
		}
	}
	for _, s := range found {
		sw, sh := s.r-s.l+1, s.b-s.t+1
		if sh*10 < tall*9 {
			continue // the "x" is shorter than the numbers
		}
		if sh < 7 {
			return 0
		}
		d := 1 // only a 1 is thin
		if sw*100 >= sh*45 {
			if d = s.digit(w, &digitShapes); d < 0 {
				return 0
			}
		}
		n = n*10 + d
	}
	if n > 10 {
		return 0
	}
	return n
}

// honey reads the yellow number from a view of the honey bar. -1 if unclear.
func (m *Img) honey() int64 {
	if m == nil {
		return -1
	}
	all, w, _ := m.glyphs(0, 0, m.W, m.H, func(r, g, b int) bool { return r >= 190 && g >= 165 && r-b >= 30 })
	tall := 0
	for _, s := range all {
		tall = max(tall, s.b-s.t+1)
	}
	n, digits := int64(0), 0
	for _, s := range all {
		if (s.b-s.t+1)*10 < tall*8 {
			continue // commas and specks
		}
		d := s.digit(w, &honeyShapes)
		if d < 0 || tall < 8 {
			return -1
		}
		n = n*10 + int64(d)
		digits++
	}
	if digits == 0 || digits > 18 {
		return -1
	}
	return n
}

// pollen reads everything written on the pollen bar as digits, just to tell
// whether it changes ("/" comes out as a 7). Empty when it isn't clear.
func (m *Img) pollen() string {
	if m == nil {
		return ""
	}
	all, w, _ := m.glyphs(0, 0, m.W, m.H, func(r, g, b int) bool { return min(r, g, b) >= 180 })
	var out []byte
	for _, s := range all {
		if s.b-s.t < 8 {
			continue
		}
		d := s.digit(w, &honeyShapes)
		if d < 0 {
			return ""
		}
		out = append(out, byte('0'+d))
	}
	if len(out) < 3 {
		return ""
	}
	return string(out)
}

var nectars = []struct {
	Name  string
	Color int
}{{"Comforting", 0x7E9EB3}, {"Motivating", 0x937DB3}, {"Satisfying", 0xB398A7}, {"Refreshing", 0x78B375}, {"Invigorating", 0xB35951}}

// nectar reads the five nectar levels from the buff icons, 0 to 100. The icon's
// color fills it from the bottom.
func (m *Img) nectar() (out [5]int) {
	if m == nil {
		return
	}
	for i, n := range nectars {
		r0, g0, b0 := n.Color>>16&255, n.Color>>8&255, n.Color&255
		is := func(x, y int) bool { r, g, b := m.at(x, y); return near(r, r0, 1) && near(g, g0, 1) && near(b, b0, 1) }
	search:
		for y := 0; y < m.H; y++ {
			for x := 0; x+3 < m.W; x++ {
				if !is(x, y) || !is(x+1, y) || !is(x+2, y) {
					continue
				}
				h := 0
				for y+h < m.H && is(x, y+h) && h < 38 {
					h++
				}
				if h >= 2 {
					out[i] = h * 100 / 38
				}
				break search
			}
		}
	}
	return
}

// eButton spots the white "E" key in a prompt by its shape: a flat light block
// at least 50x4. It works however the text is drawn.
func (m *Img) eButton() bool {
	if m == nil {
		return false
	}
	return m.has("e_button", 2) || m.countBlocks(0xeeeef2, 7, 46, 4, 1) > 0
}

// blueBox spots the see-through blue message box under the honey bar, in a
// 400x125 view that starts at the bar's height. Any message counts.
func (m *Img) blueBox() bool {
	if m == nil || m.H < 72 || m.W < 270 {
		return false
	}
	scan := func(y0, y1 int) (blue, fits float64) {
		n := 0.0
		for y := y0; y < y1; y++ {
			for x := m.W/2 - 60; x < m.W/2+60; x++ {
				r, g, b := m.at(x, y)
				n++
				if b >= 165 && b-r >= 75 && b-g >= 30 {
					blue++
				}
				if b >= 165 && b >= r-4 && b >= g-8 { // blue, or the white letters
					fits++
				}
			}
		}
		return blue / n, fits / n
	}
	blue, fits := scan(44, 70)
	gap, _ := scan(36, 39) // open sky would be blue above the box too
	return blue >= .3 && fits >= .8 && gap < .5
}

// Bar is a health bar floating over something.
type Bar struct{ X, Y, W int }

// hurtBars finds bugs that are taking damage: a green part followed directly by
// the dark red part. Planters use the very same green for their labels, but
// never have the red, so they don't get mistaken for bugs.
func (m *Img) hurtBars() (out []Bar) {
	if m == nil {
		return
	}
	red := func(x, y int) bool {
		r, g, b := m.at(x, y)
		return near(r, 0x6b, 2) && near(g, 0x13, 2) && near(b, 0x1a, 2)
	}
	green := func(x, y int) bool {
		r, g, b := m.at(x, y)
		return near(r, 0x1f, 2) && near(g, 0xe7, 2) && near(b, 0x44, 2)
	}
	for y := 0; y+4 < m.H; y += 3 {
	scan:
		for x := 0; x < m.W-12; x += 6 { // a bar is far wider than 6px
			if !red(x, y) {
				continue
			}
			for _, o := range out { // the same bar, a few rows down
				if x >= o.X-4 && x <= o.X+o.W+4 && y-o.Y < 40 {
					continue scan
				}
			}
			l, r := x, x
			for l > 0 && red(l-1, y) {
				l--
			}
			for r < m.W-1 && red(r+1, y) {
				r++
			}
			g := l
			for g > 0 && green(g-1, y) {
				g--
			}
			tall := 0
			for tall < 40 && y+tall < m.H && red(x, y+tall) {
				tall++
			}
			if w := r - g + 1; w >= 24 && w <= 400 && tall >= 4 && l-g >= 1 {
				out = append(out, Bar{g, y, w})
			}
			x = r
		}
	}
	return
}

// gold is how much of a view is hive colored, 0 to 1.
func (m *Img) gold() float64 {
	if m == nil {
		return 0
	}
	n, all := 0, 0
	for y := 0; y < m.H; y += 3 {
		for x := 0; x < m.W; x += 3 {
			r, g, b := m.at(x, y)
			all++
			if r >= 90 && g*100 >= r*50 && g*100 <= r*95 && b*100 <= r*35 {
				n++
			}
		}
	}
	return float64(n) / float64(all)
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
		haste = max(1, m.stack(x1, max(0, y1-17), x1+38, y1+1)) // no number means x1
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
