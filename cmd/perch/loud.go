package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"
)

// Loud passes a change of the PC's volume on the moment Windows reports it, so the tablet follows the keys
// of a keyboard without waiting for the next reading. The readings still carry the volume once a second.
type Loud struct {
	feed Feed
	ring chan struct{}

	mu    sync.Mutex
	level int
	muted bool
	n     uint32 // counts the changes, so that the tablet knows an older reading
	at    time.Time
}

// came is called by Windows, on a thread that mustn't wait.
func (l *Loud) came(level int, muted bool) {
	l.mu.Lock()
	l.level, l.muted, l.at = level, muted, time.Now()
	l.n++
	l.mu.Unlock()
	select {
	case l.ring <- struct{}{}:
	default:
	}
}

func (l *Loud) count() uint32 { l.mu.Lock(); defer l.mu.Unlock(); return l.n }

func (a *App) followVolume() {
	go hearVolume(a.loud.came, func() bool { return a.stats.watchers() > 0 })
	for range a.loud.ring {
		volumeSettled()
		a.loud.mu.Lock()
		now, n := Snapshot{Volume: ptr(a.loud.level), Muted: a.loud.muted}, a.loud.n
		a.loud.mu.Unlock()
		a.correct(&now)
		b, _ := json.Marshal(map[string]any{"level": now.Volume, "muted": now.Muted, "n": n})
		a.loud.feed.flash(b)
	}
}

func (a *App) loudRoutes(mux *http.ServeMux) {
	// The tablet answers the first changes once it has drawn them.
	mux.HandleFunc("POST /volume/seen", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			N uint32 `json:"n"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		a.loud.mu.Lock()
		took, same := time.Since(a.loud.at), in.N == a.loud.n
		a.loud.mu.Unlock()
		if same {
			log.Printf("volume: on the tablet within %d ms", took.Milliseconds())
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
