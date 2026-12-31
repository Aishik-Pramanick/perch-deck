# Contributing to Perch

Thank you for helping. There are three easy ways:

- **Try your tablet** and [tell us how it went](https://github.com/Aishik-Pramanick/perch-deck/issues/new?template=tablet.yml).
- **Report a bug** with the [bug form](https://github.com/Aishik-Pramanick/perch-deck/issues/new?template=bug.yml).
- **Send a pull request.** For anything larger than a small fix, please open an issue first, so nobody works in vain.

Everyone here follows the [code of conduct](CODE_OF_CONDUCT.md).

## The log

For a bug, please add the last lines of `%APPDATA%\PC Deck\log.txt`. Look through them first: they can hold names of your apps, monitors and websites.

## Without Windows or a tablet

On Linux and macOS, Perch runs with made-up values, so you can work on the screens in a browser:

```sh
go run ./cmd/perch -no-tray
```

- The deck: <http://localhost:8777>
- The settings: <http://localhost:8778>

The tablet's browser can be as old as Chrome 81. In the deck's files, avoid newer things such as `gap` in flex boxes, `inset`, `:is()`, `?.` and `??`. The settings page runs in the PC's own browser and can use them.

On a PC, copy the folder `cmd/perch/web` beside `Perch.exe` and call it `ui`. The tablet then shows your changes about two seconds after you save.

## Where things are

The PC program is in `cmd/perch`, and the Android app is in `tablet`. In `cmd/perch`:

| Files | What they do |
| --- | --- |
| `main.go`, `server.go`, `config.go` | start, the two local addresses, settings |
| `link.go` | everything over `adb`: connect, install, clean up |
| `actions.go`, `actions_windows.go` | the list of actions. A shortcut needs one line here and a picture in `web/signs.js` |
| `stats.go`, `procs*.go` | CPU, GPU, memory, network |
| `sound*.go`, `stage.go`, `listen*.go` | volumes, outputs, the tablet as a speaker |
| `island*.go`, `peek*.go` | media and notifications |
| `pen*.go`, `view.go`, `touch*.go`, `feed.go` | drawing and "PC screen" |
| `lock.go`, `service_windows.go` | the lock screen service |
| `web/` | the deck, the settings and the lock screen. Plain JavaScript, no build step |
| `other.go` | stand-ins for everything that needs Windows |

## Tests

```sh
gofmt -l cmd            # should print nothing
go vet ./...
go test -race -short ./...
GOOS=windows go vet ./...
```

The last one warns about "possible misuse of unsafe.Pointer" where Windows hands over addresses. Those are expected.

Tests that change the PC for a moment only run on Windows with `ON_WINDOWS=1`.

## The tablet app

`cmd/perch/tablet.apk` is ready-made, so you only need the Android tools if you change the app. Raise `android:versionCode` in `tablet/AndroidManifest.xml` and `apkVersion` in `cmd/perch/link.go`, then run `sh tablet/build.sh`. Its first lines say what it needs.

The first build makes a signing key of your own. Android only updates an app with the same key, so press **Stop using it** in Perch before you switch between your build and an official one. Never commit `signing.jks`.

## Names from earlier

Perch was called PC Deck at first. The settings folder, the service, the Android package and the `X-PC-Deck` header keep that name so updates don't lose anything.

## Releasing (for the maintainer)

1. Raise `version` in `cmd/perch/main.go` and describe the changes in `CHANGELOG.md`.
2. Create a release on GitHub with the tag `v` and that number, such as `v2.17.0`.
3. The build adds `Perch.zip` and `Update.Perch.exe` to the release after a few minutes.
