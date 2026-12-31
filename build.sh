#!/bin/sh
# Builds dist/Perch.exe on Linux, macOS or WSL with Go and mingw's windres.
set -e
cd "$(dirname "$0")"
version=$(sed -n 's/^var version = "\(.*\)"$/\1/p' cmd/perch/main.go)
(cd cmd/perch && x86_64-w64-mingw32-windres -O coff -o rsrc_windows_amd64.syso \
  -D NUMBERS="$(echo "$version" | tr . ,),0" -D WORDS="\\\"$version\\\"" app.rc)
mkdir -p dist
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/Perch.exe ./cmd/perch
echo "dist/Perch.exe $version"
