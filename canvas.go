package main

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
)

// Canvas is the off-screen picture the window is drawn on. Shapes are blended
// by hand for smooth edges, text is drawn by Windows on top.
type Canvas struct {
	W, H int
	px   []byte
	dc   uintptr
}

func (c *Canvas) blend(i int, col int, a float64) {
	k := int(a*256 + .5)
	if k <= 0 {
		return
	}
	n := 256 - k
	p := c.px[i : i+3 : i+3]
	p[0] = byte((int(p[0])*n + (col&255)*k) >> 8)
	p[1] = byte((int(p[1])*n + (col>>8&255)*k) >> 8)
	p[2] = byte((int(p[2])*n + (col>>16&255)*k) >> 8)
}

func clamp(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// round fills a rounded box. line < 0 means no outline.
func (c *Canvas) round(x, y, w, h, r int, fill int, alpha float64, line int, la float64) {
	R := math.Min(float64(r), math.Min(float64(w), float64(h))/2)
	hw, hh := float64(w)/2, float64(h)/2
	for yy := max(0, y); yy < min(c.H, y+h); yy++ {
		for xx := max(0, x); xx < min(c.W, x+w); xx++ {
			i := (yy*c.W + xx) * 4
			dx, dy := math.Abs(float64(xx-x)+.5-hw)-hw+R, math.Abs(float64(yy-y)+.5-hh)-hh+R
			if dx < R-2 && dy < R-2 && (dx <= 0 || dy <= 0) { // well inside
				c.blend(i, fill, alpha)
				continue
			}
			d := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - R
			c.blend(i, fill, alpha*clamp(.5-d))
			if line >= 0 {
				c.blend(i, line, la*clamp(1-math.Abs(d+.5)))
			}
		}
	}
}

// Pic is a picture already scaled for the window.
type Pic struct {
	W, H int
	px   []byte
}

func cubic(t float64) float64 { // Catmull-Rom, keeps small pictures crisp when enlarged
	t = math.Abs(t)
	switch {
	case t < 1:
		return 1.5*t*t*t - 2.5*t*t + 1
	case t < 2:
		return -.5*t*t*t + 2.5*t*t - 4*t + 2
	}
	return 0
}

// fit scales src to cover w x h exactly, cropping whatever sticks out.
func fit(src image.Image, w, h int) *Pic {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	k := math.Min(float64(sw)/float64(w), float64(sh)/float64(h))
	type tap struct {
		at []int
		wt []float64
	}
	taps := func(n, size int) []tap {
		off, r := (float64(size)-float64(n)*k)/2, math.Max(k, 1)
		out := make([]tap, n)
		for i := range out {
			c, sum := off+(float64(i)+.5)*k-.5, 0.0
			for p := int(math.Ceil(c - 2*r)); float64(p) <= c+2*r; p++ {
				if v := cubic((float64(p) - c) / r); v != 0 {
					out[i].at = append(out[i].at, min(max(p, 0), size-1))
					out[i].wt = append(out[i].wt, v)
					sum += v
				}
			}
			for j := range out[i].wt {
				out[i].wt[j] /= sum
			}
		}
		return out
	}
	tx, ty := taps(w, sw), taps(h, sh)
	mid := make([]float32, w*sh*4) // sideways first, then up and down
	row := make([][4]float64, sw)
	for y := 0; y < sh; y++ {
		for x := range row {
			r, g, bb, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			row[x] = [4]float64{float64(bb) / 257, float64(g) / 257, float64(r) / 257, float64(a) / 257}
		}
		for x, t := range tx {
			for ch := 0; ch < 4; ch++ {
				v := 0.0
				for j, p := range t.at {
					v += row[p][ch] * t.wt[j]
				}
				mid[(y*w+x)*4+ch] = float32(v)
			}
		}
	}
	p := &Pic{w, h, make([]byte, w*h*4)}
	for y, t := range ty {
		for x := 0; x < w; x++ {
			for ch := 0; ch < 4; ch++ {
				v := 0.0
				for j, q := range t.at {
					v += float64(mid[(q*w+x)*4+ch]) * t.wt[j]
				}
				p.px[(y*w+x)*4+ch] = byte(math.Max(0, math.Min(255, v+.5)))
			}
		}
	}
	return p
}

// put lays a see-through drawing on the canvas.
func (c *Canvas) put(p *Pic, x, y int, a float64) {
	k := int(a * 256)
	for yy := max(0, -y); yy < min(p.H, c.H-y); yy++ {
		for xx := max(0, -x); xx < min(p.W, c.W-x); xx++ {
			s, d := (yy*p.W+xx)*4, ((y+yy)*c.W+x+xx)*4
			if p.px[s+3] == 0 {
				continue
			}
			n := 255 - int(p.px[s+3])*k>>8
			for ch := 0; ch < 3; ch++ {
				c.px[d+ch] = byte(min(255, int(p.px[s+ch])*k>>8+int(c.px[d+ch])*n/255))
			}
		}
	}
}

// ink loads a drawing. The files are stored at double size to stay sharp.
func ink(name string, k float64) *Pic {
	raw, err := assets.ReadFile("assets/ui/" + name + ".png")
	if err != nil {
		panic(err)
	}
	m, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		panic(err)
	}
	return fit(m, int(float64(m.Bounds().Dx())/2*k+.5), int(float64(m.Bounds().Dy())/2*k+.5))
}

// background fills the window with the picture. By default that's the
// background.png sitting next to the app. Only the strip behind the title and
// tabs is darkened, so the words stay readable.
func background(path string, w, h int) (*Pic, error) {
	p, err := func() (*Pic, error) {
		if path == "" {
			me, err := os.Executable()
			if err != nil {
				return nil, err
			}
			path = filepath.Join(filepath.Dir(me), "background.png")
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		m, _, err := image.Decode(f)
		if err != nil {
			return nil, err
		}
		return fit(m, w, h), nil
	}()
	if err != nil {
		return nil, err
	}
	c := &Canvas{W: w, H: h, px: p.px}
	for y := 0; y < h/6; y++ {
		a := .6 * (1 - float64(y)/float64(h/6))
		for x := 0; x < w; x++ {
			c.blend((y*w+x)*4, 0x0a0d1a, a)
		}
	}
	return p, nil
}

// plain is what you get if there is no picture at all.
func plain(w, h int) *Pic {
	p := &Pic{w, h, make([]byte, w*h*4)}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			p.px[i], p.px[i+1], p.px[i+2] = byte(34+34*y/h), byte(18+16*y/h), byte(13+12*y/h)
		}
	}
	return p
}
