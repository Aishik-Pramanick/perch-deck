package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
)

// All icons of a screen go to the tablet as one picture, already in the size they are shown at. The tablet
// then loads and unpacks one small file, and not a hundred larger ones in the middle of a swipe.

const (
	iconSide  = 56 // as large as on the keys, which are the largest
	sheetCols = 16
)

type iconSheet struct {
	key  string
	have []int // 1 for each icon that exists
	png  []byte
}

func (a *App) makeSheet(kind, key string, targets []string) *iconSheet {
	a.sheetMu.Lock()
	defer a.sheetMu.Unlock()
	if s := a.sheets[kind]; s != nil && s.key == key {
		return s
	}
	rows := max(1, (len(targets)+sheetCols-1)/sheetCols)
	img := image.NewNRGBA(image.Rect(0, 0, sheetCols*iconSide, rows*iconSide))
	s := &iconSheet{key: key, have: make([]int, len(targets))}
	for i, t := range targets {
		if t == "" {
			continue
		}
		src, err := png.Decode(bytes.NewReader(a.iconOf(t)))
		if err != nil {
			continue
		}
		s.have[i] = 1
		fitInto(img, image.Rect(i%sheetCols*iconSide, i/sheetCols*iconSide, (i%sheetCols+1)*iconSide, (i/sheetCols+1)*iconSide), src)
	}
	var b bytes.Buffer
	_ = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img)
	s.png = b.Bytes()
	if a.sheets == nil {
		a.sheets = map[string]*iconSheet{}
	}
	a.sheets[kind] = s
	return s
}

// sheetFor makes the picture for the keys or for all apps.
func (a *App) sheetFor(kind string) *iconSheet {
	var targets []string
	var key strings.Builder
	switch kind {
	case "keys":
		for _, k := range a.cfg.get().Keys {
			t := ""
			switch k.Kind {
			case "app", "open":
				t = k.Target
			case "steps":
				t = stepsMark + k.Target
			}
			targets = append(targets, t)
		}
		a.mu.Lock()
		fmt.Fprint(&key, a.iconRev)
		a.mu.Unlock()
	case "apps":
		for _, e := range a.appList() {
			targets = append(targets, e.ID)
		}
	default:
		return nil
	}
	return a.makeSheet(kind, key.String()+"|"+strings.Join(targets, "|"), targets)
}

// stepsMark before a target says that the icon is put together from those of the steps.
const stepsMark = "steps:"

// stepsIcon shows the apps that the steps open, up to four. It is nil when they open none.
func (a *App) stepsIcon(target string) []byte {
	steps, _ := stepsOf(target)
	var pics []image.Image
	var only []byte
	for _, s := range steps {
		if (s.Kind == "app" || s.Kind == "open") && len(pics) < 4 {
			b := a.iconOf(s.Target)
			if p, err := png.Decode(bytes.NewReader(b)); err == nil {
				pics, only = append(pics, p), b
			}
		}
	}
	if len(pics) < 2 {
		return only
	}
	const side = 112
	at := map[int][]image.Point{2: {{0, 0}, {56, 56}}, 3: {{0, 0}, {60, 0}, {30, 60}}, 4: {{0, 0}, {60, 0}, {0, 60}, {60, 60}}}[len(pics)]
	size := 52
	if len(pics) == 2 {
		size = 56
	}
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for i, p := range pics {
		fitInto(img, image.Rect(at[i].X, at[i].Y, at[i].X+size, at[i].Y+size), p)
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func (a *App) sheetRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /icon/sheet/{kind}/{rev}", func(w http.ResponseWriter, r *http.Request) {
		s := a.sheetFor(r.PathValue("kind"))
		if s == nil {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.PathValue("rev"), ".png") {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "max-age=3600")
			_, _ = w.Write(s.png)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"cols": sheetCols, "rows": max(1, (len(s.have)+sheetCols-1)/sheetCols), "have": s.have, "name": appCode(s.key)})
	})
}

// fitInto draws a picture into a box, as large as it fits, in the middle, and smoothly made smaller.
func fitInto(dst *image.NRGBA, box image.Rectangle, src image.Image) {
	b := src.Bounds()
	if b.Empty() {
		return
	}
	k := min(float64(box.Dx())/float64(b.Dx()), float64(box.Dy())/float64(b.Dy()))
	w, h := max(1, int(float64(b.Dx())*k+.5)), max(1, int(float64(b.Dy())*k+.5))
	x0, y0 := box.Min.X+(box.Dx()-w)/2, box.Min.Y+(box.Dy()-h)/2
	out := resize(src, w, h)
	for y := range h {
		copy(dst.Pix[dst.PixOffset(x0, y0+y):], out.Pix[y*out.Stride:y*out.Stride+w*4])
	}
}

// resize averages all the pixels that fall into each new one.
func resize(src image.Image, w, h int) *image.NRGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	// first with colours multiplied by their opacity, row by row and then column by column
	line := make([]float32, w*sh*4)
	xs, ys := shares(sw, w), shares(sh, h)
	row := make([]float32, sw*4)
	for y := range sh {
		for x := range sw {
			r, g, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			row[x*4], row[x*4+1], row[x*4+2], row[x*4+3] = float32(r), float32(g), float32(bl), float32(a)
		}
		for x, part := range xs {
			o := line[(y*w+x)*4:]
			for i, k := range part.k {
				p := row[(part.at+i)*4:]
				o[0], o[1], o[2], o[3] = o[0]+p[0]*k, o[1]+p[1]*k, o[2]+p[2]*k, o[3]+p[3]*k
			}
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y, part := range ys {
		for x := range w {
			var c [4]float32
			for i, k := range part.k {
				p := line[((part.at+i)*w+x)*4:]
				c[0], c[1], c[2], c[3] = c[0]+p[0]*k, c[1]+p[1]*k, c[2]+p[2]*k, c[3]+p[3]*k
			}
			if c[3] < 1 {
				continue
			}
			byteOf := func(v float32) uint8 { return uint8(min(255, max(0, v/c[3]*255+.5))) }
			out.SetNRGBA(x, y, color.NRGBA{byteOf(c[0]), byteOf(c[1]), byteOf(c[2]), uint8(min(255, c[3]/257+.5))})
		}
	}
	return out
}

type share struct {
	at int
	k  []float32
}

// shares says which old pixels make up each new one, and how much each counts.
func shares(from, to int) []share {
	out := make([]share, to)
	k := float64(from) / float64(to)
	for i := range out {
		if k < 1 { // larger: blend between two neighbours
			c := (float64(i)+.5)*k - .5
			a := int(max(0, c))
			t := float32(max(0, c) - float64(a))
			if a+1 >= from {
				out[i] = share{from - 1, []float32{1}}
			} else {
				out[i] = share{a, []float32{1 - t, t}}
			}
			continue
		}
		lo, hi := float64(i)*k, float64(i+1)*k
		s := share{at: int(lo)}
		for p := int(lo); p < from && float64(p) < hi-1e-9; p++ {
			s.k = append(s.k, float32((min(hi, float64(p+1))-max(lo, float64(p)))/k))
		}
		out[i] = s
	}
	return out
}
