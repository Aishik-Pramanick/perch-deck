package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iidMediaStatics = guid("{2050C4EE-11A0-57DE-AED7-C97C70338245}")
	iidNoteStatics  = guid("{FF6123CF-4386-4AA3-B73D-B804E5B63B23}")
	iidToastStatics = guid("{50AC103F-D235-4598-BBEF-98FE4D1A3AD4}")
	iidToastFactory = guid("{04124B20-82C6-4229-B109-FD9ED4662B53}")
	iidXML          = guid("{F7F3A506-1E87-42D6-BCFB-B8C809FA5494}")
	iidXMLIO        = guid("{6CD0E74E-EE65-4489-9EBF-CA43E87BA637}")
)

var peekOut struct {
	sync.Mutex
	w *json.Encoder
}

func tellPeek(l peekLine) {
	peekOut.Lock()
	defer peekOut.Unlock()
	if peekOut.w.Encode(l) != nil {
		os.Exit(0) // Perch is gone
	}
}

// runPeek is the helper's whole life. It ends when Perch closes its line.
func runPeek() {
	peekOut.w = json.NewEncoder(os.Stdout)
	media, notes := make(chan peekOrder, 8), make(chan peekOrder, 8)
	var wantMedia, wantNotes atomic.Bool
	go peekAtMedia(media, &wantMedia)
	go peekAtNotes(notes, &wantNotes)
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var o peekOrder
		if json.Unmarshal(in.Bytes(), &o) != nil {
			continue
		}
		to := media
		switch o.Do {
		case "media":
			wantMedia.Store(o.On)
			continue
		case "notes":
			wantNotes.Store(o.On)
			continue
		case "dismiss":
			to = notes
		case "toast":
			go func() {
				if err := showToast(o.Title, o.Text); err != nil {
					tellPeek(peekLine{Log: "own notification: " + err.Error()})
				}
			}()
			continue
		}
		select {
		case to <- o:
		default:
		}
	}
}

// ---- Perch's own notifications ----

// showToast shows an ordinary Windows notification. Windows wants to know the name and icon beforehand.
func showToast(title, text string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, _, _ = pRoInit.Call(1)
	facts := map[string]string{"DisplayName": "Perch"}
	if dir, err := os.UserConfigDir(); err == nil {
		icon := filepath.Join(dir, oldName, "perch.png")
		if b, err := webFS.ReadFile("web/perch.png"); err == nil && os.WriteFile(icon, b, 0o644) == nil {
			facts["IconUri"] = icon
		}
	}
	for k, v := range facts {
		u := windows.StringToUTF16(v)
		_, _, _ = pRegSet.Call(uintptr(windows.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(utf16(`Software\Classes\AppUserModelId\`+ownApp))), uintptr(unsafe.Pointer(utf16(k))),
			1, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)*2))
	}

	io, err := newObject("Windows.Data.Xml.Dom.XmlDocument", iidXMLIO)
	if err != nil {
		return err
	}
	defer release(io)
	s := newHString(toastXML(title, text))
	defer dropHString(s)
	if err := hrErr(call(io, 6, s)); err != nil {
		return err
	}
	doc, err := rtObject(io, 0, uintptr(unsafe.Pointer(iidXML)))
	if err != nil {
		return err
	}
	defer release(doc)
	f, err := factory("Windows.UI.Notifications.ToastNotification", iidToastFactory)
	if err != nil {
		return err
	}
	defer release(f)
	toast, err := rtObject(f, 6, uintptr(doc))
	if err != nil {
		return err
	}
	defer release(toast)
	m, err := factory("Windows.UI.Notifications.ToastNotificationManager", iidToastStatics)
	if err != nil {
		return err
	}
	defer release(m)
	id := newHString(ownApp)
	defer dropHString(id)
	n, err := rtObject(m, 7, id)
	if err != nil {
		return err
	}
	defer release(n)
	if why := int32(rtInt(n, 8)); why != 0 {
		tellPeek(peekLine{Log: fmt.Sprintf("own notification: Windows has them turned off for Perch (%d)", why)})
	}
	return hrErr(call(n, 6, uintptr(toast)))
}

// ---- what is playing ----

const secondsTo1970 = 11644473600

func peekAtMedia(orders chan peekOrder, want *atomic.Bool) {
	runtime.LockOSThread()
	_, _, _ = pRoInit.Call(1)
	var manager unsafe.Pointer
	var last peekMedia
	var art, artOf, before string // the cover, the piece it belongs to, and the cover of the one before
	var artTill time.Time
	quiet, said := true, ""
	tick := 700 * time.Millisecond
	hurry := time.Time{} // after a button, look more often
	for {
		var o *peekOrder
		select {
		case x := <-orders:
			o = &x
			hurry = time.Now().Add(1200 * time.Millisecond)
		case <-time.After(tick):
		}
		tick = 700 * time.Millisecond
		if time.Now().Before(hurry) {
			tick = 120 * time.Millisecond
		}
		if !want.Load() {
			if !quiet {
				quiet, last = true, peekMedia{}
				tellPeek(peekLine{Quiet: true})
			}
			continue
		}
		if manager == nil {
			f, err := factory("Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager", iidMediaStatics)
			if err == nil {
				var op unsafe.Pointer
				op, err = rtObject(f, 6)
				manager, err = await(op, err, 5*time.Second)
				release(f)
			}
			if err != nil {
				manager = nil
				if s := "media: " + err.Error(); s != said {
					said = s
					tellPeek(peekLine{Log: s})
				}
				tick = 20 * time.Second
				continue
			}
			tellPeek(peekLine{Log: "media: ready"})
		}
		s := pickSession(manager)
		if s == nil {
			if !quiet {
				quiet, last = true, peekMedia{}
				tellPeek(peekLine{Quiet: true})
			}
			continue
		}
		if o != nil {
			orderSession(s, *o)
		}
		m, thumb, err := readSession(s)
		release(s)
		if err != nil || (m.Title == "" && m.Artist == "") {
			if thumb != nil {
				release(thumb)
			}
			if err == nil && !quiet { // an app that says nothing about what it plays
				quiet, last = true, peekMedia{}
				tellPeek(peekLine{Quiet: true})
			}
			continue
		}
		piece := m.App + "\n" + m.Title + "\n" + m.Artist
		if piece != artOf {
			artOf, before, art, artTill = piece, art, "", time.Now().Add(6*time.Second)
		}
		if thumb != nil {
			// Players often send the new cover a moment after the new title, so the old one isn't trusted at once.
			if art == "" && time.Now().Before(artTill) {
				if b, err := readAll(thumb, 6<<20); err == nil && len(b) > 0 {
					h := sha256.Sum256(b)
					name := hex.EncodeToString(h[:8])
					if name != before || time.Until(artTill) < 4*time.Second {
						art = name
						tellPeek(peekLine{Art: name, Data: b})
					}
				}
			}
			release(thumb)
		}
		m.Art = art
		if quiet || mediaMoved(last, m) {
			quiet, last = false, m
			tellPeek(peekLine{Media: &m})
		}
	}
}

// mediaMoved reports whether the tablet has to know. It counts the time itself while something plays.
func mediaMoved(a, b peekMedia) bool {
	where := func(m peekMedia) int64 {
		if m.State != "playing" {
			return m.Pos
		}
		return m.Pos + int64(float64(time.Now().UnixMilli()-m.At)*m.Rate)
	}
	d := where(a) - where(b)
	a.Pos, a.At, b.Pos, b.At = 0, 0, 0, 0
	return a != b || d > 1500 || d < -1500
}

// pickSession prefers something that is playing over what Windows calls the current one.
func pickSession(manager unsafe.Pointer) unsafe.Pointer {
	state := func(s unsafe.Pointer) int32 {
		info, err := rtObject(s, 9)
		if err != nil {
			return 0
		}
		defer release(info)
		return int32(rtInt(info, 7))
	}
	const playing = 4
	cur, _ := rtObject(manager, 6)
	if cur != nil && state(cur) == playing {
		return cur
	}
	if list, err := rtObject(manager, 7); err == nil {
		var found unsafe.Pointer
		eachOf(list, 20, func(s unsafe.Pointer) bool {
			if state(s) != playing {
				return true
			}
			call(s, 1) // keep it
			found = s
			return false
		})
		release(list)
		if found != nil {
			if cur != nil {
				release(cur)
			}
			return found
		}
	}
	return cur
}

func readSession(s unsafe.Pointer) (m peekMedia, thumb unsafe.Pointer, err error) {
	m.App, m.Rate = rtText(s, 6), 1
	info, err := rtObject(s, 9)
	if err != nil {
		return m, nil, err
	}
	switch int32(rtInt(info, 7)) {
	case 4:
		m.State = "playing"
	case 5, 2:
		m.State = "paused"
	default: // closed, opened or stopped
		release(info)
		return m, nil, nil
	}
	if c, err := rtObject(info, 6); err == nil {
		m.Next, m.Prev, m.Seek = rtFlag(c, 12), rtFlag(c, 13), rtFlag(c, 20)
		release(c)
	}
	if r, err := rtObject(info, 10); err == nil { // a boxed number
		v := new(float64)
		if hrErr(call(r, 6, uintptr(unsafe.Pointer(v)))) == nil && *v > 0 && *v < 20 {
			m.Rate = *v
		}
		release(r)
	}
	release(info)
	if t, err := rtObject(s, 8); err == nil {
		start := rtInt(t, 6)
		m.End, m.Pos = (rtInt(t, 7)-start)/10000, (rtInt(t, 10)-start)/10000
		m.At = rtInt(t, 11)/10000 - secondsTo1970*1000
		release(t)
	}
	if now := time.Now().UnixMilli(); m.At <= 0 || m.At > now+5000 || now-m.At > 24*3600*1000 {
		m.At = now
	}
	m.Pos, m.End = max(0, m.Pos), max(0, m.End)
	op, err := rtObject(s, 7)
	p, err := await(op, err, 3*time.Second)
	if err != nil {
		return m, nil, err
	}
	defer release(p)
	m.Title, m.Artist = short(rtText(p, 6), 160), short(rtText(p, 9), 120)
	if m.Artist == "" {
		m.Artist = short(rtText(p, 8), 120)
	}
	thumb, _ = rtObject(p, 15)
	return m, thumb, nil
}

func orderSession(s unsafe.Pointer, o peekOrder) {
	var op unsafe.Pointer
	var err error
	switch o.Do {
	case "toggle":
		op, err = rtObject(s, 20)
	case "next":
		op, err = rtObject(s, 16)
	case "prev":
		op, err = rtObject(s, 17)
	case "seek":
		var start int64
		if t, e := rtObject(s, 8); e == nil {
			start = rtInt(t, 6)
			release(t)
		}
		op, err = rtObject(s, 24, uintptr(start+o.Ms*10000))
	default:
		return
	}
	if err == nil {
		err = settled(op, 2*time.Second)
		release(op)
	}
	if err != nil {
		tellPeek(peekLine{Log: fmt.Sprintf("media %s: %v", o.Do, err)})
	}
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// ---- notifications ----

func peekAtNotes(orders chan peekOrder, want *atomic.Bool) {
	runtime.LockOSThread()
	_, _, _ = pRoInit.Call(1)
	var l unsafe.Pointer
	said, first := "", true
	seen := map[uint32]bool{}
	access := func(s string) {
		if s != said {
			said = s
			tellPeek(peekLine{Access: s})
		}
	}
	wait := time.Second
	for {
		var o *peekOrder
		select {
		case x := <-orders:
			o = &x
		case <-time.After(wait):
		}
		wait = 1500 * time.Millisecond
		if o != nil && l != nil {
			call(l, 13, uintptr(o.ID))
			wait = 200 * time.Millisecond
			continue
		}
		if !want.Load() {
			continue
		}
		if l == nil {
			f, err := factory("Windows.UI.Notifications.Management.UserNotificationListener", iidNoteStatics)
			if err == nil {
				l, err = rtObject(f, 6)
				release(f)
			}
			if err != nil {
				l = nil
				access("missing: " + err.Error())
				wait = time.Minute
				continue
			}
			if op, err := rtObject(l, 6); err == nil { // Windows may ask the person once
				if err := settled(op, 2*time.Minute); err != nil {
					tellPeek(peekLine{Log: "notifications: " + err.Error()})
				}
				release(op)
			}
		}
		if s := int32(rtInt(l, 7)); s != 1 {
			access(map[int32]string{0: "not allowed yet", 2: "denied"}[s])
			wait = 15 * time.Second
			continue
		}
		op, err := rtObject(l, 10, 1)
		list, err := await(op, err, 5*time.Second)
		if err != nil {
			if !errors.Is(err, errNothing) {
				access("failed: " + err.Error())
			}
			wait = 10 * time.Second
			continue
		}
		access("allowed")
		here := map[uint32]bool{}
		var fresh []peekNote
		eachOf(list, 200, func(n unsafe.Pointer) bool {
			id := uint32(rtInt(n, 8))
			here[id] = true
			if !seen[id] {
				seen[id] = true
				if x, ok := readNote(n); ok {
					x.ID, x.Old = id, first
					fresh = append(fresh, x)
				}
			}
			return true
		})
		release(list)
		var gone []uint32
		for id := range seen {
			if !here[id] {
				delete(seen, id)
				gone = append(gone, id)
			}
		}
		if gone != nil {
			tellPeek(peekLine{Gone: gone})
		}
		for i := range fresh {
			tellPeek(peekLine{Note: &fresh[i]})
		}
		first = false
	}
}

func readNote(n unsafe.Pointer) (x peekNote, ok bool) {
	x.At = rtInt(n, 9)/10000 - secondsTo1970*1000
	if app, err := rtObject(n, 7); err == nil {
		x.AppID = rtText(app, 7)
		if d, err := rtObject(app, 8); err == nil {
			x.App = short(rtText(d, 6), 60)
			release(d)
		}
		release(app)
	}
	note, err := rtObject(n, 6)
	if err != nil {
		return x, false
	}
	defer release(note)
	v, err := rtObject(note, 8)
	if err != nil {
		return x, false
	}
	defer release(v)
	kind := newHString("ToastGeneric")
	defer dropHString(kind)
	b, err := rtObject(v, 9, kind)
	if err != nil { // older kinds: take the first there is
		if all, e := rtObject(v, 8); e == nil {
			eachOf(all, 1, func(o unsafe.Pointer) bool { call(o, 1); b = o; return false })
			release(all)
		}
	}
	if b == nil {
		return x, false
	}
	defer release(b)
	var lines []string
	if t, err := rtObject(b, 11); err == nil {
		eachOf(t, 6, func(o unsafe.Pointer) bool {
			if s := rtText(o, 6); strings.TrimSpace(s) != "" {
				lines = append(lines, s)
			}
			return true
		})
		release(t)
	}
	if len(lines) == 0 {
		return x, false
	}
	x.Title, x.Text = short(lines[0], 120), short(strings.Join(lines[1:], "  "), 260)
	return x, true
}
