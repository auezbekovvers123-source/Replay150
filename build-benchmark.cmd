@echo off
setlocal
cd /d "%~dp0"
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
go build -tags benchmark -buildvcs=false -ldflags="-H windowsgui -s -w" -o Replay150-Benchmark.exe bench_counters_windows.go gpu_windows.go audio.go process_windows.go clock.go bench_dx_windows.go scene_shader.go bench_stats.go bench_windows.go selection.go settings.go ring.go jobs.go
