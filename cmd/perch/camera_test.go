package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// card is a picture with a light and a red corner, so that one can see how it is turned.
func card(w, h int) *image.YCbCr {
	p := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
	for i := range p.Y {
		p.Y[i] = 60
	}
	for i := range p.Cb {
		p.Cb[i], p.Cr[i] = 128, 128
	}
	for y := range h / 4 {
		for x := range w / 4 {
			p.Y[y*p.YStride+x] = 220 // top left
			q := p.COffset(w-1-x, y)
			p.Cr[q] = 230 // top right
		}
	}
	return p
}

func TestPictureForWindows(t *testing.T) {
	out := make([]byte, camBytes)
	light := func(x, y int) byte { return out[y*camW+x] }
	red := func(x, y int) byte { return out[camW*camH+y/2*camW+x&^1+1] }
	const l, r, top, low = 40, camW - 40, 40, camH - 40
	for _, c := range []struct{ w, h, turn, lx, ly, rx, ry int }{
		{camW, camH, 0, l, top, r, top}, {640, 360, 0, l, top, r, top}, {1920, 1080, 0, l, top, r, top},
		{camW, camH, 180, r, low, l, low},
	} {
		nv12(out, card(c.w, c.h), c.turn)
		if light(c.lx, c.ly) != 220 || red(c.rx, c.ry) != 230 || light(camW/2, camH/2) != 60 || red(c.lx, c.ly) != 128 {
			t.Errorf("%+v: light %d, red %d", c, light(c.lx, c.ly), red(c.rx, c.ry))
		}
	}
	// A picture that stands on its side is upright afterwards, with black beside it.
	for _, c := range []struct{ turn, lx, ly, rx, ry int }{{90, 460 + 340, 40, 460 + 340, camH - 40}, {270, 460, camH - 40, 460, 40}} {
		nv12(out, card(camW, camH), c.turn)
		if light(c.lx, c.ly) != 220 || red(c.rx, c.ry) != 230 || light(40, camH/2) != 16 || light(camW-40, 40) != 16 {
			t.Errorf("turned by %d: light %d, red %d, beside it %d", c.turn, light(c.lx, c.ly), red(c.rx, c.ry), light(40, 360))
		}
	}
}

func BenchmarkPicture(b *testing.B) {
	var j bytes.Buffer
	_ = jpeg.Encode(&j, card(camW, camH), &jpeg.Options{Quality: 82})
	var e Eye
	for i := range b.N {
		if _, err := e.flatten(camPicture{j.Bytes(), 0, uint64(i + 1)}); err != nil {
			b.Fatal(err)
		}
	}
}

func TestCameraLine(t *testing.T) {
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "config.json")))
	mux := http.NewServeMux()
	a.eyeRoutes(mux)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	defer srv.Close()
	call := func(path, head string) (net.Conn, string) {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = io.WriteString(c, "GET "+path+" HTTP/1.1\r\nHost: x\r\n"+head+"\r\n")
		first, _ := bufio.NewReader(c).ReadString('\n')
		return c, first
	}
	if c, first := call("/camera/line", ""); !strings.Contains(first, "403") {
		t.Fatal("anyone may be the camera:", first)
	} else {
		c.Close()
	}
	news := a.eye.feed.subscribe()
	last := func() string {
		select {
		case b := <-news:
			return string(b)
		case <-time.After(3 * time.Second):
			return "nothing"
		}
	}
	end := a.lookThrough("Zoom")
	if m := last(); m != `{"cam":"front","mic":false,"who":"Zoom"}` {
		t.Fatal(m)
	}
	c, first := call("/camera/line", "X-PC-Deck: 1\r\n")
	if !strings.Contains(first, "101") {
		t.Fatal(first)
	}
	var j bytes.Buffer
	_ = jpeg.Encode(&j, card(camW, camH), nil)
	packet := append([]byte{'J', 0, 180}, binary.BigEndian.AppendUint32(nil, uint32(j.Len()))...)
	_, _ = c.Write(append(packet, j.Bytes()...))
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	p, ok := a.eye.after(ctx, 0)
	if !ok || p.turn != 180 || p.n != 1 {
		t.Fatal(p.turn, p.n, ok)
	}
	if flat, err := a.eye.flatten(p); err != nil || flat[(camH-40)*camW+camW-40] < 200 {
		t.Fatal(err, "it isn't upright")
	}
	end()
	if m := last(); m != `{"cam":"","mic":false}` {
		t.Fatal(m)
	}
	if _, err := io.Copy(io.Discard, c); err != nil {
		t.Fatal("the line stays open although nobody looks:", err)
	}
}
