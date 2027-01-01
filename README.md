<div align="center">

<img src="docs/images/logo.png" width="96" alt="Perch logo: a white bird on a blue tile">

# Perch

**Turn an old Android tablet into a touch deck for your Windows PC.**<br>
One USB cable. No Wi-Fi, no account, no subscription.

[![Build](https://github.com/Aishik-Pramanick/perch-deck/actions/workflows/build.yml/badge.svg)](https://github.com/Aishik-Pramanick/perch-deck/actions/workflows/build.yml)
[![Release](https://img.shields.io/github/v/release/Aishik-Pramanick/perch-deck?color=1f62ff)](https://github.com/Aishik-Pramanick/perch-deck/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-1f62ff)](LICENSE)
![Windows 11](https://img.shields.io/badge/PC-Windows%2011-1f62ff)
![Android 5+](https://img.shields.io/badge/tablet-Android%205%2B-1f62ff)

[**Download**](https://github.com/Aishik-Pramanick/perch-deck/releases/latest) · [**Try it in your browser**](https://aishik-pramanick.github.io/perch-deck/) · [Guide](docs/guide.md) · [Changelog](CHANGELOG.md) · [Contributing](CONTRIBUTING.md)

<img src="docs/images/demo.gif" width="880" alt="The deck: swiping between pages, opening the island, changing the volume and opening the sound panel">

</div>

## Features

- **197 ready-made actions**, plus keys for apps, websites, folders, shortcuts, texts and chains of steps, on up to nine pages.
- **Pages that follow you.** Open Photoshop, Premiere Pro or Excel on the PC, and the tablet turns to a ready-made page for it. Give any other app a page of your own.
- **Touchpad and keyboard:** tap, drag, scroll and pinch as on a good laptop, and a full PC keyboard.
- **Copied texts:** your last 20 copies on the tablet, and a tap pastes one. It is optional.
- **Open apps** carry a dot, and a tap brings them to the front.
- **Live PC stats:** CPU, GPU, memory, network and free disk space.
- **Sound:** a volume for each app, a switch between speakers and headphones, and the tablet as a speaker.
- **Webcam and microphone:** the tablet's camera and microphone for apps on the PC. This is new and experimental.
- **Brightness** of every monitor and of the tablet, in step with Power Display from Microsoft PowerToys.
- **The island:** what is playing, notifications and a timer.
- **PC screen:** see and touch any monitor from the tablet.
- **Drawing:** Windows sees a real pen.
- **Lock screen** with a keypad that unlocks Windows. It is optional.
- **You can feel it:** the tablet vibrates with buttons, sliders and keys, and you choose how.
- **Your look:** it follows the Windows accent color, dark or light.

| | |
| :---: | :---: |
| ![A ready-made page of Photoshop keys](docs/images/pages.png) | ![The touchpad above a full keyboard](docs/images/touchpad.png) |
| **A page for the app in front** | **Touchpad and keyboard** |
| ![The island with a song and the timer](docs/images/island.png) | ![The sound panel with a volume for each app](docs/images/sound.png) |
| **The island** | **Sound for each app** |
| ![Drawing mode with keys and a ring](docs/images/drawing.png) | ![The lock screen with a keypad](docs/images/lock.png) |
| **Drawing** | **Lock screen** |

You set everything up in a window on the PC:

![The settings window with the list of actions](docs/images/settings.png)

## Get started

You need a PC with Windows 11, an Android tablet and a USB cable that carries data.

1. Download `Perch.zip` from the [latest release](https://github.com/Aishik-Pramanick/perch-deck/releases/latest) and extract it to a folder where it can stay.
2. Open `Perch.exe`. Under **General**, press **Install it** to get Google's free USB tool.
3. On the tablet, open **Settings > About tablet** and tap **Build number** seven times. Then turn on **USB debugging** in the developer options.
4. Plug the tablet in and allow the PC on the tablet.
5. Press **Use** beside your tablet.

> [!NOTE]
> Perch isn't signed, so Windows may say it doesn't know the app. Choose **More info**, then **Run anyway**, or [build it yourself](#build-it-yourself).

> [!IMPORTANT]
> Use a tablet you can spare. Perch becomes its start screen and turns off its lock screen. **Stop using it** in Perch puts everything back.

## Supported tablets

Any tablet with Android 5 or later should work. The deck scales to the screen, and 8 inches or more is comfortable. iPads don't work.

| Tablet | Status |
| --- | --- |
| Lenovo Tab M10 HD (2nd gen), TB-X306X | Works. Perch was made on this one. |
| Yours? | [Tell us how it went](https://github.com/Aishik-Pramanick/perch-deck/issues/new?template=tablet.yml) |

<details>
<summary>Known differences between tablets</summary>

- Screens that aren't 16:10 get an empty strip at two sides.
- Android 5 to 7 need an up-to-date "Android System WebView" from the Play Store.
- Some brands, such as Xiaomi, have an extra switch in the developer options that allows installing over USB.
- Fire tablets may not let another app become the start screen.

</details>

## Privacy and security

- Perch only listens on `127.0.0.1`, so other devices on your network can't reach it.
- It has no telemetry, and it looks for a new version only when you press the button. By itself it goes online for one thing: the logos of websites you put on a key. It asks each site itself, and Google's icon service if the site has none.
- While the PC is locked, no notifications, titles or copied texts are sent to the tablet, and the touchpad is off.
- Copied texts are off until you turn them on. They are kept in memory only, and what a password manager marks as private is left out.
- The lock screen is a Windows service that runs as SYSTEM, because only that can type on the sign-in screen. It is off until you turn it on. Your PIN is never saved or logged.
- USB debugging lets the PC control the tablet, and an app on the tablet could use the link to control the PC. Only install apps there that you trust.

Found a problem? See [SECURITY.md](SECURITY.md).

## How it works

```mermaid
flowchart LR
  subgraph PC
    W[Windows] <--> P[Perch.exe]
  end
  subgraph Tablet
    A[Tablet app] --- D[The deck, a web page]
  end
  P <-->|USB cable, adb reverse| A
```

`Perch.exe` is a single Go program without a framework or an installer. It serves the deck as a web page and sends it through the USB cable. A tiny Android app shows that page full screen, plays sound and switches the screen off. Everything else happens on the PC, so an old tablet is fast enough, and updating the PC program updates the tablet too.

## Build it yourself

You need Go 1.26 or later and mingw's `windres`, on Linux, macOS or WSL:

```sh
git clone https://github.com/Aishik-Pramanick/perch-deck.git
cd perch-deck
sudo apt install gcc-mingw-w64-x86-64   # on Ubuntu
sh build.sh                             # makes dist/Perch.exe
```

The two libraries it uses are in `third_party`, so nothing else is downloaded. You can also work on the screens [without Windows or a tablet](CONTRIBUTING.md#without-windows-or-a-tablet).

## Contributing

Reports from other tablets help the most right now. Bug reports, ideas and pull requests are welcome too. Start with [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE) © 2026 Aishik Pramanick

Perch includes [coder/websocket](https://github.com/coder/websocket) (ISC), [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) (BSD), [Tabler Icons](https://tabler.io/icons) (MIT), a webcam modelled on [VCamSample](https://github.com/smourier/VCamSample) (MIT) and the typeface Hanken Grotesk (SIL Open Font License). The website also uses [Phosphor Icons](https://phosphoricons.com) (MIT) and the typeface Manrope (SIL Open Font License). Their licenses are in `third_party`, `cmd/perch/web/fonts` and `docs/site`.

Perch isn't connected to Microsoft, Google, Adobe or the makers of any other app it can control.
