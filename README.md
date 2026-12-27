# Replay150 Studio

**[Download Replay150 Setup · Windows 11 x64](https://raw.githubusercontent.com/auezbekovvers123-source/Replay150/9561819f5475dfaf809cda79b2d0636a292b2a76/Replay150-Setup.exe)** · [Report a bug](https://github.com/auezbekovvers123-source/Replay150/issues/new?template=bug_report.yml) · [Known issues](https://github.com/auezbekovvers123-source/Replay150/issues)

Save the last 2 minutes and 30 seconds of gameplay as an MP4. Replay150 runs in the tray and keeps its rolling buffer in memory. Requires NVIDIA NVENC or AMD Radeon AMF. Recording uses GPU resources and may affect frame rates or battery life.

## Your first replay

1. Quit any older copy from the tray. Run **Replay150-Setup.exe** and confirm once. It includes FFmpeg, launches immediately and starts at sign-in. This beta is unsigned, so Windows may show a publisher warning.
2. NVIDIA is the default. On Radeon, choose **Settings → Encoder → AMD Radeon** from the tray.
3. With your game focused, press **Ctrl+Alt+F9** once. Return to the game after confirming. Repeat for each new game.
4. Press **Alt+F10** to save what has buffered so far. Find clips in **Videos → Replay150**. If another recorder uses that shortcut, change it in Studio.

**Privacy** — Replay150 captures the display while a remembered game is focused, including visible overlays. Desktop audio includes calls and notifications. The mic is off by default. Restoring defaults re-enables desktop audio.

Open Studio from the tray to change quality, frame rate, duration or audio. To remove the app, quit it and use **Windows Settings → Apps → Installed apps**. Clips and preferences stay on disk.

[User guide](README.txt) · [Testing checklist](TESTING.md) · [FFmpeg build and source](FFmpeg.txt)

## Build on Windows

With Go and NSIS 3 installed, place the Gyan Essentials ffmpeg.exe in the repository root and run in PowerShell.

```powershell
go build -buildvcs=false -ldflags="-H windowsgui -s -w" -o Replay150.exe .
makensis /DFFMPEG=ffmpeg.exe setup.nsi
```

Installer SHA-256 for 2.1 beta — `fe4c12dca5f3b18e4fb9815bd946c54062e4b009ecba74573b9bbf7d9cd630a9`
