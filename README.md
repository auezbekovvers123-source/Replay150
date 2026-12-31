# PlayItBack

Save the last 2 minutes and 30 seconds of gameplay as an MP4.

PlayItBack was called Replay150 before 0.2.24. The installer, the app folder and the clips folder keep that name so updates, settings and clips carry over.

## [⬇ Download the newest version for Windows 11](https://github.com/auezbekovvers123-source/Replay150/releases/latest/download/Replay150-Setup.exe)

This button always gives you the latest version. [What is new](https://github.com/auezbekovvers123-source/Replay150/releases/latest) · [Report a bug](https://github.com/auezbekovvers123-source/Replay150/issues/new?template=bug_report.yml) · [Known issues](https://github.com/auezbekovvers123-source/Replay150/issues)

1. Run Setup. Studio opens and lists your running apps.
2. Start your game, choose **Add** beside it.
3. Play, then press **Alt+F10**. Rising notes mean the clip was saved.

Already installed? Choose **Settings → General → Check for Updates** in Studio, or **Check for updates** in the tray. If an old version finds nothing, run Setup once from the button above. Settings and clips stay.

Windows 11 x64 with NVIDIA NVENC or AMD Radeon AMF. The replay buffer stays in memory. Recording uses GPU resources and may affect frame rates or battery life. Setup is unsigned, so Windows may show a warning. Desktop audio, including calls, is recorded by default. The microphone is off.

## Using Studio

Studio was redrawn from scratch in 0.2.18. It has four pages: **Home**, **Clips**, **Games** and **Settings**. Drag the window by its top, resize it from any edge and maximize it with the green button. Everything also works from the keyboard: Tab moves, Enter or Space presses, Ctrl+1 to Ctrl+4 switch pages.

**Home** shows how much of the replay is ready. The first time, it lists running apps instead. Start your game and choose **Add**. The list hides browsers, chat apps and launchers. Ctrl+Alt+F9 inside a game adds it too. Shortcuts report through notifications and sounds and never open a window over the game.

**Clips** is a grid of previews grouped by date. Click a clip to play it. Right-click to rename it, mark it as a favorite, show its file or move it to the Recycle Bin. Filter by game or favorites at the top right. Names do not change the file.

**The player** has a position bar, volume, skips of five seconds and a full-screen mode. Clips with a microphone track let you choose which track to hear. Space plays or pauses, the arrow keys skip, F fills the screen and M mutes. The app's own FFmpeg decodes clips in a separate process, so no Windows codec is needed. If a clip cannot play, open it in another player from the **…** menu.

**Copy for Discord** (Ctrl+C) puts a copy of the clip on the clipboard. Press Ctrl+V in a chat to send it. Clips over 20 MB, the limit without Nitro, are made smaller first, and long clips lose sharpness. While trimming it copies only the chosen part. The microphone track is left out. **Copy Original File** copies the clip unchanged.

**Trim** (the scissors) shows the clip as a film strip. Drag the yellow handles, then choose **Save as New Clip**. The original stays. Cuts land on the nearest keyframes.

**Games** lets you give a game its own resolution, frame rate, bitrate, encoder or video format. Default follows Settings.

**Settings** apply as you change them. If a change would clear a replay that is ready to save, Studio asks first. Appearance can be dark, light or match Windows.

Titles, games and favorites live locally in clips.json. If that file is damaged, automatic cleanup deletes nothing until it is moved away. Favorites are never removed by automatic cleanup and do not count toward its limit. If cleanup cannot delete an old clip because it is open, it is removed after a later save.

**Save sound** is on by default. Choose one in **Settings → Sound**; picking one plays it. A low falling sound means the replay was not saved. The Windows notification is silent while the sound is on. When everything you hear is recorded, the tone can be heard in the next clip.

While a game records, the check that decodes a few sample pictures backs off from every 25 seconds to every 100 seconds when footage is healthy. These checks run at idle CPU priority. The effect on frame times has not been measured.

**Playing on a stretched resolution?** Windows captures the picture before your display stretches it. With **Settings → Recording → Picture shape** on **Automatic**, PlayItBack notices a stretched screen and saves replays the way you see them. Settings from earlier versions stay as they were, so choose Automatic once if you upgraded. You can also set the shape for a single game on the Games page.

**Does it work on this PC?** Choose **Settings → Recording → Recording check**, then play for 20 seconds. Studio tells you whether picture and sound were recorded, whether they line up, and gives an estimate of what recording costs your game.

**Does your game feel slower while recording?** Try **Settings → Recording → Capture → Whole screen (beta)**. By default Windows hands over the game's own window. Whole screen reads the finished picture of your display instead, which can lower input lag. You can also choose it for a single game in **Games**. The effect depends on your PC and has not been measured. To compare, run **Recording check** with each method while you play. The result names the method and estimates what it costs. It needs a fullscreen game on a screen connected to the graphics card that encodes. Otherwise PlayItBack records the window as before. It records everything shown on top of the game, such as notifications and overlays. Recording stops when the game loses focus, usually within a second, and the last two seconds are thrown away so your desktop stays out of the replay. Nothing is injected into the game with either method.

**Leaving the game for a moment** no longer breaks the replay. Recording of the game window and the chosen sound continues for up to about three seconds, then stops. It stops at once when you pause or minimize the game, or when you use Whole screen.

Closing Studio leaves the tray recorder running. No drawing or playback runs in the recorder.

## Reliability tools in 0.2.9

Open **Settings → General** for these controls. Battery saver and automatic cleanup start off.

- Battery saver caps capture at 30 FPS when Windows reports battery power. A power change that changes the cap can briefly interrupt capture. The configured rate remains unchanged.
- Cleanup permanently deletes the oldest managed MP4s after a successful save, up to the selected limit. Only new clips saved while enabled are tracked, including tests. Previously managed clips can be removed after re-enabling. The newest save stays even if it alone exceeds the limit. Trims, fallback TS files and untracked files are excluded. Move important clips elsewhere before enabling. Changing save folders starts a separate list on the next managed save.
- Export diagnostics writes Replay150-diagnostics.json in the app folder and opens that folder. The local report includes recorder settings and recent events without paths, media or game names. Review it before attaching it to a bug report.

Desktop and microphone capture follow Windows default device changes. Switching hardware may briefly mute an affected track. Capture checks distinguish black, static and undecodable samples. Two consecutive undecodable samples trigger a restart. Static menus and dark scenes only trigger warnings. A monitor change or a long pause between checks can restart capture, retaining compatible buffered segments.

## Adaptive recording in 0.2.8

Open Settings → Recording → Adaptive frame rate. The default is Off. Applying capture settings clears the current buffer. Save any wanted footage first.

When enabled, PlayItBack measures completed video seconds against elapsed time. Two consecutive 12-second intervals below 80% speed lower capture from 60 or 45 FPS to 30, or from 30 to 24. At 24 FPS nothing changes. This can ease recording load at the cost of less smooth motion. It does not measure in-game FPS or change game settings, resolution, or bitrate.

Five intervals at 95% speed or higher trigger one recovery attempt per buffer. A second slowdown keeps the lower rate until a fresh buffer starts. Tests and pending saves defer changes. The recorder restarts capture to switch rates, so a brief gap is possible. Completed segments remain in the replay. Home shows the actual recording FPS.

## Preview changes in 0.2.7

In native Studio, choose Test clip and focus a remembered game. After capture is verified, stay in the game for ten more seconds. Open Clips to review the test MP4. Switching away during the test cancels it. Audio peaks on Home show the latest complete second and are held during the 30-second unfocused save window. A microphone track requires a player that supports selecting audio tracks.

Capture polling sleeps when paused or when no games are registered. Benchmark v7 summarizes Auto choices, median FPS loss, 1% lows and save times. The optional test and the benchmark are independent.

## Preview changes in 0.2.6

AMD Radeon tries D3D11 conversion to NV12 before direct AMF and CPU compatibility. A matching Auto benchmark can select the measured fallback first. Compatibility remains selectable. Drivers may still transfer textures across GPUs.

Benchmark v6 records failed AMD probes and FFmpeg CPU and busiest engine utilization separately from system load. The quick test has no audio. Check both audio tracks in a real clip with the microphone enabled.

Replay saves use a shorter MPEG-TS probe and still verify the exported MP4. One evicted buffer can be reclaimed after a save. Audio packets with missing timestamps use the preceding device sample position within the timing reserve.

## Preview changes in 0.2.5

On hybrid systems Auto prefers direct GPU capture when AMD needs CPU conversion and its median FPS loss advantage is under one percentage point with comparable 1% lows. An AMD lead in 1% lows above the existing consistency threshold still takes priority. Manual choices stay fixed. The preview ZIP includes a standalone benchmark. Its report lists the requested capture path for each run. Driver transfers between adapters are not measured.

## Preview changes in 0.2.4

- Left-click the tray icon or launch PlayItBack from Start to open the native Windows dashboard. Right-click for quick controls.
- Check buffer history, recorder CPU and memory use, adjust recording settings, manage games and check for updates. Open clips in your default player or save trimmed copies.
- Closing Studio exits the window process. The tray recorder stays active and follows the foreground game rule. Switching away from a game pauses capture and retains history for up to 30 seconds.
- Timestamped playback and microphone buffers allow 150 ms for late packets. Missing inputs retry independently and output silence until available. The recorder retries failed video capture while the game stays focused, with delays capped at 20 seconds.

**Upgrading from 2.2 to 2.3?** Choose **Check for updates** from the tray or run Setup manually. Save your current replay before restarting. Settings, saved clips and the sign-in preference carry over.

## Capture options

- **Source** records the game window at its native size, rounding odd dimensions down to even pixels. Resizing starts a new buffer. Save first.
- **Auto** uses detected adapters and matching local benchmark reports. It favors stronger 1% lows when they differ by more than about 5%. With no matching results it prefers NVIDIA when available.
- **AMD Radeon** tries direct input and can retry with CPU color conversion. **Compatibility** starts with that conversion. Both use hardware encoding. FPS stays fixed unless you enable adaptive recording.
- Automatic retries reuse recent complete segments when compatible. Studio warns if capture falls behind or appears frozen. A static menu can trigger a warning.
- **Check for updates** in the tray downloads and verifies Setup before a confirmed restart. Older versions without that menu need one manual installation. Settings, clips and the sign-in preference survive updates.
- Trims are checked before appearing in Studio. Restoring defaults asks for confirmation. Saving recreates a missing clips folder.

## Benchmark

Open **Settings → Recording → Benchmark** to see what recording costs on your PC. It compares nothing recording, Game window and Whole screen.

- **Test in your game** measures the game you play. Keep doing the same thing, such as walking around a practice range, for 11 to 20 minutes. PCs with NVIDIA and AMD graphics take longest, because both are tested and Auto then uses the better one.
- **Test without a game** plays a test scene by itself. It adjusts to each PC, so it is the better one for comparing PCs.

The report shows FPS, 1% lows, picture delay and, when Windows can link your input to the picture, input lag. It includes a test of nothing against nothing, so you can see how noisy your PC is, and it says when a result is not reliable. No benchmark can be right every time: the ranges hold the true value in about 95 of 100 runs.

Frame times come from Windows through Intel's [PresentMon](https://github.com/GameTechDev/PresentMon). Nothing is put inside the game. Windows asks for permission because reading them needs administrator rights. Results are saved in **Videos → PlayItBack Benchmarks** and never sent anywhere. Copy another PC's .json file there to see both in one table.

## Your first replay

1. Quit any older copy from the tray. Run **Replay150-Setup.exe** and confirm once. It includes FFmpeg, launches immediately and starts at sign-in. This beta is unsigned, so Windows may show a publisher warning.
2. NVIDIA is the default. On hybrid systems try **Settings → Recording → Encoder → Auto**. Radeon users can choose **AMD Radeon (AMF)** or **AMD AMF Compatibility**.
3. With your game focused, press **Ctrl+Alt+F9** once. Return to the game after confirming. Repeat for each new game.
4. Press **Alt+F10** to save what has buffered so far. Find clips in **Videos → Replay150**. If another recorder uses that shortcut, change it in Studio.

**Privacy** — PlayItBack captures the game window while a remembered game is focused, including visible overlays. Desktop audio includes calls and notifications. The mic is off by default. Restoring defaults asks for confirmation before re-enabling desktop audio.

Open Studio from the tray to change quality, frame rate, duration or audio. To remove the app, quit it and use **Windows Settings → Apps → Installed apps**. Clips and preferences stay on disk.

[User guide](README.txt) · [Testing checklist](TESTING.md) · [FFmpeg build and source](FFmpeg.txt) · Text in [Inter](assets/Inter-LICENSE.txt), icons from [Phosphor](assets/Phosphor-LICENSE.txt)

## Build on Windows

With Go and NSIS 3 installed, place the Gyan Essentials ffmpeg.exe in the repository root and run in PowerShell.

```powershell
go build -buildvcs=false -ldflags="-H windowsgui -s -w" -o Replay150.exe .
makensis /DFFMPEG=ffmpeg.exe setup.nsi
```

Build the optional benchmark with `build-benchmark.cmd`.

Installer SHA-256 for 2.3 beta 1 — `3b65e77b41b88a3e7122036168f328dfa844aca77fc4c58bcf00b2d16619082d`

