package main

import "sync"

// Feed keeps the newest message for every open screen. A slow screen only ever misses older ones.
type Feed struct {
	mu   sync.Mutex
	last []byte
	subs map[chan []byte]struct{}
}

// send reports whether the message differs from the one before.
func (f *Feed) send(b []byte) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if string(b) == string(f.last) {
		return false
	}
	f.last = b
	for ch := range f.subs {
		select {
		case <-ch:
		default:
		}
		ch <- b
	}
	return true
}

// flash sends a message that only counts now. A screen that opens later doesn't get it.
func (f *Feed) flash(b []byte) {
	f.mu.Lock()
	f.last = nil
	f.mu.Unlock()
	f.send(b)
	f.mu.Lock()
	f.last = nil
	f.mu.Unlock()
}

func (f *Feed) subscribe() chan []byte {
	ch := make(chan []byte, 1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subs == nil {
		f.subs = map[chan []byte]struct{}{}
	}
	if f.last != nil {
		ch <- f.last
	}
	f.subs[ch] = struct{}{}
	return ch
}

func (f *Feed) unsubscribe(ch chan []byte) { f.mu.Lock(); delete(f.subs, ch); f.mu.Unlock() }
