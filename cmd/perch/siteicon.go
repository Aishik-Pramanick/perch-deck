package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Website keys show the site's own logo. It is fetched from the site once and kept on this PC.

const (
	siteIconSide = 128
	siteIconAge  = 60 * 24 * time.Hour
	iconService  = "https://www.google.com/s2/favicons?sz=128&domain_url=" // for sites that turn programs away
)

var siteClient = &http.Client{Timeout: 12 * time.Second}

// siteIcon returns the kept logo, and fetches it in the background when there is none yet or it is old.
func (a *App) siteIcon(target string) []byte {
	u, err := url.Parse(target)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	place := strings.ToLower(u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/"))
	file := filepath.Join(a.iconDir, "site-"+appCode(place)+".png")
	b, err := os.ReadFile(file)
	st, _ := os.Stat(file)
	if err == nil && time.Since(st.ModTime()) < siteIconAge {
		return b
	}
	a.mu.Lock()
	if a.siteTried == nil {
		a.siteTried = map[string]time.Time{}
	}
	wait := time.Since(a.siteTried[place]) < 10*time.Minute
	if !wait {
		a.siteTried[place] = time.Now()
	}
	a.mu.Unlock()
	if wait || a.iconDir == "" {
		return b
	}
	go func() {
		img, from, err := fetchSiteIcon(siteClient, u, iconService)
		if err != nil {
			log.Printf("logo of %s: %s", u.Host, strings.ReplaceAll(err.Error(), "\n", "; "))
			return
		}
		log.Printf("logo of %s: %dx%d from %s", u.Host, img.Bounds().Dx(), img.Bounds().Dy(), from)
		var out bytes.Buffer
		_ = png.Encode(&out, dressIcon(img))
		_ = os.MkdirAll(a.iconDir, 0o755)
		if err := os.WriteFile(file, out.Bytes(), 0o644); err != nil {
			log.Printf("logo of %s: %v", u.Host, err)
			return
		}
		a.mu.Lock()
		delete(a.icons, target)
		a.iconRev++
		a.mu.Unlock()
		a.keysChanged()
	}()
	return b
}

type iconLink struct {
	url  string
	size int
	rank int
}

var (
	linkTag  = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	baseTag  = regexp.MustCompile(`(?is)<base\b[^>]*>`)
	tagValue = regexp.MustCompile(`(?is)([a-z-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

func tagValues(tag string) map[string]string {
	out := map[string]string{}
	for _, m := range tagValue.FindAllStringSubmatch(tag, -1) {
		if k := strings.ToLower(m[1]); out[k] == "" {
			out[k] = strings.TrimSpace(html.UnescapeString(m[2] + m[3] + m[4]))
		}
	}
	return out
}

func get(c *http.Client, u string, most int64) ([]byte, *url.URL, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, nil, err
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return nil, nil, errors.New("not a web address")
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,image/png,image/*;q=0.8,*/*;q=0.5")
	req.Header.Set("Accept-Language", "en")
	res, err := c.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, nil, fmt.Errorf("answered %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, most))
	return b, res.Request.URL, err
}

// fetchSiteIcon looks for the largest logo a site offers: the one for phones, its app description, its
// ordinary icons, and at last the two addresses where they have always been.
func fetchSiteIcon(c *http.Client, u *url.URL, service string) (image.Image, string, error) {
	page, at, err := get(c, u.String(), 2<<20)
	var list []iconLink
	if err != nil {
		at = u
	} else {
		if m := baseTag.Find(page); m != nil {
			if b, e := at.Parse(tagValues(string(m))["href"]); e == nil {
				at = b
			}
		}
		for _, m := range linkTag.FindAll(page, 60) {
			v := tagValues(string(m))
			rel, href := strings.Fields(strings.ToLower(v["rel"])), v["href"]
			full, e := at.Parse(href)
			if e != nil || href == "" {
				continue
			}
			size := 0
			for _, s := range strings.Fields(strings.ToLower(v["sizes"])) {
				n, _ := strconv.Atoi(strings.Split(s, "x")[0])
				size = max(size, n)
			}
			switch {
			case slices.Contains(rel, "mask-icon"):
			case slices.Contains(rel, "apple-touch-icon"), slices.Contains(rel, "apple-touch-icon-precomposed"):
				list = append(list, iconLink{full.String(), max(size, 120), 0})
			case slices.Contains(rel, "icon"):
				list = append(list, iconLink{full.String(), size, 1})
			case slices.Contains(rel, "manifest"):
				list = append(list, manifestIcons(c, full.String())...)
			}
		}
	}
	good := func(l iconLink) int { // 96 pixels and more are enough; beyond that, the logo for phones comes first
		n := min(l.size, 96)*10 - l.rank
		if p := strings.ToLower(strings.Split(l.url, "?")[0]); strings.HasSuffix(p, ".svg") || strings.HasPrefix(p, "data:") || strings.HasSuffix(p, ".webp") {
			n -= 10000 // can't be read here
		}
		return n
	}
	slices.SortStableFunc(list, func(a, b iconLink) int { return good(b) - good(a) })
	for _, p := range []string{"/apple-touch-icon.png", "/favicon.ico"} {
		if full, e := at.Parse(p); e == nil {
			list = append(list, iconLink{url: full.String()})
		}
	}
	if service != "" && !privateHost(u.Hostname()) {
		list = append(list, iconLink{url: service + url.QueryEscape(u.Scheme+"://"+u.Host)})
	}
	var best image.Image
	from := ""
	for i, l := range list {
		if i > 11 && i < len(list)-3 || good(l) < -5000 {
			continue
		}
		b, _, e := get(c, l.url, 4<<20)
		if e != nil {
			err = errors.Join(err, e)
			continue
		}
		img, e := decodeIcon(b)
		if e != nil {
			continue
		}
		if n := img.Bounds().Dx(); best == nil || n > best.Bounds().Dx() {
			best, from = img, l.url
			if n >= 90 {
				break
			}
		}
	}
	if best == nil {
		return nil, "", errors.Join(errors.New("no logo found"), err)
	}
	if h, e := url.Parse(from); e == nil {
		from = h.Host + h.Path
	}
	return best, from, nil
}

func privateHost(h string) bool {
	if ip := net.ParseIP(h); ip != nil {
		return true
	}
	return !strings.Contains(h, ".") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".lan") || strings.HasSuffix(h, ".internal") || strings.HasSuffix(h, ".home")
}

func manifestIcons(c *http.Client, u string) []iconLink {
	b, at, err := get(c, u, 1<<20)
	if err != nil {
		return nil
	}
	var m struct {
		Icons []struct{ Src, Sizes, Purpose string }
	}
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	var out []iconLink
	for _, i := range m.Icons {
		full, err := at.Parse(i.Src)
		n, _ := strconv.Atoi(strings.Split(strings.ToLower(i.Sizes), "x")[0])
		if err != nil || i.Src == "" || n > 600 || strings.Contains(i.Purpose, "monochrome") {
			continue
		}
		rank := 2
		if i.Purpose == "maskable" {
			rank = 3
		}
		out = append(out, iconLink{full.String(), n, rank})
	}
	return out
}

func decodeIcon(b []byte) (image.Image, error) {
	if len(b) > 22 && b[0] == 0 && b[1] == 0 && b[2] == 1 && b[3] == 0 {
		return decodeICO(b)
	}
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if c.Width < 8 || c.Height < 8 || c.Width > 2048 || c.Height > 2048 {
		return nil, errors.New("not the size of an icon")
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}

// decodeICO takes the largest picture out of a .ico file.
func decodeICO(b []byte) (image.Image, error) {
	u16 := func(p int) int { return int(binary.LittleEndian.Uint16(b[p:])) }
	u32 := func(p int) int { return int(int32(binary.LittleEndian.Uint32(b[p:]))) }
	n, best, area := u16(4), -1, 0
	for i := range min(n, 30) {
		e := 6 + i*16
		if e+16 > len(b) {
			break
		}
		w := int(b[e])
		if w == 0 {
			w = 256
		}
		if v := w*1000 + u16(e+6); v > area {
			best, area = e, v
		}
	}
	if best < 0 {
		return nil, errors.New("an empty icon file")
	}
	size, at := u32(best+8), u32(best+12)
	if size < 40 || at < 0 || at+size > len(b) || at+size < at {
		return nil, errors.New("a damaged icon file")
	}
	d := b[at : at+size]
	if bytes.HasPrefix(d, []byte("\x89PNG")) {
		return decodeIcon(d)
	}
	b = d
	head, w, h, bits := u32(0), u32(4), u32(8)/2, u16(14)
	if head < 40 || head > 200 || w < 1 || h < 1 || w > 256 || h > 256 || u32(16) != 0 {
		return nil, errors.New("an unusual icon file")
	}
	colors := 0
	if bits <= 8 {
		if colors = u32(32); colors <= 0 || colors > 256 {
			colors = 1 << bits
		}
	}
	palette, row, mask := head, (w*bits+31)/32*4, (w+31)/32*4
	data := palette + colors*4
	if bits != 1 && bits != 4 && bits != 8 && bits != 24 && bits != 32 || data+row*h > len(b) {
		return nil, errors.New("an unusual icon file")
	}
	img, clear := image.NewNRGBA(image.Rect(0, 0, w, h)), true
	for y := range h {
		line := b[data+(h-1-y)*row:]
		for x := range w {
			c := color.NRGBA{A: 255}
			switch bits {
			case 24:
				c.B, c.G, c.R = line[x*3], line[x*3+1], line[x*3+2]
			case 32:
				c.B, c.G, c.R, c.A = line[x*4], line[x*4+1], line[x*4+2], line[x*4+3]
			default:
				i := int(line[x*bits/8]) >> (8 - bits - x*bits%8) & (1<<bits - 1)
				if p := palette + i*4; i < colors {
					c.B, c.G, c.R = b[p], b[p+1], b[p+2]
				}
			}
			clear = clear && c.A == 0
			img.SetNRGBA(x, y, c)
		}
	}
	if bits < 32 || clear { // the shape is in a mask behind the picture
		m := data + row*h
		for y := range h {
			for x := range w {
				p := m + (h-1-y)*mask + x/8
				o := img.PixOffset(x, y) + 3
				img.Pix[o] = 255
				if p < len(b) && b[p]>>(7-x%8)&1 == 1 {
					img.Pix[o] = 0
				}
			}
		}
	}
	return img, nil
}

// dressIcon makes a site's logo look like an app's: full squares get round corners, and small ones a tile.
func dressIcon(src image.Image) image.Image {
	const n = siteIconSide
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	b := src.Bounds()
	if b.Dx() < 60 {
		for i := range out.Pix {
			out.Pix[i] = 255
		}
		in := (n - n*56/100) / 2
		small := image.NewNRGBA(out.Rect)
		fitInto(small, image.Rect(in, in, n-in, n-in), src)
		for i := 0; i < len(small.Pix); i += 4 {
			a := int(small.Pix[i+3])
			for c := range 3 {
				out.Pix[i+c] = uint8((int(small.Pix[i+c])*a + 255*(255-a)) / 255)
			}
		}
		roundCorners(out)
		return out
	}
	fitInto(out, out.Rect, src)
	solid := 0
	for _, p := range [][2]int{{b.Min.X, b.Min.Y}, {b.Max.X - 1, b.Min.Y}, {b.Min.X, b.Max.Y - 1}, {b.Max.X - 1, b.Max.Y - 1}} {
		if _, _, _, a := src.At(p[0], p[1]).RGBA(); a > 0xF000 {
			solid++
		}
	}
	if solid == 4 {
		roundCorners(out)
	}
	return out
}

func roundCorners(img *image.NRGBA) {
	n := img.Rect.Dx()
	r := float64(n) * .225
	for y := range n {
		for x := range n {
			dx, dy := max(r-float64(x)-.5, float64(x)+.5-(float64(n)-r), 0), max(r-float64(y)-.5, float64(y)+.5-(float64(n)-r), 0)
			if dx == 0 || dy == 0 {
				continue
			}
			d := r - hypot(dx, dy) + .5
			if o := img.PixOffset(x, y) + 3; d < 1 {
				img.Pix[o] = uint8(float64(img.Pix[o]) * max(0, d))
			}
		}
	}
}
