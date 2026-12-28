# Replay150 Studio 0.2.17 Preview

Save the last 2 minutes and 30 seconds of gameplay as an MP4.

**[Download from Releases](https://github.com/auezbekovvers123-source/Replay150/releases)** · [Report a bug](https://github.com/auezbekovvers123-source/Replay150/issues/new?template=bug_report.yml) · [Known issues](https://github.com/auezbekovvers123-source/Replay150/issues)

1. Run Setup. Studio opens and lists your running apps.
2. Start your game, select it and choose **Add game**.
3. Play, then press **Alt+F10**. Rising notes mean the clip was saved.

Already on 0.2.x? Choose **Check for updates** in the tray. From an older 2.x build, run Setup once by hand because the version numbers restarted.

Windows 11 x64 with NVIDIA NVENC or AMD Radeon AMF. The replay buffer stays in memory. Recording uses GPU resources and may affect frame rates or battery life. Setup is unsigned, so Windows may show a warning. Desktop audio, including calls, is recorded by default. The microphone is off.

## New design in 0.2.15 and 0.2.16

Studio now has four pages: **Home**, **Clips**, **Games** and **Settings**. Everything from Recording, Updates and Tools is in Settings, under **Recording**, **Audio and keys**, **Advanced** and **App**.

Panels and buttons look like glass, with bent light at the edges. The glass is drawn once when a page changes. Nothing blurs or animates in the background, and none of it runs in the recorder.

Press Enter in a text field to run the button beside it. Esc closes Trim or More and no longer closes the window. The mouse wheel no longer changes a setting by accident. On small screens the window shrinks to fit.

## Using Studio

The first time Studio opens it lists running apps. Start your game, select it and choose **Add game**. The list hides browsers, chat apps and launchers. **Games → Add game** opens it again, and Ctrl+Alt+F9 inside a game still works. Shortcuts report through notifications and sounds and never open a window over the game.

**Games** lets you select a remembered executable and override resolution, frame rate, bitrate, encoder or codec. Each Default field follows Settings. **Use defaults** removes the overrides for that game. Save a replay before changing its profile. Audio, storage and privacy stay global. Profiles live locally in profiles.json.

**Clips** loads thumbnails for visible recordings on demand. Select a clip and choose Play or double-click it. Drag the seek bar or skip five seconds, adjust volume, mute or switch playback and microphone tracks on dual-track Replay150 clips. Changing tracks reopens the clip near the current position. Select another clip or leave Clips to release playback. The app's own FFmpeg decodes clips in a separate process, so no Windows codec is needed. **Enlarge** fills the page. Space plays or pauses, the arrow keys skip, F enlarges and M mutes. If a clip cannot play, choose **More → Other player**.

The preview cache holds up to twelve 352 × 198 BGRA images in Studio memory. Closing Studio leaves the tray recorder running. No playback component runs in the capture loop.

The window follows the Windows display scale set at sign-in. A recording that cannot be decoded shows No preview. If automatic cleanup cannot delete an old clip because it is open, the clip stays managed and is removed after a later save.

Clips saved from this version show their game and length. Filter by game or favorites. **More** lets you add a title without changing the file name, open another player or move a clip to the Recycle Bin. The list updates after each save and whenever you open Clips.

**Trim** opens the cutting tools, where **Set start** and **Set end** copy the current playback time into the trim fields. Titles, games and favorites live locally in clips.json. If that file is damaged, automatic cleanup deletes nothing until it is moved away.

Favorites are never removed by automatic cleanup and do not count toward its limit. Deleting one yourself still works.

**Settings → Recording** opens with three quality presets and the common options. Encoder, codec, buffer limit and adaptive recording are under **Advanced**. **Save sound** is on by default. Choose Glass, Bubble, Marimba or Arcade; picking one plays it. A low falling sound means the replay was not saved. Short single sounds confirm adding or removing a game with the shortcut. The Windows notification is silent while the sound is on. With desktop audio recording, the tone can be heard in the next clip.

While a game records, the check that decodes a one-second sample now backs off from every 25 seconds to every 100 seconds when footage is healthy. A sharp drop in segment size triggers an earlier check. These checks run at idle CPU priority. The effect on frame times has not been measured.

**Playing on a stretched resolution?** Windows captures the picture before your display stretches it. Set **Settings → Recording → Picture shape** to **Stretch to 16:9** (or 16:10 for a 16:10 screen) and saved replays match what you see. It applies to every game. Leave it on Original for games in a normal window.

The browser view was removed in 0.2.11. Studio covers everything it did.

## Reliability tools in 0.2.9

Open **Studio → Settings → App** for these controls. Battery saver and automatic cleanup start off.

- Battery saver caps capture at 30 FPS when Windows reports battery power. A power change that changes the cap can briefly interrupt capture. The configured rate remains unchanged.
- Cleanup permanently deletes the oldest managed MP4s after a successful save, up to the selected limit. Only new clips saved while enabled are tracked, including tests. Previously managed clips can be removed after re-enabling. The newest save stays even if it alone exceeds the limit. Trims, fallback TS files and untracked files are excluded. Move important clips elsewhere before enabling. Changing save folders starts a separate list on the next managed save.
- Export diagnostics writes Replay150-diagnostics.json in the app folder and opens that folder. The local report includes recorder settings and recent events without paths, media or game names. Review it before attaching it to a bug report.

Desktop and microphone capture follow Windows default device changes. Switching hardware may briefly mute an affected track. Capture checks distinguish black, static and undecodable samples. Two consecutive undecodable samples trigger a restart. Static menus and dark scenes only trigger warnings. A monitor change or a long pause between checks can restart capture, retaining compatible buffered segments.

## Adaptive recording in 0.2.8

Open Studio → Settings → Advanced → Adaptive recording. The default is Off. Applying capture settings clears the current buffer. Save any wanted footage first.

When enabled, Replay150 measures completed video seconds against elapsed time. Two consecutive 12-second intervals below 80% speed lower capture from 60 or 45 FPS to 30, or from 30 to 24. At 24 FPS nothing changes. This can ease recording load at the cost of less smooth motion. It does not measure in-game FPS or change game settings, resolution, or bitrate.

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

- Left-click the tray icon or launch Replay150 from Start to open the native Windows dashboard. Right-click for quick controls.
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

## Benchmark v4

[Download the separate benchmark for Windows x64](https://raw.githubusercontent.com/auezbekovvers123-source/Replay150/be527727d84e2b6060d33c436bd8527f42f28989/Replay150-Benchmark-v4.exe)

Install Replay150 first, quit it from the tray and run the benchmark. Choose **No** for the quick video-only test (about 11 minutes) or **Yes** for the full 150-second test with desktop audio (about 72 minutes). Full mode includes desktop calls and notifications. Temporary clips are removed on normal exit.

Both modes compare NVENC and AMF at 720p30, 720p60, 1080p30 and 1080p60. Reports include frame times, save times and system resource readings where supported. Look in **Videos → Replay150 Benchmarks** for the HTML and JSON reports. Results include a comparison with the previous compatible report when available. Restart Replay150 after benchmarking to refresh Auto.

## Your first replay

1. Quit any older copy from the tray. Run **Replay150-Setup.exe** and confirm once. It includes FFmpeg, launches immediately and starts at sign-in. This beta is unsigned, so Windows may show a publisher warning.
2. NVIDIA is the default. On hybrid systems try **Settings → Advanced → Encoder → Auto**. Radeon users can choose **AMD Radeon (AMF)** or **AMD AMF Compatibility**.
3. With your game focused, press **Ctrl+Alt+F9** once. Return to the game after confirming. Repeat for each new game.
4. Press **Alt+F10** to save what has buffered so far. Find clips in **Videos → Replay150**. If another recorder uses that shortcut, change it in Studio.

**Privacy** — Replay150 captures the game window while a remembered game is focused, including visible overlays. Desktop audio includes calls and notifications. The mic is off by default. Restoring defaults asks for confirmation before re-enabling desktop audio.

Open Studio from the tray to change quality, frame rate, duration or audio. To remove the app, quit it and use **Windows Settings → Apps → Installed apps**. Clips and preferences stay on disk.

[User guide](README.txt) · [Testing checklist](TESTING.md) · [FFmpeg build and source](FFmpeg.txt)

## Build on Windows

With Go and NSIS 3 installed, place the Gyan Essentials ffmpeg.exe in the repository root and run in PowerShell.

```powershell
go build -buildvcs=false -ldflags="-H windowsgui -s -w" -o Replay150.exe .
makensis /DFFMPEG=ffmpeg.exe setup.nsi
```

Build the optional benchmark with `build-benchmark.cmd`.

Installer SHA-256 for 2.3 beta 1 — `3b65e77b41b88a3e7122036168f328dfa844aca77fc4c58bcf00b2d16619082d`

Benchmark SHA-256 — `8f15eb8c94ec01fe4fe77e6933a478517d3180358ae69ead64c1aaa623e216f2`
