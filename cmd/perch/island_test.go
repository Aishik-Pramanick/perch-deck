package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func plain(w, h int, c color.Color) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	return img
}
func asPNG(img image.Image) []byte { var b bytes.Buffer; _ = png.Encode(&b, img); return b.Bytes() }

type said struct {
	Media *struct{ Title, Art, Color, Icon, App string }
	Notes []islandNote
	Timer *islandTimer
}

func lastSaid(i *Island) (s said) {
	i.feed.mu.Lock()
	defer i.feed.mu.Unlock()
	_ = json.Unmarshal(i.feed.last, &s)
	return s
}

type written struct{ bytes.Buffer }

func (*written) Close() error { return nil }

func TestIslandListensToTheHelper(t *testing.T) {
	var i Island
	show := IslandSettings{}
	i.hear(peekLine{Media: &peekMedia{App: "Spotify!App", Title: "One", Art: "c9"}})
	i.tell(show)
	if s := lastSaid(&i); s.Media == nil || s.Media.Title != "One" || s.Media.Art != "" || s.Media.App != "" || s.Media.Icon == "" {
		t.Fatalf("before the cover: %+v", s.Media)
	}
	if !i.hear(peekLine{Art: "c9", Data: asPNG(plain(300, 200, color.NRGBA{20, 60, 200, 255}))}) {
		t.Fatal("cover")
	}
	i.tell(show)
	if s := lastSaid(&i); s.Media.Art != "c9" || len(s.Media.Color) != 7 || s.Media.Color[5:] < "e0" {
		t.Fatalf("with the cover: %+v", s.Media)
	}
	if i.hear(peekLine{Art: "bad", Data: []byte("not a picture")}) {
		t.Fatal("a damaged cover counts as news")
	}
	now := time.Now().UnixMilli()
	i.hear(peekLine{Note: &peekNote{ID: 1, App: "Mail", AppID: "m", Title: "Old", At: now - 5000, Old: true}})
	i.hear(peekLine{Note: &peekNote{ID: 2, AppID: "x", Title: "New", Text: "secret", At: now}})
	i.hear(peekLine{Note: &peekNote{ID: 3, App: "Chat", Title: "Late", At: now - 1000}})
	i.tell(show)
	s := lastSaid(&i)
	if len(s.Notes) != 3 || s.Notes[0].ID != 2 || s.Notes[1].ID != 3 || s.Notes[2].ID != 1 || s.Notes[2].Seq != 0 || s.Notes[0].Seq != 1 || s.Notes[0].App != "Windows" {
		t.Fatalf("newest first, old ones quiet: %+v", s.Notes)
	}
	i.tell(IslandSettings{NoText: true})
	if b := string(i.feed.last); strings.Contains(b, "secret") || strings.Contains(b, "Late") || !strings.Contains(b, "Chat") {
		t.Fatalf("text shown although it is off: %s", b)
	}
	i.tell(IslandSettings{NoNotes: true, NoMedia: true})
	if s := lastSaid(&i); s.Media != nil || len(s.Notes) != 0 {
		t.Fatalf("shown although it is off: %+v", s)
	}
	// Locked: nothing private leaves the PC, and what arrives meanwhile doesn't pop up afterwards.
	locked := true
	i.locked = func() bool { return locked }
	i.hear(peekLine{Note: &peekNote{ID: 40, App: "Bank", Title: "Your code is 482913", At: now + 10}})
	i.total, i.left = time.Minute, time.Minute
	i.tell(show)
	if b := string(i.feed.last); strings.Contains(b, "Bank") || strings.Contains(b, "Late") || strings.Contains(b, "One") || !strings.Contains(b, `"shut":true`) || !strings.Contains(b, `"timer":{`) {
		t.Fatalf("while locked: %s", b)
	}
	locked, i.total = false, 0
	i.tell(show)
	if s := lastSaid(&i); s.Media == nil || len(s.Notes) != 4 || s.Notes[0].ID != 40 || s.Notes[0].Seq != 0 {
		t.Fatalf("after unlocking: %+v", s)
	}
	i.hear(peekLine{Gone: []uint32{1, 2, 40, 77}})
	i.hear(peekLine{Quiet: true})
	i.tell(show)
	if s := lastSaid(&i); s.Media != nil || len(s.Notes) != 1 || s.Notes[0].ID != 3 {
		t.Fatalf("afterwards: %+v", s)
	}
	for n := range 60 {
		i.hear(peekLine{Note: &peekNote{ID: uint32(100 + n), At: now + int64(n)}})
		i.hear(peekLine{Art: fmt.Sprint("a", n), Data: asPNG(plain(20, 20, color.White))})
	}
	if len(i.notes) != 30 || len(i.arts) > 24 || len(i.arts) != len(i.order) {
		t.Fatalf("it grows without end: %d notes, %d covers", len(i.notes), len(i.arts))
	}
}

func TestIslandFromTheTablet(t *testing.T) {
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "c.json")))
	h := a.deckHandler()
	post := func(path, body string) int {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Host = "localhost:8777"
		r.Header.Set("X-PC-Deck", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := post("/island/media", `{"do":"toggle"}`); c != 500 {
		t.Fatal("no helper is running", c)
	}
	out := &written{}
	a.island.orders = out
	for body, want := range map[string]int{`{"do":"next"}`: 200, `{"do":"seek","ms":5000}`: 200, `{"do":"seek","ms":-1}`: 400, `{"do":"media"}`: 400, `{"do":"dismiss","id":4}`: 400, `x`: 400} {
		if c := post("/island/media", body); c != want {
			t.Fatalf("%s: %d", body, c)
		}
	}
	if s := out.String(); !strings.Contains(s, `{"do":"seek","ms":5000}`) || strings.Count(s, "\n") != 2 {
		t.Fatalf("sent: %s", s)
	}
	a.island.hear(peekLine{Note: &peekNote{ID: 9, App: "Mail", Title: "x"}}) // no app to start
	if c := post("/island/note/9/dismiss", `{}`); c != 200 || !strings.Contains(out.String(), `{"do":"dismiss","id":9}`) || len(a.island.notes) != 0 {
		t.Fatal(c, out.String())
	}
	if c := post("/island/note/9/open", `{}`); c != 404 {
		t.Fatal("opened something unknown", c)
	}
	// the timer
	for body, want := range map[string]int{`{"seconds":-1}`: 400, `{"seconds":90000}`: 400, `{"seconds":60}`: 200} {
		if c := post("/timer", body); c != want {
			t.Fatalf("%s: %d", body, c)
		}
	}
	if post("/timer", `{"seconds":60}`); !lastSaid(&a.island).Timer.Runs {
		t.Fatal("it doesn't run")
	}
	post("/timer", `{"run":false}`)
	one := lastSaid(&a.island).Timer
	time.Sleep(30 * time.Millisecond)
	post("/timer", `{"run":false}`)
	if two := lastSaid(&a.island).Timer; two.Runs || two.Left != one.Left || two.Left < 59000 {
		t.Fatalf("paused: %+v %+v", one, two)
	}
	post("/timer", `{"run":true}`)
	a.setTimer(40 * time.Millisecond)
	time.Sleep(150 * time.Millisecond)
	if s := lastSaid(&a.island).Timer; s == nil || !s.Done || s.Runs {
		t.Fatalf("up: %+v", s)
	}
	post("/timer", `{"seconds":0}`)
	if lastSaid(&a.island).Timer != nil {
		t.Fatal("it stays")
	}
}

func TestOwnNotification(t *testing.T) {
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "c.json")))
	if c, _ := ask(a.settingsHandler(), "POST", "/notify", "8778", "{}"); c != 409 {
		t.Fatal("without the helper", c)
	}
	out := &written{}
	a.island.orders = out
	if c, b := ask(a.settingsHandler(), "POST", "/notify", "8778", `{"title":"Claude says","text":"<b> & hello"}`); c != 200 || !strings.Contains(out.String(), `"do":"toast"`) || !strings.Contains(out.String(), "Claude says") {
		t.Fatal(c, b, out.String())
	}
	if c, _ := ask(a.settingsHandler(), "POST", "/notify", "8778", `{"title":""}`); c != 400 {
		t.Fatal("empty", c)
	}
	if c, _ := ask(a.deckHandler(), "POST", "/notify", "8777", `{}`); c == 200 {
		t.Fatal("the tablet can write notifications")
	}
	// Windows doesn't always know who that was.
	for n, id := range []string{ownApp, ""} {
		a.island.hear(peekLine{Note: &peekNote{ID: uint32(n + 1), AppID: id, Title: "Claude says", At: 5}})
	}
	a.island.hear(peekLine{Note: &peekNote{ID: 9, Title: "Something else", At: 1}})
	a.island.tell(IslandSettings{})
	if s := lastSaid(&a.island).Notes; len(s) != 3 || s[0].App != "Perch" || s[1].App != "Perch" || s[0].Icon != "/static/perch.png" || s[2].App != "Windows" {
		t.Fatalf("%+v", s)
	}
	if x := toastXML(`<a> & "b"`, "é"); strings.Contains(x, "<a>") || !strings.Contains(x, "&lt;a&gt; &amp;") {
		t.Fatal(x)
	}
}

func TestIconSheet(t *testing.T) {
	// A picture made smaller keeps its colours and doesn't get a dark rim where it is see-through.
	src := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	draw.Draw(src, image.Rect(0, 0, 101, 100), image.NewUniform(color.NRGBA{250, 120, 10, 255}), image.Point{}, draw.Src)
	got := resize(src, 28, 14)
	if c := got.NRGBAAt(3, 7); c != (color.NRGBA{250, 120, 10, 255}) {
		t.Fatalf("inside: %v", c)
	}
	if c := got.NRGBAAt(14, 7); c.A == 0 || c.A == 255 || c.R < 245 || c.G < 115 || c.G > 125 {
		t.Fatalf("at the edge: %v", c)
	}
	if c := got.NRGBAAt(25, 7); c.A != 0 {
		t.Fatalf("outside: %v", c)
	}
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "c.json")))
	a.icons = map[string][]byte{}
	keys := a.cfg.get().Keys
	for i := range keys {
		keys[i] = Key{}
	}
	keys[0], keys[17], keys[2] = Key{"open", "red", "Red"}, Key{"open", "blue", "Blue"}, Key{"action", "lock", "Lock"}
	_ = a.cfg.update(func(c *Config) { c.Keys = keys })
	a.icons["red"], a.icons["blue"] = asPNG(plain(32, 32, color.NRGBA{255, 0, 0, 255})), asPNG(plain(256, 256, color.NRGBA{0, 0, 255, 255}))
	r := httptest.NewRequest("GET", "/icon/sheet/keys/1.json", nil)
	r.Host = "localhost:8777"
	w := httptest.NewRecorder()
	a.deckHandler().ServeHTTP(w, r)
	var d struct {
		Cols, Rows int
		Have       []int
		Name       string
	}
	if json.Unmarshal(w.Body.Bytes(), &d) != nil || d.Cols != 16 || d.Rows != 2 || d.Have[0] != 1 || d.Have[17] != 1 || d.Have[2] != 0 || d.Name == "" {
		t.Fatalf("%s", w.Body)
	}
	s := a.sheetFor("keys")
	img, err := png.Decode(bytes.NewReader(s.png))
	if err != nil {
		t.Fatal(err)
	}
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) }
	if at(28, 28).R != 255 || at(56+28, 56+28).B != 255 || at(3*56+28, 28).A != 0 {
		t.Fatal("the icons are in the wrong places")
	}
	if a.sheetFor("keys") != s {
		t.Fatal("made twice")
	}
	a.mu.Lock()
	a.iconRev++
	a.mu.Unlock()
	if a.sheetFor("keys") == s {
		t.Fatal("a new logo doesn't show")
	}
	if a.sheetFor("else") != nil {
		t.Fatal("unknown sheet")
	}
}

// ico packs one picture without compression, as old sites still do.
func ico(w, h, bits int, at func(x, y int) color.NRGBA) []byte {
	le := binary.LittleEndian
	row, mask := (w*bits+31)/32*4, (w+31)/32*4
	d := make([]byte, 40+row*h+mask*h)
	le.PutUint32(d, 40)
	le.PutUint32(d[4:], uint32(w))
	le.PutUint32(d[8:], uint32(h*2))
	le.PutUint16(d[12:], 1)
	le.PutUint16(d[14:], uint16(bits))
	for y := range h {
		for x := range w {
			c, o := at(x, y), 40+(h-1-y)*row+x*bits/8
			d[o], d[o+1], d[o+2] = c.B, c.G, c.R
			if bits == 32 {
				d[o+3] = c.A
			} else if c.A == 0 {
				d[40+row*h+(h-1-y)*mask+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return pack(w, bits, d)
}
func pack(w, bits int, d []byte) []byte {
	b := make([]byte, 22, 22+len(d))
	copy(b, []byte{0, 0, 1, 0, 1, 0, byte(w), byte(w)})
	binary.LittleEndian.PutUint16(b[12:], uint16(bits))
	binary.LittleEndian.PutUint32(b[14:], uint32(len(d)))
	binary.LittleEndian.PutUint32(b[18:], 22)
	return append(b, d...)
}

func TestIcoFiles(t *testing.T) {
	half := func(x, y int) color.NRGBA {
		if y < 8 {
			return color.NRGBA{200, 30, 60, 255}
		}
		return color.NRGBA{}
	}
	for _, bits := range []int{24, 32} {
		img, err := decodeIcon(ico(16, 16, bits, half))
		if err != nil {
			t.Fatal(bits, err)
		}
		if up, down := color.NRGBAModel.Convert(img.At(3, 2)).(color.NRGBA), color.NRGBAModel.Convert(img.At(3, 12)).(color.NRGBA); up != (color.NRGBA{200, 30, 60, 255}) || down.A != 0 {
			t.Fatalf("%d bits: %v %v", bits, up, down)
		}
	}
	if img, err := decodeIcon(pack(0, 32, asPNG(plain(256, 256, color.White)))); err != nil || img.Bounds().Dx() != 256 {
		t.Fatal("a PNG inside", err)
	}
	// Nothing from the internet may stop the program: cut it off and damage it everywhere.
	good := ico(16, 16, 24, half)
	for n := range good {
		_, _ = decodeIcon(good[:n])
	}
	for n := range 62 {
		for _, v := range []byte{0, 1, 4, 8, 0x7f, 0x80, 0xff} {
			b := bytes.Clone(good)
			b[n] = v
			_, _ = decodeIcon(b)
		}
	}
	if _, err := decodeIcon(asPNG(plain(3000, 10, color.White))); err == nil {
		t.Fatal("not an icon")
	}
}

func TestSiteLogos(t *testing.T) {
	big, mid, small := asPNG(plain(180, 180, color.NRGBA{0, 160, 80, 255})), asPNG(plain(64, 64, color.NRGBA{0, 0, 255, 255})), ico(16, 16, 32, func(x, y int) color.NRGBA { return color.NRGBA{9, 9, 9, 255} })
	var asked []string
	files := map[string]string{
		"/phone/":        `<html><head><LINK REL="shortcut icon" href=/tiny.ico><link rel='apple-touch-icon' sizes="180x180" href="../big.png?a=1&amp;b=2"><link rel="icon" type="image/svg+xml" href="/logo.svg" sizes="any">`,
		"/app/":          `<base href="/files/"><link rel="manifest" href="m.json">`,
		"/files/m.json":  `{"icons":[{"src":"mid.png","sizes":"64x64"},{"src":"none.png","sizes":"512x512"},{"src":"huge.png","sizes":"2000x2000"}]}`,
		"/files/mid.png": string(mid),
		"/plain/":        `<p>Nothing here</p>`,
		"/big.png":       string(big),
		"/logo.svg":      `<svg/>`,
		"/service/":      string(mid),
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if f, ok := files[r.URL.Path]; ok {
			_, _ = w.Write([]byte(f))
			return
		}
		http.NotFound(w, r)
	}))
	defer s.Close()
	look := func(path, service string) (image.Image, string, error) {
		u, _ := url.Parse(s.URL + path)
		return fetchSiteIcon(s.Client(), u, service)
	}
	if img, from, err := look("/phone/", ""); err != nil || img.Bounds().Dx() != 180 || !strings.HasSuffix(from, "/big.png") {
		t.Fatal("the logo for phones", from, err)
	}
	if strings.Contains(strings.Join(asked, " "), "svg") {
		t.Fatal("asked for something it can't read")
	}
	if img, from, err := look("/app/", ""); err != nil || img.Bounds().Dx() != 64 || !strings.HasSuffix(from, "/files/mid.png") {
		t.Fatal("from the app description", from, err)
	}
	if _, _, err := look("/plain/", ""); err == nil {
		t.Fatal("found one where there is none")
	}
	files["/favicon.ico"] = string(small)
	if img, from, err := look("/plain/", ""); err != nil || img.Bounds().Dx() != 16 || !strings.HasSuffix(from, "/favicon.ico") {
		t.Fatal("the old address", from, err)
	}
	asked = nil
	if _, _, err := look("/blocked/", s.URL+"/service/?u="); err != nil || strings.Contains(strings.Join(asked, " "), "service") {
		t.Fatal("an address in the home network went to the service", asked)
	}
	for h, want := range map[string]bool{"router": true, "192.168.1.1": true, "::1": true, "nas.local": true, "github.com": false, "www.example.com": false} {
		if privateHost(h) != want {
			t.Fatal(h)
		}
	}
	// It is fetched once, kept, and the tablet hears about it.
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "c.json")))
	a.iconDir = filepath.Join(t.TempDir(), "icons")
	if a.siteIcon(s.URL+"/phone/") != nil {
		t.Fatal("too early")
	}
	for n := 0; n < 100 && a.siteIcon(s.URL+"/phone") == nil; n++ {
		time.Sleep(20 * time.Millisecond)
	}
	b := a.siteIcon(s.URL + "/phone/")
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Dx() != siteIconSide {
		t.Fatal("kept", err)
	}
	if _, _, _, al := img.At(1, 1).RGBA(); al != 0 {
		t.Fatal("no round corners")
	}
	if l, _ := os.ReadDir(a.iconDir); len(l) != 1 {
		t.Fatal(l)
	}
	time.Sleep(50 * time.Millisecond)
	a.mu.Lock()
	rev := a.iconRev
	a.mu.Unlock()
	if rev != 1 {
		t.Fatal("rev", rev)
	}
	for _, x := range []string{"javascript:alert(1)", "file:///c:/x", "http://", "::"} {
		if a.siteIcon(x) != nil {
			t.Fatal(x)
		}
	}
}
