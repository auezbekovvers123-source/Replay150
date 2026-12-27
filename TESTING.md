# Replay150 Studio 2.1 beta

The Windows x64 build was cross-compiled on Linux. No Windows hardware measurements were collected.

## Reproduce automated checks

Use Go, FFmpeg and ffprobe on Linux. Run from the source directory.

    go test -v settings.go ring.go jobs.go clock.go studio.go settings_test.go reliability_test.go harness_test.go

Tests cover settings, encoder argument generation, audio clock catch-up, silent 60 FPS MP4, stale settings, header-only input, three queued saves, and 7,200 accelerated segment insertions. Synthetic clips use software encoding for testing. The shipping recording path remains hardware-only.

## Windows acceptance checks

1. Verify the registered game, encoder, save shortcut and audio source before play. Save a 15-second test with speech and visible motion. Verify both audio tracks separately if enabled.
2. Switch away for ten seconds and return to the same game. Save after five more seconds and confirm footage from both sides of the switch. Check the private desktop is absent. Focus detection polls once per second.
3. Save three clips quickly. Verify distinct names, opening and closing frames, durations and sound. Check a fourth request reports a full queue if all slots are occupied.
4. Change only the notification preference and confirm the buffered duration persists. Open a second Studio page, change audio in the first and confirm stale edits cannot restore it in the other.
5. Compare the same warm game benchmark three times each with Replay150 closed, NVENC active and AMF active. Keep power, resolution, FPS and graphics settings identical. Compare median FPS, 1% lows, memory and frame-time spikes while saving.
6. Before a stable release test extended play, sleep and resume, disconnected audio devices, unavailable folders, storage exhaustion, exclusive fullscreen and driver recovery. Inspect capture.log and verify actual saved media.
