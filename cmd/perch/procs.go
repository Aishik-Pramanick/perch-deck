package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// Proc is one program's share of the whole processor.
type Proc struct {
	PID    int
	Parent int
	Name   string
	CPU    float64
}

// Recorder keeps the last minutes of CPU use and writes them down once the CPU has stayed high, so
// the cause can still be found after it has gone.
type Recorder struct {
	path    string
	lines   []string
	detail  map[int]string
	run     int // seconds high in a row
	calm    int
	open    bool
	pending bool
	about   func(Proc) string
}

const highCPU = 15.0

func newRecorder(path string) *Recorder { return &Recorder{path: path, detail: map[int]string{}} }

func (r *Recorder) add(now time.Time, total float64, idle int, all []Proc) {
	taskmgr, sum := false, 0.0
	for _, p := range all {
		sum += p.CPU
		taskmgr = taskmgr || strings.EqualFold(p.Name, "taskmgr.exe")
	}
	top := topProcs(all, 5)
	var b strings.Builder
	fmt.Fprintf(&b, "%s  cpu %3.0f%%  away %4ds  taskmgr %-6s", now.Format("15:04:05"), total, idle, map[bool]string{true: "open", false: "closed"}[taskmgr])
	for _, p := range top {
		if p.CPU >= 0.5 {
			fmt.Fprintf(&b, "  %s(%d) %.1f", p.Name, p.PID, p.CPU)
		}
	}
	if gap := total - sum; gap > 4 {
		fmt.Fprintf(&b, "  [not in the process list: %.1f]", gap)
	}
	r.lines = append(r.lines, b.String())
	if len(r.lines) > 1800 {
		r.lines = append(r.lines[:0:0], r.lines[300:]...)
	}

	if total >= highCPU {
		r.run, r.calm = r.run+1, 0
	} else {
		r.run, r.calm = 0, r.calm+1
	}
	if r.run == 5 && !r.open {
		r.open = true
	}
	if r.open {
		for _, p := range top {
			if p.CPU >= 2 && r.detail[p.PID] == "" && r.about != nil {
				r.detail[p.PID] = r.about(p)
				r.pending = true
			}
		}
		r.pending = r.pending || len(r.lines)%10 == 0
	}
	if r.open && r.calm >= 45 {
		r.open, r.pending = false, true
	}
	if r.pending {
		r.pending = false
		r.save()
	}
}

func (r *Recorder) save() {
	var b strings.Builder
	b.WriteString("Perch CPU record. Each line is one second; numbers after a name are its share of the whole processor.\r\n\r\nPrograms seen while the CPU was high:\r\n")
	var ids []int
	for id := range r.detail {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		b.WriteString(r.detail[id] + "\r\n")
	}
	b.WriteString("\r\n" + strings.Join(r.lines, "\r\n") + "\r\n")
	_ = os.WriteFile(r.path, []byte(b.String()), 0o600)
}

func topProcs(all []Proc, n int) []Proc {
	s := append([]Proc(nil), all...)
	sort.Slice(s, func(i, j int) bool { return s[i].CPU > s[j].CPU })
	return s[:min(n, len(s))]
}

// busiest adds up programs that run as many processes, like browsers, and names the largest.
func busiest(all []Proc) (string, float64) {
	sum, name := map[string]float64{}, ""
	for _, p := range all {
		sum[p.Name] += p.CPU
		if name == "" || sum[p.Name] > sum[name] {
			name = p.Name
		}
	}
	return name, sum[name]
}
