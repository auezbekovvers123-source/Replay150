# PlayItBack 3.5.0

The Windows x64 build was cross-compiled on Linux. No Windows hardware measurements were collected.

## Reproduce automated checks

Use Go, FFmpeg and ffprobe on Linux. Run from the source directory.

    go test -tags benchmark -v settings.go ring.go jobs.go clock.go studio.go profiles.go gallery.go library.go health.go sound.go player.go reel.go logfile.go player_test.go capture_start_test.go library_test.go studio_next_test.go maintenance.go maintenance_test.go settings_test.go reliability_test.go harness_test.go selection.go selection_test.go update.go update_state.go update_test.go bench_stats.go bench_stats_test.go desktop.go desktop_test.go sync_test.go status.go status_test.go canvas.go shape.go typeset.go icons_data.go ui.go controls.go app.go app_home.go app_clips.go app_player.go app_games.go app_settings.go app_check.go check.go check_test.go canvas_test.go app_test.go

Tests cover settings, encoder argument generation, audio clock catch-up, silent 60 FPS MP4, stale settings, header-only input, three queued saves, and 7,200 accelerated segment insertions. Synthetic clips use software encoding for testing. The shipping recording path remains hardware-only.

## Windows acceptance checks

1. Verify the registered game, encoder, save shortcut and audio source before play. Save a 15-second test with speech and visible motion. Verify both audio tracks separately if enabled.
2. Switch away for ten seconds and return to the same game. Save after five more seconds and confirm footage from both sides of the switch. Check the private desktop is absent. Focus detection polls once per second.
3. Save three clips quickly. Verify distinct names, opening and closing frames, durations and sound. Check a fourth request reports a full queue if all slots are occupied.
4. Change only the notification preference and confirm the buffered duration persists. Open a second Studio page, change audio in the first and confirm stale edits cannot restore it in the other.
5. Compare the same warm game benchmark three times each with PlayItBack closed, NVENC active and AMF active. Keep power, resolution, FPS and graphics settings identical. Compare median FPS, 1% lows, memory and frame-time spikes while saving.
6. Before a stable release test extended play, sleep and resume, disconnected audio devices, unavailable folders, storage exhaustion, exclusive fullscreen and driver recovery. Inspect capture.log and verify actual saved media.

7. With a remembered game focused, move between monitors and resume from sleep. Verify fresh footage, successful playback and separate microphone audio after reconnecting USB headphones. Check that static menus do not restart FFmpeg.
8. Test Settings > General with a disposable clip folder. Check that cleanup is off by default, confirmation can be cancelled, and unrelated files, earlier clips and trims stay untouched. Inspect the exported JSON for private information. Unplug and reconnect at 60 FPS with battery saver on, then off.

## 3.5.0 Studio checks

- On a laptop with NVIDIA and AMD graphics, run the benchmark: both cards and Whole screen get a result. Auto then records with the better card.

- Copy a long clip for Discord, paste it in a chat and play it there. Repeat with a trimmed part and Copy Original File.

- Settings > Recording > Benchmark: run both tests on a PC with a graphics card. Check that recording starts in the Game window and Whole screen steps, the report opens and PlayItBack comes back.
- Decline the Windows permission prompt once. A message explains it and PlayItBack comes back.

- Register two games. Set Source and 60 FPS on one, leave the other global. Restart, verify inheritance, change the inactive profile and confirm the active buffer survives. Check game switching and reset.
- At 100%, 125% and 150% Windows scaling, navigate by keyboard. Check a large library, rapid scrolling, deletion during preview, changing folders and closing Studio during decoding.
- Drag the position bar while playing and paused. Arrow keys move five seconds and Page Up or Page Down ten.
- With a small cleanup limit in a disposable folder, preview the oldest clip while saving. Stop, save again and confirm the old clip is then removed.
- Save in two games and check the game, length and filter. Rename, favorite and delete a clip, including one that is playing. Restore it from the Recycle Bin and confirm its title returns.
- Alt+Tab to another program for two seconds and return. Capture.log must show no new start and the clip no gap. Stay away for ten seconds: recording must stop after about three.
- In a fullscreen game, compare Capture on Game window, on Whole screen and with recording paused: FPS, 1% lows and input delay. Settings must say that the whole screen is recorded. Check colors, a stretched resolution and the mouse pointer against a window clip.
- Update from 0.2.22 or 0.2.23. Start must list PlayItBack once and no Replay150. Settings, games, clips and the sign-in choice must be unchanged.
- After setup, the taskbar, Start menu, Task Manager and the installed apps list must show the logo, not a blank program icon. Check a pinned taskbar button from an older version too.
- Set Capture to Whole screen for one game only. Another game must still use its window.
- If Windows refused the whole screen, close and reopen the game. It must be tried again.
- On AMD Radeon, compare the colors of a new clip with the game and with an older clip.
- With Whole screen, Alt+Tab away and save. Nothing but the game may be in the clip. Try windowed mode, a second screen and a laptop whose screen runs on another graphics chip: each must record the window instead and say why.
- Press the save shortcut right after a clear event. The event must be in the clip.
- Compare frame-time spikes with 0.2.20 in the same scene, with sound and microphone on.
- Trim with both handles, by mouse and by keyboard. Play the selection, save it and check the copy.
- Save a clip with clear gunshots. The muzzle flash and the shot should line up. Save again after switching away from the game and back.
- Play a long clip and drag the position quickly. The picture must follow at once and the window must never freeze. Let go, then listen: sound must match the new place.
- Move the pointer across clips on the Clips page while a game runs. Compare its frame times. Nothing may keep decoding after leaving the page.
- Select several clips and delete them, with one of them open in another program. That one must stay and be reported.
- Run the recording check in a normal game, with the game muted, on the desktop only, and with a wrong encoder. Compare its FPS estimate with an in-game counter, recording on and paused.
- Update from Studio. Stop the download once, then finish it. Studio must reopen on the same page.
- With Picture shape on Automatic, play in stretched 4:3, in 4:3 with black bars and at the native resolution. Alt+Tab out and back: the replay must not be lost.
- In a stretched resolution, also try each fixed Picture shape. Circles in the game should look the same in the saved clip.
- Install fresh. Studio should open on the game picker, list a running game within two seconds and move to Home after adding it.
- In fullscreen, save, save with no buffer and add or remove a game with the shortcut. The game must keep focus every time and the tones must differ.
- With a small cleanup limit in a disposable folder, favorite the oldest managed clip and confirm later saves keep it.
- Compare frame-time spikes over ten minutes with 0.2.9. Freeze or cover the game picture and confirm a warning still appears.
- Play silent, playback-only, dual-track and HEVC clips. Verify both audio choices, pause, skip, mute, stop, external fallback and trim. Check that selecting another clip releases the file and returning to the tray leaves no preview process.
- Save during playback. Measure closed, open and playing Studio separately from the standalone benchmark.

## Updating from 2.1 beta 3

Use a public GitHub release tagged vX.Y.Z-beta.N or vX.Y.Z. Upload the
installer to the downloads branch first. Include both of these lines in
the release body, replacing COMMIT with the 40-character lowercase commit
ID and HASH with the 64-character lowercase SHA-256 of the exact installer.

~~~markdown
[Download Setup](https://raw.githubusercontent.com/auezbekovvers123-source/Replay150/COMMIT/Replay150-Setup.exe)
Installer SHA-256 — `HASH`
~~~

The hash detects a corrupt download. The release and installer share a
GitHub trust boundary. The hash does not authenticate the publisher.

On Windows, disable Start at sign-in and choose Check for updates. Choose
Later when it is ready and verify recording continues. Repeat, save a replay
and accept. Check the queued clip, settings, startup preference and version
after relaunch. Repeat with startup enabled and with an active trim.

## Studio 2.2 and Benchmark v4

- Choose Source. Verify native dimensions, including an odd-sized window rounded down to even pixels. Resize and verify a fresh buffer.
- Test direct Radeon input and force a startup failure. Verify Compatibility still uses AMF and displays the active encoder. Exercise the Auto setting with and without matching reports. Set REPLAY_TEST_REPORT to a local dual-GPU test fixture with AMD Compatibility winning at 720p30 and NVENC at 1080p60 to run the optional selection check.
- Stop the recorder process while the game is focused. Check recovery and continuity. Verify still menus warn without interrupting capture.
- Run build-benchmark.cmd from the repository root. Compare Quick and Full results separately. Check resource readings against Task Manager. GPU utilization is the mean of the busiest sampled engine across all adapters. VRAM is the sum of dedicated usage. Both are system-wide. Driver and counter availability vary.
- Full mode captures desktop audio. Run it in a quiet environment and avoid private calls. Check that each 150-second export contains audio. The tool checks that the track decodes but cannot establish whether the desktop was silent.

## Native Studio 2.3

- Launch PlayItBack from Start, then click the tray icon twice. Expect a single Studio window. Right-click still opens the tray menu.
- Close Studio and check Task Manager. The window process should exit while the tray recorder remains. Sign out and back in to check background-only startup.
- Open Settings, make an edit, then change another setting from the tray. Changing the outdated page should show a message, then the current settings.
- Check keyboard navigation, a saved clip in the default player, a trimmed copy, removing a remembered game and startup preferences. Test at different display scales.
- Use a continuous test tone and a separate microphone track. Check both tracks for gaps while saving clips, under load and after reconnecting an audio device.

## Capture start in 0.2.17

- Restart Windows, start a large game at once and focus it while it loads. Capture must begin, and `capture.log` must show `recording: first picture checked`.
- Force a failure, for example with a wrong encoder. Home and `capture.log` must both give the reason, and earlier attempts must stay in the log.

## Clip player and window in 0.2.16

- Play a clip on real Windows. Check picture, sound, sync, pause, seek, Enlarge and the microphone track. Unplug headphones during playback: the picture must continue.
- Listen to every save sound in a game at normal volume.
- Drag, minimize, restore and close the frameless window on Windows 10 and 11. If the window closes by itself, keep `studio-crash.txt` from the app's folder.

## New interface in 0.2.18

- Compare with 0.2.17 on real Windows 10 and 11: idle CPU and memory of the window process, and frame times in a game with Studio closed, open on another monitor and playing a clip.
- At 100%, 125%, 150% and 200% scale, and when moving the window between monitors with different scales, text must be sharp and nothing may overlap.
- Resize from every edge and corner, double-click the top, drag it to the top and sides of the screen, use Alt+Space and the three window buttons. A maximized window must not cover the taskbar, including on a second monitor.
- Leave Studio open while a fullscreen game starts, changes resolution and closes, and while Windows switches theme or locks. No Windows title bar may ever appear.
- The window corners and its shadow must be clean over light and dark windows, and other apps must be clickable right beside it.
- Switch between dark, light and matching Windows. Change the Windows theme while Studio is open.
- Turn off animation effects in Windows. Menus and pages must appear at once.
- Visit everything using only the keyboard. Then repeat with Narrator: it should read each control and message. This is new and unverified.
- With a replay ready, change resolution and cancel. The replay and the setting must stay.
- Game icons must look right, with clean edges, in both themes.
- Choose a clips folder, copy diagnostics, open the log, rename with accents and emoji.
