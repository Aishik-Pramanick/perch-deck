module github.com/Aishik-Pramanick/perch-deck

go 1.26

require (
	github.com/coder/websocket v0.0.0
	golang.org/x/sys v0.0.0
)

replace golang.org/x/sys => ./third_party/sys
replace github.com/coder/websocket => ./third_party/websocket
