package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// The speed test swipes on the real tablet, as a finger would, and collects how quickly it drew.

func (a *App) speedHeard(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(io.LimitReader(r.Body, 2000))
	var v map[string]any
	if json.Unmarshal(b, &v) == nil {
		s, _ := json.Marshal(v)
		log.Printf("tablet speed: %s", s)
		select {
		case a.speed <- string(s):
		default:
		}
	}
	reply(w, map[string]bool{"ok": true})
}

var gfxLine = regexp.MustCompile(`(?m)^(Total frames rendered|Janky frames|50th percentile|90th percentile|95th percentile|99th percentile|Number Slow UI thread|Number Slow issue draw commands): (.*)$`)

// speedTest runs the steps one after another. The page measures between "on" and "off".
func (a *App) speedTest() (any, error) {
	out := []map[string]string{}
	err := a.link.withTablet(func(serial string) error {
		step := func(name string, input ...string) {
			for len(a.speed) > 0 {
				<-a.speed
			}
			_, _ = shell(serial, "dumpsys", "gfxinfo", tabletPkg, "reset")
			a.measure.send([]byte(fmt.Sprintf(`{"on":true,"name":%q,"at":%d}`, name, time.Now().UnixMilli())))
			time.Sleep(200 * time.Millisecond)
			for _, i := range input {
				_, _ = shell(serial, "input "+i)
				time.Sleep(350 * time.Millisecond)
			}
			a.measure.send([]byte(fmt.Sprintf(`{"on":false,"name":%q,"at":%d}`, name, time.Now().UnixMilli())))
			got := map[string]string{"step": name}
			select {
			case got["page"] = <-a.speed:
			case <-time.After(3 * time.Second):
				got["page"] = "no answer"
			}
			g, _ := shell(serial, "dumpsys", "gfxinfo", tabletPkg)
			var lines []string
			for _, m := range gfxLine.FindAllStringSubmatch(strings.ReplaceAll(g, "\r", ""), 10) {
				lines = append(lines, m[1]+" "+m[2])
			}
			got["screen"] = strings.Join(lines, ", ")
			log.Printf("speed test %s: %s", name, got["screen"])
			out = append(out, got)
		}
		step("rest")
		step("swipe pages", "swipe 750 300 250 300 160", "swipe 250 300 750 300 160", "swipe 750 300 250 300 160", "swipe 250 300 750 300 160")
		step("open all apps", "swipe 500 520 500 250 140")
		step("scroll apps", "swipe 400 650 400 200 160", "swipe 400 650 400 200 160", "swipe 400 200 400 650 160")
		step("close all apps", "tap 70 43")
		step("island", "swipe 640 28 640 28 80", "swipe 640 760 640 760 80")
		return nil
	})
	return out, err
}
