//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/draw"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The demo on the website shows the real deck, so it has copies of its files. After a change to the deck,
// make new ones with: UPDATE_DEMO=1 go test -run TestDemoIsCurrent ./cmd/perch
func TestDemoIsCurrent(t *testing.T) {
	const demo = "../../docs/demo/"
	web, _ := fs.Sub(webFS, "web")
	read := func(n string) []byte {
		b, err := fs.ReadFile(web, n)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	page := string(read("deck.html"))
	want := map[string][]byte{}
	for _, part := range strings.Split(page, `"/static/`)[1:] {
		n, _, _ := strings.Cut(part, `"`)
		want["deck/"+n] = read(n)
	}
	fonts, _ := fs.Glob(web, "fonts/*")
	for _, n := range fonts {
		want["deck/"+n] = read(n)
	}
	page = strings.Replace(page, `<html `, `<html data-look="{&quot;accent&quot;:&quot;#1f62ff&quot;,&quot;light&quot;:false}" data-memo="{&quot;kittip&quot;:&quot;1&quot;}" `, 1)
	page = strings.Replace(page, `<title>Perch</title>`, "<title>Perch demo</title>\n<meta name=\"robots\" content=\"noindex\">", 1)
	page = strings.Replace(page, `<script src="/static/theme.js">`, "<script src=\"kits.js\"></script>\n<script src=\"pc.js\"></script>\n"+`<script src="/static/theme.js">`, 1)
	want["index.html"] = []byte(strings.ReplaceAll(page, `"/static/`, `"deck/`))
	k, _ := json.Marshal(kitViews())
	want["kits.js"] = []byte("// The ready-made pages, as they are in kit.go.\nwindow.KITS = " + string(k) + ";\n")
	for n, b := range want {
		if os.Getenv("UPDATE_DEMO") != "" {
			_ = os.MkdirAll(filepath.Dir(demo+n), 0o755)
			if err := os.WriteFile(demo+n, b, 0o644); err != nil {
				t.Fatal(err)
			}
		} else if have, err := os.ReadFile(demo + n); err != nil || !(bytes.Equal(have, b) || samePicture(have, b)) {
			t.Errorf("docs/demo/%s is older than the deck. See the comment above this test.", n)
		}
	}
}

// samePicture is for the PNG files: programs that copy one may add a note about where it came from.
func samePicture(a, b []byte) bool {
	pixels := func(b []byte) *image.NRGBA {
		m, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			return nil
		}
		p := image.NewNRGBA(m.Bounds())
		draw.Draw(p, p.Rect, m, m.Bounds().Min, draw.Src)
		return p
	}
	x, y := pixels(a), pixels(b)
	return x != nil && y != nil && x.Rect == y.Rect && bytes.Equal(x.Pix, y.Pix)
}
