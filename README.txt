Replay150 Studio 0.2.10 Preview | Windows 11 x64 | NVIDIA NVENC or AMD Radeon AMF

Quit any previous Replay150 from its tray icon before updating.
Run Replay150-Setup.exe and confirm installation once. Free Alt+F10 if
NVIDIA Instant Replay uses it. No OBS or admin account required.
This beta is unsigned.
The installer writes to %LOCALAPPDATA%\Replay150 and registers Replay150
under your Windows account's Run key.

Studio 0.2.10
Open Games to customize video settings per remembered executable.
Global fields follow Recording. Save first before changing an active profile.
In Clips, select a replay and choose Play. Use the audio button for dual-track
clips. If Windows cannot decode the clip, choose Open externally.
Favorites are kept by automatic cleanup. Delete uses the Recycle Bin.
Save sound in Recording plays a tone after each save. It starts on.

2.2 capture changes
Source resolution keeps the initial game window size rounded down to even
pixels. Resizing the window starts a fresh buffer. Save first.
Auto uses the newest matching local benchmark with three valid H.264
runs per encoder for the chosen resolution and FPS. It favors 1% lows
when they differ by more than about 5%, then lower median FPS loss.
Without matching results it prefers NVIDIA when present. Restart after
benchmarking or reselect Auto. The tray shows the active encoder.
Radeon tries direct AMF input and retries with CPU color conversion on
startup failure. Compatibility selects this path immediately. Encoding
stays on the GPU. Conversion may cost CPU time, especially at 1080p60.
Frame rate, resolution and bitrate never adapt to load.
The recorder retries crashes and stalls. It can reuse complete segments
for the same game and encoder for up to 30 seconds. Repeated still or dark
samples and falling throughput trigger warnings. Static menus may trigger
false alarms. A warning alone does not discard the recording.

Reliability changes
Settings submitted from an outdated Studio page are rejected. Reload and
review the current choices before trying again. If your settings file
is unreadable, audio defaults to off. Alt+F4 cannot be assigned.
Notifications, hotkeys, save path and update checks keep the buffer.
Storage lets you cap retained segment capacity. Automatic uses your
duration and bitrate. Extra RAM is used for working buffers, active saves,
the recorder and the app. The displayed MB figure counts encoded data.
Up to three saves can be outstanding. Further requests show a warning.
The tray reports buffered seconds and file write time. The green icon
requires a recent stream and a decoded nonblack sample at session startup.
A dark loading screen can delay it. Saved clips are checked for an opening
frame. These checks cannot guarantee continuous picture or audible sound.
The app fills short missing audio intervals with silence. An audio stall
over two seconds restarts capture. Try a test clip after any driver change.

Desktop Studio
Left-click the tray icon or launch Replay150 from the Start menu.
Closing Studio releases the window process. The tray app keeps running.
The recorder still follows the foreground game rule. Switching to Studio
pauses capture and keeps the previous game buffer for up to 30 seconds.
Overview shows saved history, recorder CPU and memory, and recent saves.
Recording sets capture quality, sound, keyboard shortcuts and clip location.
Apply commits changes and Reload discards unapplied edits.
Clips opens a replay in the default Windows player. Enter start and end
times in seconds to save a trimmed copy. Games lists registered paths.
Use the in-game shortcut to add a game or remove it from Games.
Updates manages automatic checks and start at sign-in.
Playback and microphone audio use Windows timestamps and a shared 150 ms
reserve. A disconnected input retries every two seconds. Its track stays
silent during reconnection while other tracks continue.

Optional browser view
Right-click the tray icon and select Browser view. This starts a local
server that expires after a few minutes without requests. Avoid sharing
its URL. Reopen Browser view if the address expires.
Capture groups video settings with a replay length slider. Use Audio for
recording sources, Controls for hotkeys, Storage for the save folder and
Clips for playback and trimming. Discard reverts unsaved changes.
The embedded Geist font is licensed under the SIL OFL (Geist-License.txt).

The Performance, Balanced and Quality buttons change resolution,
frame rate and bitrate. Apply settings to save. Alt + F1 through F12 (except F4)
saves and Ctrl + Alt + F1 through F12 (except F4) registers a game, with one key
chosen per action. Other apps may reserve keys. Windows settings and
Do Not Disturb can suppress save notifications. The tray retains the
latest save status. Capture runs below normal priority and retries
while the registered game stays focused, with increasing delays up to 20 seconds.

Audio and clips
Desktop audio includes calls and notifications by default. Game only
uses Windows 11 process loopback including child processes. It can miss
game audio produced by other processes. If unavailable, this track
stays silent. Optional default microphone capture adds a separate
second AAC track. Select the second audio track in VLC or use a video
editor to mix both. Microphone permission for desktop apps is needed.
These Windows audio features are experimental. Test before relying on them.

H.264 is the default. Optional HEVC needs compatible hardware and playback
software. Clips lists Replay150 MP4s in the selected folder. Trim creates
a copy at nearby keyframes. Browser codec support varies. Use VLC if needed.
Optional update checks contact GitHub once when enabled, on startup and
daily. Beta builds include beta releases. Choose Check for updates from
the tray to download and verify Setup. Save your replay before confirming
the restart. Existing clips, settings and sign-in preferences are retained.
https://github.com/auezbekovvers123-source/Replay150/releases

Hardware encoder
NVIDIA NVENC is selected by default. For Radeon, open the tray menu and
choose Settings > Encoder > AMD Radeon (AMF) before starting your game.
This choice persists across restarts and quality resets. On AMD you need
a Radeon GPU with hardware H.264 encoding and a current driver with AMF.
Both hardware paths need Windows testing. There is no software encoder.

Settings
Right-click Replay150 in the tray and open Settings. The checked options
are saved automatically in %LOCALAPPDATA%\Replay150\settings.json.
Save before changing capture settings. Only recording or buffer changes
clear the buffer. Saved files and game registrations stay in place.
Choose Source or 540p through 1440p, 24 to 60 FPS, 2 to 20 Mbps, 15 seconds to
5 minutes, desktop audio off or 96 to 256 kbps, and cursor visibility.
The clip size estimate excludes overhead. Higher bitrate and longer
duration use more RAM. At 20 Mbps for 5 minutes, allow at least 760 MB
plus overhead. Higher FPS and resolution can increase GPU load.
After confirmation, Restore defaults returns to 720p30, 4 Mbps, 2:30, 128 kbps, cursor hidden.

First game
Open Studio, start your game and pick it from the list. You can also
focus the game and press Ctrl+Alt+F9 once. This remembers its executable
path in games.json. Repeat for each game. Press the same shortcut again
to remove a game or choose Forget all games in the tray to reset the list.
Any focused window from a selected executable can be recorded. Avoid
selecting browsers, launchers or shared hosts. By default all playback audio
including calls can be heard in clips. Microphone input defaults to off.

The app checks focus once per second on both battery and AC power.
Recording uses battery power. Switching away stops capture and keeps
the last buffer available to save for 30 seconds. Return to the same game
within that window to resume the replay. Complete segments are joined
without the time spent away. A different game, manual pause or quitting
clears that history. The last partial second may be lost at each switch.
Idle in a focused game still counts as playing.

Test
Check for a green tray icon. Hover for audio status. Play for 15 seconds,
press Alt+F10, then use Open clips in the tray and play the saved MP4.
Audio and video are copied without re-encoding. A failed MP4 conversion
triggers a warning and an attempt to rescue the replay as a TS file.
Clips go to %USERPROFILE%\Videos\Replay150. After warmup you get about
the selected replay length (default 150 seconds) ending at the last complete one-second segment. Save before
switching away for best results. After changing audio devices refocus the
game. If capture fails, try borderless mode, check capture.log via the tray,
update GPU drivers and switch away then back. Some games block capture.

Performance
Default 1280x720 at 30 fps. Windows Graphics Capture scales on the GPU and
uses D3D11 frames. AMD Compatibility downloads frames for conversion.
Hybrid laptops may still copy across adapters. Default rates are 4 Mbps H.264
and 128 kbps AAC. About 77 MB of payload for 150 seconds plus container,
buffers and application resources. Check frame times and 1% lows with and
without capture in the same game. Live Windows performance is unverified.

Uninstall
Quit Replay150 from the tray. In Windows Settings > Apps > Installed apps,
uninstall Replay150 Studio. Settings and saved clips are retained.

Build from source with Go for Windows amd64 in the source directory
go build -buildvcs=false -ldflags="-H windowsgui -s -w" -o Replay150.exe .
FFmpeg is a separate unmodified executable from Gyan's essentials package.
See FFmpeg.txt and FFmpeg-License.txt for its source, features and GPL terms.
