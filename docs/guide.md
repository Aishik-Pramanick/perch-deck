# Guide

Everything Perch can do, and how to set it up. The settings folder and the Windows service are called "PC Deck", which was its first name.

- [First setup](#first-setup)
- [Pages and all apps](#pages-and-all-apps)
- [Keys that do more](#keys-that-do-more)
- [A page for an app](#a-page-for-an-app)
- [Touchpad and keyboard](#touchpad-and-keyboard)
- [Copied texts](#copied-texts)
- [Sound](#sound)
- [Camera and microphone](#camera-and-microphone)
- [Brightness](#brightness)
- [The island](#the-island)
- [The PC's screen](#the-pcs-screen)
- [Drawing](#drawing)
- [Lock screen](#lock-screen)
- [On and off with the PC](#on-and-off-with-the-pc)
- [Vibration](#vibration)
- [Colors](#colors)
- [Backup](#backup)
- [Updates](#updates)
- [If something goes wrong](#if-something-goes-wrong)
- [What changes on the tablet](#what-changes-on-the-tablet)
- [CPU temperature](#cpu-temperature)
- [What is using the CPU?](#what-is-using-the-cpu)
- [Good to know](#good-to-know)
- [Change the screen yourself](#change-the-screen-yourself)
- [Remove Perch](#remove-perch)

## First setup

1. Right-click the zip and choose "Extract All". Keep `Perch.exe` in a folder where it can stay.
2. Open `Perch.exe`. Its settings open in a window of their own (with Firefox, in a tab).
3. In the settings, open General and press "Install it". Windows then gets Google's free USB tool, and you accept Google's terms for it. You can also open Terminal and run `winget install Google.PlatformTools`.
4. If spacedesk is installed, open its Driver Console and untick "USB Cable Android".
5. On the tablet: Settings > About tablet > tap "Build number" seven times. Then Settings > System > Developer options > turn on "USB debugging".
6. Plug the tablet in with a data cable. On the tablet, tick "Always allow from this computer" and tap Allow.
7. In the settings, under General, press "Use" with your tablet's name. This installs the tablet app, once.
8. Press "Make it faster", and switch on "Start with Windows".

## Pages and all apps

Swipe the apps left or right for more pages. "All apps", or a swipe up, shows everything in your Start menu. Tap an app to open it on the PC, or swipe down to close the list. The letters at the side narrow the list.

- A small dot marks apps that are open on the PC. Tapping such a key brings the app to the front. Tap it again to go to the app's next window, or to open another one if there is only one.
- To arrange: hold any app key. Drag a key onto another place, or to the side for the next page. The x removes it and + adds an app. Tap Done to keep it.
- Hold an app in "All apps" to add it to your pages.
- Everything else is chosen in the settings, under Keys: choose a key, then App, Website, Action, Shortcut, Text or Steps. It is saved at once, and "Undo" takes it back.
- A website can have a name of your own. Leave the name empty, and the key gets the site's name.
- Nine pages are possible.
- A website key shows the site's own logo. It appears a few seconds after you save the key.

## Keys that do more

In the settings, under Keys, a key can also do these:

- **Text:** it pastes a saved text wherever you are typing, such as an address or a reply. What you had copied before is back on the clipboard a second later. The texts are kept as plain text, so no passwords.
- **Steps:** one tap does up to 12 things in order, such as opening three apps. Keys and text wait until the app before them is open. Add a wait if an app needs longer. Tap the key again to stop it.
- **Action:** nearly 200 things, in 15 groups. The pictures at the side jump to a group. Browser, Photoshop, Premiere Pro, Excel, PowerPoint, File Explorer and Calls use the usual shortcuts of those apps, so they work while that app is in front. If you changed a shortcut in an app, record your own under Shortcut.
- "Keep awake" stops the PC from going to sleep until you tap it again. "Empty bin" lets Windows ask first.
- Sleep, Hibernate, Sign out, Restart and Shut down ask for a second tap.
- "Next speaker" and each speaker or headphone change what the PC plays through.
- The group "On the tablet" opens the touchpad, the copied texts, all apps, Draw or PC screen from a key.

## A page for an app

![A ready-made page of Photoshop keys](images/pages.png)

Photoshop, Premiere Pro and Excel have a ready-made page each. It comes by itself while that app is in front, and leaves with it. Swipe for your own pages, as always. The keys press the usual shortcuts of the app.

In the settings, under Keys, the pictures beside the page numbers show these pages. You can switch each one off there, or press "Make it my own". Then it becomes a page of yours, and you can change every key.

Any other app can have a page as well. Under the keys in the settings it says "Show page 2 whenever I use". Choose your browser there, for example, and the tablet turns to page 2 by itself when the browser is in front on the PC. When you go to another app, the page from before comes back. If you turn the page yourself in the meantime, it stays where you put it.

## Touchpad and keyboard

![The touchpad above a full keyboard](images/touchpad.png)

Tap Touchpad on the tablet.

- One finger moves the pointer, and a tap clicks. Tap twice for a double click.
- To drag, tap, put the finger down again at once and pull. Or hold "Left click" with one finger and move with another.
- Two fingers scroll, and zoom when you spread them. A tap with two is a right-click.
- Three fingers up show all windows, down the desktop, and sideways the last app. A tap with three is a middle click.
- "Speed" sets how far the pointer goes. The mouse speed in Windows has no part in it.
- "Feel" sets whether a tap clicks, and how the tablet vibrates.
- "Keyboard" shows a full PC keyboard. Tap Shift, Ctrl or Alt for the next key only, or hold it like on a real keyboard. The keys are laid out as on a US keyboard, and you get the character you see, whatever keyboard your PC has.
- It is off while the PC is locked, and it can't reach programs that run as administrator.

## Copied texts

Open "Copied" on the touchpad screen, or put "Copied texts" on a key. After you tap "Turn on", the last 20 texts that you copy on the PC appear there, and a tap pastes one wherever you are typing.

They are kept in the PC's memory only and are gone when Perch closes. What a password manager marks as private is left out, but a password that you copy from an ordinary text isn't marked. You can turn it off in the settings, under General.

## Sound

![The sound panel: outputs at the top, a volume for each app below](images/sound.png)

The button on the Volume card opens the sound panel. At the top you choose what the PC plays through. Below, each app that uses sound has its own volume and mute button. The Volume card stays the volume of everything.

- **Tablet:** the PC's sound comes from the tablet's own speakers, over the USB cable. The PC itself is silent then. Windows shows a spare output such as "Digital Output" as the one in use, or a muted speaker if there is no spare one. That is how it is meant. The Volume card and the volume keys work as always.
- **Both:** the PC's speaker and the tablet play together. The tablet is about a tenth of a second behind, so you can hear a slight echo. Its own slider, first under Apps, sets how loud it is beside the speaker.
- When the cable is pulled or Perch is closed, the PC's own speaker comes back by itself after about 3 seconds.
- Choosing another output in Windows ends it too. "Next speaker" on a key includes the tablet.

## Camera and microphone

The tablet can be the webcam of your PC. Open **Camera** in Perch and switch on **Perch Camera**. Windows asks for your permission once, because it has to add the camera for all programs. Then choose "Perch Camera" in your app. This needs Windows 11.

This is new and experimental. The Windows Camera app doesn't show it yet, and other apps may not either. If you try it, [tell us which apps work](https://github.com/Aishik-Pramanick/perch-deck/issues).

- The camera runs only while an app looks. The island on the tablet then shows a green camera. Tap it to see which app it is, to switch between the front and the back camera, or to stop it.
- **Show** in Perch lets you see the picture yourself. Nothing is recorded.
- The picture is 1280 by 720, up to 30 times a second. An old camera needs good light.
- If an app was open before you switched the camera on, close it and open it again.

Windows can't add a microphone by itself. For that you need [VB-CABLE](https://vb-audio.com/Cable/), a free program by VB-Audio. Install it, restart the PC, and switch on **The tablet's microphone** in Perch. In your app, choose "CABLE Output" as the microphone. If your PC is silent after installing it, choose your own speakers again in the sound menu of Windows.

While the PC is locked, both are off.

## Brightness

The bars on the tablet carry the names your monitors report. Drag one to change it, or tap beside the level for five steps. "Together" moves all screens by the same amount.

- The change goes to the monitor over its own cable (DDC/CI), as if you used the monitor's buttons.
- If a monitor doesn't take such orders, Perch darkens its picture instead, and the settings page says so. Most monitors have a DDC/CI switch in their own menu. Laptop screens are always darkened this way.
- Perch's log says what each monitor answered.

If you also use Power Display from Microsoft PowerToys (0.103 or newer), both stay in step. Move a slider there, and the tablet follows once you hold it still. Move one on the tablet, and Power Display follows when you let go. There is nothing to set up.

## The island

![The island in its large form, with a song and the timer](images/island.png)

The black pill at the top grows when something happens. Tap it for the large form, and tap beside it to close it.

- **Playing:** the cover, title and controls of whatever plays on the PC, such as a video in the browser or a music app. Drag on the line to jump to another place, if the app allows that.
- **Notifications:** each one shows for a few seconds. Tap it to open its app on the PC, or swipe it up to put it away. The large form keeps the newest ones, and the x removes one, on the PC too.
- **Timer:** 1, 5, 10 or 25 minutes. When the time is up, the PC plays a sound.
- Short messages from Perch, such as the microphone going on or off.
- It only reacts to a clear tap: not to a brush, a palm, a finger passing by, or one that was already on its way when a notification dropped down. While you draw or use "PC screen", notifications are one small line that can't be touched.

"Send a test" in the settings, under Island, tries it out.

Notifications need your permission in Windows: Settings > Privacy & security > Notifications. The Perch settings say so if it is missing. There you can also turn off each part, or show only which app a notification is from.

While the PC is locked, Perch sends no notifications and no titles to the tablet at all. What you missed waits in the large form after you unlock, without popping up.

## The PC's screen

"PC screen" shows a monitor on the tablet, and your fingers work there like on a touchscreen: tap, double tap, drag, pinch, scroll with one finger, and press and hold for the right mouse button.

- The names at the top change the monitor. The small arrow at the top left goes back.
- Zoom doubles the size. Slide the small frame beside it to see another part.
- It uses some CPU while it is open, and none when it is closed.
- It is closed while the PC is locked.

## Drawing

![Drawing mode: keys and a ring at the left, the PC screen at the right](images/drawing.png)

Tap Draw on the tablet. The large area stands for your whole PC screen, and Windows sees a real pen there.

- Most tablets can't sense a graphics pen such as HUION's or Wacom's. Use a finger, or a cheap capacitive stylus with a fine tip. The line thickness comes from how fast you draw, or with "By touch" in Pen settings, from how firmly you press.
- The keys at the side stay pressed while you hold them. Change them in the settings, under Drawing.
- Aim moves the pointer without drawing. Hold it, or tap it once to keep it on.
- Hold Right click and tap to right-click.
- Turn the ring for brush size, zoom or scrolling. Tap its middle to switch.
- "PC screen" shows your screen under the pen. Turn it off to save a little CPU.
- "Rest my hand on the screen" leaves out touches that lie still. Turn it off when you draw with a finger and want to press and hold.
- If a program ignores the pen, choose Mouse in Pen settings. Programs that only know the older WinTab system get no line thickness.

## Lock screen

![The lock screen: a clock and a keypad](images/lock.png)

This is optional. In the settings, under General, switch on "Lock screen on the tablet" and choose Yes when Windows asks for permission. The tablet then shows a clock and keypad before you sign in and whenever the PC is locked, with Sleep, Restart and Shut down.

- It installs a small Windows service, "Perch lock screen", in `C:\Program Files\PC Deck`.
- While you are signed out it also looks after the USB link, so the tablet stays lit when you sign out.
- Your PIN goes from the tablet to that service, which types it on the real Windows sign-in screen. It is never saved or logged. After 5 wrong tries the keypad pauses for 5 minutes.
- Signing in with the PC's own keyboard always keeps working.
- Its log is at <http://localhost:8777/lock/log>
- Switch it off to remove all of it. Do that before you delete Perch.

## On and off with the PC

When the PC shuts down, restarts or goes to sleep, the tablet's screen goes off completely: no picture and no backlight. It comes on again together with the PC, with the lock screen if you use that.

- While the PC is off, the tablet itself sleeps. A tablet that is switched off entirely couldn't start by itself, so this is as far as it goes. Its battery lasts for many days that way.
- Press the tablet's power button while the PC is off, and it says so for ten seconds.
- If the cable is pulled or Perch is closed, the screen goes off after 20 seconds.
- For this, the tablet app is a "device admin" that may switch the screen off, and nothing else.

## Vibration

The tablet answers your finger: a click for a button or key, a small notch for each tenth of a slider, and a longer one where the slider ends or when you hold a key.

It feels like the tablet's own Home and Back keys, because Android does it the way the maker has set it. If you want more or less, open Touchpad and then "Feel", and drag the slider there: each step vibrates as strongly as it will be. The same choice is under General in Perch. Tablets without a motor stay quiet.

A tap on the touchpad can only vibrate after your finger has left, which few people like, so it is off. "With vibration" under "Tap to click" turns it on.

## Colors

The tablet follows Windows: the accent color, and dark or light. Change them in Windows under Settings > Personalization > Colors, and the tablet changes within two seconds, lock screen included. It uses the Windows mode, the one for the taskbar and Start. To keep one look whatever Windows does, choose it in the settings, under Screens.

## Backup

In the settings, under General, "Save file" puts your keys, texts, pages and settings into one file, and "Choose file" brings them back, on another PC too. Perch also keeps a copy of each day on which something changed, for the last 14 of them, in `%APPDATA%\PC Deck\copies`.

## Updates

In the settings, under General, "Check for updates" asks GitHub whether there is a newer version. Perch never asks by itself.

You never update the tablet by hand. Download `Update.Perch.exe` from the [latest release](https://github.com/Aishik-Pramanick/perch-deck/releases/latest), put it beside `Perch.exe` and open it. It takes the old one's place, removes itself, and the tablet loads the new screen over USB. If the tablet app itself needs a newer version, Perch installs that over USB too. If the lock screen has an update as well, the settings say so at the top, with an "Update" button.

## If something goes wrong

- If Perch crashes, it starts again by itself within a few seconds. After the fourth crash in ten minutes it stays closed.
- In the settings, under General, "Copy report" puts the versions and the end of Perch's log on the clipboard. Your user name, the PC's name and the tablet's number are taken out. Look through it all the same before you post it, because it can name your apps, monitors and websites.

## What changes on the tablet

- Installs the Perch app and makes it the start screen, so the tablet boots into the deck.
- Turns off the lock screen and animations.
- "Make it faster" turns off apps like YouTube, Maps and Gmail. Nothing is deleted.
- Lets the Perch app switch the screen off, and turns off Android's "Stay awake" while charging.

"Stop using it" in the settings, under General, puts all of this back.

## CPU temperature

Windows doesn't share it with ordinary programs. Run LibreHardwareMonitor (free, open source) and turn on Options > Remote Web Server > Run. Perch then picks it up.

## What is using the CPU?

When the CPU is busy, the tablet names the program beside "CPU". If it stays high, Perch also writes `%APPDATA%\PC Deck\cpu.txt` with the programs responsible, second by second. It stays on this PC.

## Good to know

- It only listens on this PC (`127.0.0.1`), and nothing is sent over your Wi-Fi to the tablet.
- It goes online for two things: the logos of your website keys, and the check for updates when you press it. For the logos, it asks each site itself, once every two months. If a site has none or turns it away, it asks Google's icon service, which then learns the site's name. It never asks Google about addresses in your home network.
- Titles, covers and notifications go to the tablet over the cable. Perch doesn't write them to disk.
- USB debugging lets this PC control the tablet. Only allow it on computers you trust.
- Key presses and the pen can't reach a program that runs as administrator. That is a Windows rule.
- An app on the tablet could also use this link to control the PC. Only install apps there you trust.
- "Start with Windows" is a sign-in task named "Perch" in Windows Task Scheduler, so it does not appear in Task Manager's startup list. Turn it off in the settings.
- Perch adds itself to the Start menu, so you can press the Windows key and type "perch".
- Settings and the log are in `%APPDATA%\PC Deck`.

## Change the screen yourself

Copy the folder `cmd/perch/web` from the source code next to `Perch.exe` and rename the copy to `ui`. Every file you save there shows on the tablet about two seconds later. Delete the `ui` folder to go back.

## Remove Perch

In the settings, under General: switch off the lock screen, press "Stop using it", and switch off "Start with Windows". Quit it from the icon near the clock, then delete the exe and `%APPDATA%\PC Deck`, and `C:\Program Files\Perch` if you used the camera. In the Start menu, right-click Perch, choose "Open file location" and delete that shortcut. Turn off USB debugging on the tablet.
