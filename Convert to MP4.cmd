@echo off
setlocal DisableDelayedExpansion
if "%~1"=="" (
 echo Drag existing TS files onto this converter.
 pause
 exit /b 1
)
:next
"%~dp0ffmpeg.exe" -hide_banner -loglevel error -nostdin -n -i "%~f1" -map 0:v:0 -map 0:a:0? -c copy "%~dpn1.mp4"
if errorlevel 1 (
 echo Conversion failed or MP4 already exists. Original kept.
 pause
)
shift
if not "%~1"=="" goto next
