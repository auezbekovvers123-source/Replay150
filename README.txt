Replay150 | Windows 11 x64 | NVIDIA RTX 3060 Laptop

Quit any previous Replay150 from its tray icon before updating.
Extract the complete ZIP into a fresh folder. Disable NVIDIA Instant Replay
to free Alt+F10. Run Replay150.exe and accept the sign-in prompt once.
No OBS or admin account required. The app is unsigned. Source is included.
The installer writes to %LOCALAPPDATA%\Replay150 and registers Replay150
under your Windows account's Run key.

First game
Plug in, focus the actual game window and press Ctrl+Alt+F9 once. Dismiss
the confirmation and return to the game. This remembers its executable
path in games.json. Repeat for each game. Press the same shortcut again
to remove a game or choose Forget all games in the tray to reset the list.
Any focused window from a selected executable can be recorded. Avoid
selecting browsers, launchers or shared hosts. All default playback audio
including calls can be heard in clips. Microphone input is off.

The app checks focus and AC power once per second. It waits when AC
status is unknown. Switching away or unplugging stops capture and keeps
the last buffer available to save for 30 seconds or until capture resumes,
whichever is sooner. Manual pause discards it. Each restart starts empty.
Idle in a focused game still counts as playing.

Test
Check for a green tray icon. Hover for audio status. Play for 15 seconds,
press Alt+F10, then use Open clips in the tray and play the .ts in VLC.
Clips go to %USERPROFILE%\Videos\Replay150. After warmup you get about
150 seconds ending at the last complete one-second segment. Save before
switching away for best results. After changing audio devices refocus the
game. If capture fails, try borderless mode, check capture.log via the tray,
update NVIDIA drivers and switch away then back. Some games block capture.

Performance
Fixed 1280x720 at 30 fps. Windows Graphics Capture scales on the GPU and
passes D3D11 frames to NVIDIA NVENC. No CPU frame download fallback.
Hybrid laptops may still copy across adapters. Target rates are 4 Mbps H.264
and 128 kbps AAC. About 77 MB of payload for 150 seconds plus container,
buffers and application resources. Check frame times and 1% lows with and
without capture in the same game. Live Windows performance is unverified.

Uninstall
Uncheck Start at sign-in, quit, delete %LOCALAPPDATA%\Replay150 and the
extracted folder. Saved clips are separate.

Build from source with Go for Windows amd64 in the source directory
go build -buildvcs=false -ldflags="-H windowsgui -s -w" -o Replay150.exe .
FFmpeg is a separate unmodified executable from Gyan's essentials package.
See FFmpeg.txt and FFmpeg-License.txt for its source, features and GPL terms.
