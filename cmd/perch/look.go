package main

import (
	"bytes"
	"encoding/json"
	"html"
	"log"
	"net/http"
	"regexp"
	"time"
)

// Look is what the screens need to know about colour. They work out every shade from it themselves.
type Look struct {
	Accent string `json:"accent"` // like #0078d4
	Light  bool   `json:"light"`
}

var defaultLook = Look{Accent: "#0078d4"}

var hexColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

var lookColors = map[string]string{"blue": "#1f62ff", "orange": "#f04a12"}

// currentLook follows Windows unless a colour or mode was chosen in the settings.
func (a *App) currentLook() Look {
	c := a.cfg.get()
	l, ok := windowsLook()
	if !ok || !l.ok() {
		l = defaultLook
	}
	if v := lookColors[c.Color]; v != "" {
		l.Accent = v
	}
	if c.Mode != "" {
		l.Light = c.Mode == "light"
	}
	return l
}

// paintPage writes the colours into the page, so it never shows others first.
func paintPage(page []byte, l Look, memo map[string]string) []byte {
	b, _ := json.Marshal(l)
	m, _ := json.Marshal(memo)
	return bytes.Replace(page, []byte("<html "), []byte(`<html data-look="`+html.EscapeString(string(b))+`" data-memo="`+html.EscapeString(string(m))+`" `), 1)
}

func (l Look) ok() bool { return hexColor.MatchString(l.Accent) }

// watchLook notices a change in Windows within a second or two, and passes it to the tablet and to the
// lock screen service, which has no access to a person's settings.
func (a *App) watchLook() {
	told, next := "", time.Time{}
	for ; ; time.Sleep(1500 * time.Millisecond) {
		b, _ := json.Marshal(a.currentLook())
		if a.look.send(b) {
			log.Printf("colours: %s", b)
		}
		if told != string(b) && time.Now().After(next) {
			if tellLook(b) {
				told = string(b)
			}
			next = time.Now().Add(15 * time.Second)
		}
	}
}

func tellLook(b []byte) bool {
	if serviceState() != "running" {
		return false
	}
	c := http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
	req, _ := http.NewRequest("POST", "http://"+deckAddr+"/lock/look", bytes.NewReader(b))
	req.Header.Set("X-PC-Deck", "1")
	res, err := c.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}
