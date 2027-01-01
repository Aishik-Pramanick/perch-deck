# Contributing to Perch

Thank you for helping. There are three easy ways:

- **Try your tablet** and [tell us how it went](https://github.com/Aishik-Pramanick/perch-deck/issues/new?template=tablet.yml).
- **Report a bug** with the [bug form](https://github.com/Aishik-Pramanick/perch-deck/issues/new?template=bug.yml).
- **Send a pull request.** For anything larger than a small fix, please open an issue first, so nobody works in vain.

Everyone here follows the [code of conduct](CODE_OF_CONDUCT.md).

## The log

For a bug, please press "Copy report" in the settings, under General, and paste it. If Perch doesn't start, add the last lines of `%APPDATA%\PC Deck\log.txt`. Look through them first: they can hold names of your apps, monitors and websites.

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
| `kit.go`, `follow.go` | ready-made pages, and pages of one's own that follow an app |
| `switch*.go` | which apps are open, and bringing them to the front |
| `pad*.go`, `gestures.go`, `glide*.go`, `pointer.go`, `clips*.go` | the touchpad, the keyboard and the copied texts |
| `help.go`, `crash*.go`, `tools.go` | new versions, reports, starting again after a crash, installing `adb` |
| `stats.go`, `procs*.go` | CPU, GPU, memory, network |
| `sound*.go`, `loud*.go`, `stage.go`, `listen*.go` | volumes, outputs, the tablet as a speaker |
| `bright.go`, `powertoys*.go` | brightness, in step with Power Display from PowerToys |
| `island*.go`, `peek*.go` | media and notifications |
| `pen*.go`, `view.go`, `touch*.go`, `feed.go` | drawing and "PC screen" |
| `lock.go`, `service_windows.go` | the lock screen service |
| `web/` | the deck, the settings and the lock screen. Plain JavaScript, no build step |
| `other.go` | stand-ins for everything that needs Windows |

The website <https://aishik-pramanick.github.io/perch-deck/> is in `docs`. Its demo is the real deck with a made-up PC behind it, in `docs/demo/pc.js`. After a change to the deck, copy it there with:

```sh
UPDATE_DEMO=1 go test -run TestDemoIsCurrent ./cmd/perch
```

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

## The webcam

`cmd/perch/perchcam.dll` is what Windows loads when an app opens "Perch Camera". It is ready-made too. After a change in `camera/perchcam.c`, run `sh camera/build.sh`, which needs mingw.

## Names from earlier

Perch was called PC Deck at first. The settings folder, the service, the Android package and the `X-PC-Deck` header keep that name so updates don't lose anything.

## Releasing (for the maintainer)

1. Raise `version` in `cmd/perch/main.go` and describe the changes in `CHANGELOG.md`.
2. Create a release on GitHub with the tag `v` and that number, such as `v2.17.0`.
3. The build adds `Perch.zip` and `Update.Perch.exe` to the release after a few minutes.
