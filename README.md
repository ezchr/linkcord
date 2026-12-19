# Linkcord

A lightweight, native Discord client for **Windows 7, 8, 10 and 11**, shipped as a single `linkcord.exe`. It is written in Go with a [Gio](https://gioui.org) interface, and builds on [discordo](https://github.com/ayn2op/discordo), a Go terminal client, for its connection, sign-in and voice foundations.

Linkcord was made for people on Windows 7 who can no longer run Discord's own desktop app.

> **Unofficial client:** using an unofficial client carries a risk of account suspension under Discord's terms of service.

## Features

- **Chat:** servers, folders, DMs and group DMs, threads, forums (post cards, tags, sort and filter), announcement and rules channels, replies, forwards, edits with history, pins, search, polls (voting), reactions, Discord's markdown, mentions, spoilers and timestamps, embeds, slash commands and the App Launcher, bot buttons and select menus, unread markers and mention counts, and Export Chat (right-click a channel or thread to save the messages Linkcord has loaded to Markdown and JSON in Downloads).
- **Media:** pictures, GIFs, APNG and Lottie stickers, Twemoji, an emoji and sticker picker, a full-window viewer with zoom and pan, an in-app video player, a text file reader, uploads (large files can be split into zip parts), and voice messages.
- **Voice and video:** voice channels and calls, Go Live screen and window sharing with sound, watching streams, other people's cameras, soundboard, per-user volume, push to talk or voice activity, global keybinds, noise suppression (RNNoise), automatic gain and echo cancellation (WebRTC AEC3), and DAVE end-to-end encryption as Discord's clients use it.
- **Profiles and servers:** profile popouts and full profiles, editing your profile (avatar, banner, colors, name styles), server profiles, statuses and activities, Rich Presence from games over Discord's local RPC, friends, server and channel settings, roles and moderation actions.
- **App:** Discord's layout, icons and gg sans font, themes and gradient themes, multiple accounts, tray icon, QR-code, password/2FA and token sign-in, English and Spanish, and automatic updates.

## Install

Download `linkcord.exe` from the [latest release](https://github.com/ezchr/linkcord/releases/latest) and run it. No administrator rights are needed.

The first time it starts, Linkcord copies itself to `%LOCALAPPDATA%\Programs\Linkcord\linkcord.exe`, puts a **Linkcord** shortcut on the desktop and starts from there. Starting any other copy later opens the installed one (installing itself first if it is newer). Set `LINKCORD_PORTABLE=1` to run a copy where it is instead.

### Updates

On start, Linkcord checks GitHub for a newer stable release and refreshes Discord's client build number, in parallel; **Skip checks** continues offline.

- If the release has `linkcord-<your version>.patch`, only that small patch is downloaded and applied. The result must match the release's `linkcord.exe` size and SHA-256 exactly, or the whole executable is downloaded instead.
- The download is checked against GitHub's SHA-256 digest and must be a Windows AMD64 executable.
- A helper replaces the file after Linkcord exits and starts the new version. If the new version does not confirm it started, the old one is restored and that release is not retried.

Updates are staged in `%LOCALAPPDATA%\linkcord\updates`. `--no-update` (or `LINKCORD_NO_UPDATE=1`) turns update checks off.

Video playback needs `ffmpeg` and `ffprobe` on PATH, beside `linkcord.exe`, or in its `media` subfolder. Screen sharing downloads Cisco's OpenH264 the first time it is used.

## Build from source

Windows, plus two tools installed per user:

1. **Go with Windows 7 support:** [go-legacy-win7 v1.27.2-1](https://github.com/thongtech/go-legacy-win7/releases/tag/v1.27.2-1) (`go-legacy-win7-1.27.2-1.windows_amd64.zip`), extracted to `%LOCALAPPDATA%\Programs\go-legacy-win7`. Standard Go no longer runs on Windows 7.
2. **GCC linked against MSVCRT** for the cgo audio and video code: [WinLibs GCC 16.2.0 MSVCRT](https://github.com/brechtsanders/winlibs_mingw/releases/tag/16.2.0posix-14.0.0-msvcrt-r2) (`winlibs-x86_64-posix-seh-gcc-16.2.0-mingw-w64msvcrt-14.0.0-r2.zip`), with its `mingw64` folder at `%LOCALAPPDATA%\Programs\mingw64`. Use MSVCRT, not UCRT.

Then, from the repository:

```powershell
.\build-linkcord.ps1                          # writes ..\linkcord.exe
.\build-linkcord.ps1 -Console                 # keeps a console for logs and panics
.\build-linkcord.ps1 -Version v1.2.3 -Out ..\linkcord.exe   # release build with its tag
```

The first build takes a few minutes while the C++ code (echo canceller, Lottie) compiles. A release's patch from the previous version is made with:

```powershell
go run ./cmd/linkcord-patch prev\linkcord.exe ..\linkcord.exe linkcord-vPREVIOUS.patch
```

## Configuration

Most options are in the in-app **Settings** (the gear beside the microphone and headset): voice and video devices and volumes, input mode and sensitivity, noise suppression, echo cancellation, keybinds (work in any window, mouse side buttons too), appearance and themes, profiles, accounts, and Performance Mode (still GIF/APNG previews). Ctrl+= / Ctrl+- / Ctrl+0 zoom the interface in, out and back to 100%.

Keyboard shortcuts: Alt+Left / Alt+Right go back and forward through channels; Alt+Shift+Up/Down and Alt+Ctrl+Up/Down jump to unread channels; Up Arrow in an empty message box edits your last message; Shift-click Delete skips confirmation; Escape closes menus and dialogs.

Command-line options:

| Option | Behavior |
|---|---|
| `--version` | Prints the version and exits. |
| `--check-updates` | Prints a JSON update report and exits without installing. |
| `--no-update` / `LINKCORD_NO_UPDATE=1` | Skips update checks. |
| `--demo` / `LINKCORD_DEMO=1` | Shows made-up data without connecting to Discord. |
| `--low-power` / `LINKCORD_LOW_POWER=1` | Starts with still GIF/APNG previews. |
| `--system-fonts` / `LINKCORD_SYSTEM_FONTS=1` | Searches all Windows fonts for missing characters (uses much more memory). |
| `LINKCORD_PORTABLE=1` | Runs the copy where it is instead of the installed one. |

Data is kept in `%LOCALAPPDATA%\linkcord` (log `logs.txt`, `crash.txt`, image cache, settings such as `voice.json`). The Discord token is stored in Windows Credential Manager under `linkcord`.

Linkcord reports to its own small server which Discord users run Linkcord (to show its logo beside their names) and sends crash and freeze reports once; no messages or tokens are sent. Both can be turned off in the Advanced settings.

## Known limitations

- Captcha cannot be shown; use QR-code or token sign-in when Discord asks for one.
- Your own camera cannot be sent (others' cameras are shown).
- No Activities (games and apps in voice channels), and polls can be voted in but not created.
- Notifications flash the window and play Discord's sounds, without desktop pop-ups showing the message.
- One voice connection per account, as on Discord: joining a call moves you out of a server's voice channel.
- English and Spanish only; some composed text is still English in Spanish.
- Built for Windows 7 but tested only on newer Windows.

## License

Linkcord is **GPL-3.0**, inherited from discordo; see `LICENSE`. Distributing the executable requires making its corresponding source available under that license.

Gio uses MIT/Unlicense terms. libopus (`third_party/libopus`) and rlottie (`third_party/rlottie`) carry their own licenses in their folders. RNNoise (`third_party/rnnoise`) is BSD-3-Clause. WebRTC's AEC3 (`third_party/aec3/webrtc`) is BSD-3-Clause with a patent grant, including the Ooura FFT's license in `common_audio/third_party/ooura`. The Abseil headers (`third_party/aec3/abseil`) are Apache-2.0. The OpenH264 headers (`third_party/openh264`) are BSD-2-Clause. Noto Color Emoji uses the SIL Open Font License 1.1 (`internal/gui/fonts/OFL.txt`). See the license files beside each.
