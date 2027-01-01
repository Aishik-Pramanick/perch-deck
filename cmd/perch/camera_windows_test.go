package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/jpeg"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The pipe between Perch and the camera that Windows loads. TRY_CAMERA is a program that looks through it.
func TestCameraPipe(t *testing.T) {
	if os.Getenv("ON_WINDOWS") == "" {
		t.Skip("only by hand")
	}
	anyMayUsePipe = true
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "config.json")))
	go a.servePipe()
	for range 3 {
		go hearCamera()
	}
	done := make(chan struct{})
	defer close(done)
	go func() { // the tablet
		for k := 0; ; k++ {
			p := card(camW, camH)
			for i := range p.Y[:camW] {
				p.Y[i] = byte(20 + k%200)
			}
			var j bytes.Buffer
			_ = jpeg.Encode(&j, p, &jpeg.Options{Quality: 82})
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
				a.eye.show(j.Bytes(), 0)
			}
		}
	}()
	var f *os.File
	var err error
	for range 40 {
		if f, err = os.OpenFile(cameraPipe, os.O_RDWR, 0); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(f, "V 0 NV12\n"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		var h [4]uint32
		if err := binary.Read(f, binary.LittleEndian, &h); err != nil || h != [4]uint32{0x31464350, camW, camH, camBytes} {
			t.Fatal(h, err)
		}
		b := make([]byte, camBytes)
		if _, err := io.ReadFull(f, b); err != nil || b[100*camW+100] < 215 {
			t.Fatal(err, "the light corner isn't light")
		}
	}
	a.eye.mu.Lock()
	n := len(a.eye.users)
	a.eye.mu.Unlock()
	if n != 1 {
		t.Error(n, "look")
	}
	f.Close()
	time.Sleep(camLinger + time.Second)
	a.eye.mu.Lock()
	n = len(a.eye.users)
	a.eye.mu.Unlock()
	if n != 0 {
		t.Error("it still runs after everybody left")
	}
	if try := os.Getenv("TRY_CAMERA"); try != "" {
		dll := filepath.Join(t.TempDir(), "perchcam.dll")
		if err := os.WriteFile(dll, cameraDLL, 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(try, dll, "x").CombinedOutput()
		t.Logf("%s%v", out, err)
	}
	if to := cameraFile(); !strings.HasSuffix(to, ".dll") || !strings.Contains(to, `\Perch\perchcam-`) {
		t.Error(to)
	}
	t.Log("ready before:", cameraReady())
	if err := installCamera(); err != nil {
		t.Error(err)
	}
	if !cameraReady() {
		t.Error("the camera isn't there after adding it to", cameraFile())
	}
	_ = os.Remove(cameraFile())
	tellCameras()
	t.Log("cable:", micCable(), "| adding it here:", a.addCamera())
}

// The tablet's microphone, played into the first output there is instead of a virtual cable.
func TestMicPlays(t *testing.T) {
	if os.Getenv("ON_WINDOWS") == "" {
		t.Skip("only by hand")
	}
	all, err := soundOutputs()
	if err != nil || len(all) == 0 {
		t.Skip("no output: ", err)
	}
	cables = []string{all[0].Name}
	in := make(chan []int16, 12)
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	go func() {
		next := time.Now()
		for k := 0; ctx.Err() == nil; {
			s := make([]int16, micBlock)
			for i := range s {
				s[i] = int16(12000 * math.Sin(2*math.Pi*440*float64(k)/micRate))
				k++
			}
			in <- s
			next = next.Add(10 * time.Millisecond)
			time.Sleep(time.Until(next))
		}
	}()
	playInto(ctx, in)
	t.Log("listens now:", whoListens(), "| cable:", micCable())
}
