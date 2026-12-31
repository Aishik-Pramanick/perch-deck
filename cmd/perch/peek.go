package main

import (
	"encoding/json"
	"encoding/xml"
	"strings"
)

// The helper is this program once more, started with -peek. It asks Windows what is playing and which
// notifications arrived, and writes that down line by line. If Windows ever trips it up, only the helper
// stops, and it is started again.

type peekMedia struct {
	App    string  `json:"app"`
	Title  string  `json:"title"`
	Artist string  `json:"artist"`
	State  string  `json:"state"` // playing or paused
	Pos    int64   `json:"pos"`   // milliseconds, at the moment At
	End    int64   `json:"end"`
	At     int64   `json:"at"` // Unix milliseconds
	Rate   float64 `json:"rate"`
	Next   bool    `json:"next"`
	Prev   bool    `json:"prev"`
	Seek   bool    `json:"seek"`
	Art    string  `json:"art"` // names the cover, once it is known
}

type peekNote struct {
	ID    uint32 `json:"id"`
	App   string `json:"app"`   // its name
	AppID string `json:"appId"` // what Windows starts it by
	Title string `json:"title"`
	Text  string `json:"text"`
	At    int64  `json:"at"`
	Old   bool   `json:"old"` // it was there before
}

// peekLine is one line from the helper. Only one of the fields is set.
type peekLine struct {
	Media  *peekMedia `json:"media,omitempty"`
	Quiet  bool       `json:"quiet,omitempty"` // nothing is playing
	Art    string     `json:"art,omitempty"`   // the name of a cover, with its picture
	Data   []byte     `json:"data,omitempty"`
	Note   *peekNote  `json:"note,omitempty"`
	Gone   []uint32   `json:"gone,omitempty"`
	Access string     `json:"access,omitempty"` // whether Windows shares notifications
	Log    string     `json:"log,omitempty"`
}

// peekOrder is one line to the helper.
type peekOrder struct {
	Do string `json:"do"` // toggle, next, prev, seek, dismiss, media, notes or toast
	Ms int64  `json:"ms,omitempty"`
	ID uint32 `json:"id,omitempty"`
	On bool   `json:"on,omitempty"`

	Title string `json:"title,omitempty"` // of a notification that Perch itself shows
	Text  string `json:"text,omitempty"`
}

// ownApp is the name under which Windows files Perch's own notifications.
const ownApp = "Perch.Notifications"

func (o peekOrder) line() []byte { b, _ := json.Marshal(o); return append(b, '\n') }

func toastXML(title, text string) string {
	esc := func(s string) string { var b strings.Builder; _ = xml.EscapeText(&b, []byte(s)); return b.String() }
	return `<toast><visual><binding template="ToastGeneric"><text>` + esc(title) + `</text><text>` + esc(text) + `</text></binding></visual></toast>`
}
