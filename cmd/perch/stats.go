package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Disk struct {
	Name  string `json:"name"`
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
}

// Snapshot is what the tablet draws. Pointers are null when a reading isn't available.
type Snapshot struct {
	Seq      int      `json:"seq"` // goes up with each new set of readings
	Time     string   `json:"time"`
	Half     string   `json:"half"` // AM or PM, or nothing with a 24-hour clock
	Date     string   `json:"date"`
	CPU      *float64 `json:"cpu"`
	GPU      *float64 `json:"gpu"`
	Mem      *float64 `json:"mem"`
	MemUsed  uint64   `json:"memUsed"`
	MemTotal uint64   `json:"memTotal"`
	CPUTemp  *float64 `json:"cpuTemp"`
	GPUTemp  *float64 `json:"gpuTemp"`
	Busy     string   `json:"busy"` // the program using most of the processor, when it matters
	Down     *float64 `json:"down"`
	Up       *float64 `json:"up"`
	Disks    []Disk   `json:"disks"`
	Volume   *int     `json:"volume"`
	Muted    bool     `json:"muted"`
	VolumeN  uint32   `json:"volumeN"` // the last change that this volume takes in
	MicMuted *bool    `json:"micMuted"`
	Output   string   `json:"output"` // what the PC plays through
	Tablet   *Battery `json:"tablet"`
}

type Stats struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
	last []byte
	kick chan struct{}
	temp *lhmReader
	hasT bool

	correct func(*Snapshot)
	changes func() uint32 // of the volume
	battery func() *Battery
	rec     *Recorder
}

func newStats() *Stats {
	return &Stats{subs: map[chan []byte]struct{}{}, kick: make(chan struct{}, 1), temp: &lhmReader{}, battery: func() *Battery { return nil }, changes: func() uint32 { return 0 }}
}

func (s *Stats) subscribe() chan []byte {
	ch := make(chan []byte, 1)
	s.mu.Lock()
	if s.last != nil {
		ch <- s.last
	}
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	s.poke()
	return ch
}

func (s *Stats) unsubscribe(ch chan []byte) {
	s.mu.Lock()
	delete(s.subs, ch)
	s.mu.Unlock()
}

// poke asks for a fresh reading now, for example after the volume changed.
func (s *Stats) poke() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Stats) watchers() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.subs)
}

func (s *Stats) cpuTempFound() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hasT
}

// run samples once a second, and only while a screen is watching.
func (s *Stats) run() {
	sm := newSampler()
	sm.rec = s.rec
	tick := time.NewTicker(time.Second)
	n := 0
	var snap Snapshot
	for {
		full := true
		select {
		case <-tick.C:
		case <-s.kick:
			full = n == 0
		}
		if s.watchers() == 0 {
			continue
		}
		if full {
			sm.sample(&snap, n)
			if n%3 == 0 {
				s.temp.read(&snap)
				s.mu.Lock()
				s.hasT = snap.CPUTemp != nil
				s.mu.Unlock()
			}
			n++
			snap.Seq = n
		}
		snap.VolumeN = s.changes() // before the volume is read
		snap.Volume, snap.Muted, snap.MicMuted = audioState()
		if snap.Output = outputName(); s.correct != nil {
			s.correct(&snap)
		}
		snap.Tablet = s.battery()
		b, _ := json.Marshal(&snap)
		s.mu.Lock()
		s.last = b
		for ch := range s.subs {
			select {
			case <-ch: // drop an unread older reading
			default:
			}
			ch <- b
		}
		s.mu.Unlock()
	}
}

// lhmReader takes temperatures from LibreHardwareMonitor's local web server, if it is running.
type lhmReader struct {
	retry time.Time
}

type lhmNode struct {
	Text     string    `json:"Text"`
	Value    string    `json:"Value"`
	Type     string    `json:"Type"`
	SensorID string    `json:"SensorId"`
	Children []lhmNode `json:"Children"`
}

var lhmClient = &http.Client{Timeout: 700 * time.Millisecond, Transport: &http.Transport{Proxy: nil}}
var lhmURL = "http://127.0.0.1:8085/data.json"

func (l *lhmReader) read(s *Snapshot) {
	if time.Now().Before(l.retry) {
		return
	}
	s.CPUTemp = nil
	res, err := lhmClient.Get(lhmURL)
	if err != nil {
		l.retry = time.Now().Add(20 * time.Second)
		return
	}
	defer res.Body.Close()
	var root lhmNode
	if json.NewDecoder(res.Body).Decode(&root) != nil {
		l.retry = time.Now().Add(20 * time.Second)
		return
	}
	cpu, gpu := pickTemps(root)
	s.CPUTemp = cpu
	if s.GPUTemp == nil {
		s.GPUTemp = gpu
	}
}

var numRe = regexp.MustCompile(`-?\d+(?:[.,]\d+)?`)

func pickTemps(root lhmNode) (cpu, gpu *float64) {
	cpuRank, gpuRank := 99, 99
	order := func(text string, names ...string) int {
		for i, n := range names {
			if strings.HasPrefix(text, n) {
				return i
			}
		}
		return 50
	}
	var walk func(n lhmNode)
	walk = func(n lhmNode) {
		id := strings.ToLower(n.SensorID)
		if strings.Contains(id, "/temperature/") {
			if m := numRe.FindString(n.Value); m != "" {
				v, err := strconv.ParseFloat(strings.Replace(m, ",", ".", 1), 64)
				if err == nil && v > 0 && v < 130 {
					switch {
					case strings.Contains(id, "cpu"):
						if r := order(n.Text, "CPU Package", "Core (Tctl/Tdie)", "Core Average", "Core Max"); r < cpuRank && !strings.Contains(n.Text, "Distance") {
							cpuRank, cpu = r, &v
						}
					case strings.Contains(id, "gpu"):
						if r := order(n.Text, "GPU Core", "GPU Hot Spot"); r < gpuRank {
							gpuRank, gpu = r, &v
						}
					}
				}
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	return
}

var chipRe = regexp.MustCompile(`luid_0x[0-9A-Fa-f]+_0x[0-9A-Fa-f]+_phys_\d+`)

// gpuChip takes the graphics chip out of a name like pid_42_luid_0x0_0xC8F5_phys_0_eng_0_engtype_3D.
func gpuChip(counter string) string { return chipRe.FindString(counter) }
