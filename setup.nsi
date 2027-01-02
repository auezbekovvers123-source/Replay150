Unicode true
Name "PlayItBack 3.4.0"
OutFile "Replay150-Setup.exe"
Icon "app.ico"
UninstallIcon "app.ico"
RequestExecutionLevel user
InstallDir "$LOCALAPPDATA\Replay150"
SetCompressor zlib
AutoCloseWindow true
Page instfiles
UninstPage uninstConfirm
UninstPage instfiles
!define START "Software\Microsoft\Windows\CurrentVersion\Run"
!define APP "Software\Microsoft\Windows\CurrentVersion\Uninstall\Replay150"

!macro CheckRunning
  System::Call 'kernel32::OpenMutexW(i 0x100000, i 0, w "Local\Replay150Solo") p.r0'
  StrCmp $0 0 ready
  System::Call 'kernel32::CloseHandle(p r0)'
  MessageBox MB_OK "Quit PlayItBack from the system tray and try again."
  Abort
  ready:
!macroend

!include FileFunc.nsh
Var upgrading
Function .onInit
  IfFileExists "$LOCALAPPDATA\Replay150\Replay150.exe" 0 fresh
  StrCpy $upgrading "yes"
  ${GetParameters} $0
  StrCmp $0 "/UPDATE" waitForExit
  MessageBox MB_OKCANCEL "Update PlayItBack and keep your sign-in preference, settings and clips?" IDOK waitForExit
  Abort
  waitForExit:
  StrCpy $1 100
  retry:
  System::Call 'kernel32::OpenMutexW(i 0x100000, i 0, w "Local\Replay150Solo") p.r0'
  StrCmp $0 0 approved
  System::Call 'kernel32::CloseHandle(p r0)'
  Sleep 100
  IntOp $1 $1 - 1
  IntCmp $1 0 blocked blocked retry
  blocked:
  MessageBox MB_RETRYCANCEL "Quit PlayItBack from the tray, then click Retry." IDRETRY waitForExit
  Abort
  fresh:
  !insertmacro CheckRunning
  MessageBox MB_OKCANCEL "Install PlayItBack and start it at sign-in?$\r$\n$\r$\nPlayItBack opens after setup so you can pick your games. Only those games are recorded, including on battery. Press Alt+F10 to save.$\r$\n$\r$\nDesktop audio is on by default and includes calls. The microphone is off.$\r$\n$\r$\nRadeon users should select AMD AMF in tray settings." IDOK approved
  Abort
  approved:
FunctionEnd

Section
  StrCpy $INSTDIR "$LOCALAPPDATA\Replay150"
  SetOutPath "$INSTDIR"
  File "Replay150.exe"
  File /oname=ffmpeg.exe "${FFMPEG}"
  File "README.txt"
  File "FFmpeg.txt"
  File "FFmpeg-License.txt"
  ; It can still run from a benchmark. Windows allows renaming it then, not replacing it.
  Delete "$INSTDIR\PresentMon.old"
  Rename "$INSTDIR\PresentMon.exe" "$INSTDIR\PresentMon.old"
  SetOverwrite try
  File "PresentMon.exe"
  SetOverwrite on
  Delete "$INSTDIR\PresentMon.old"
  File "/oname=PresentMon-License.txt" "assets/PresentMon-LICENSE.txt"
  File "/oname=Inter-License.txt" "assets/Inter-LICENSE.txt"
  File "/oname=Phosphor-License.txt" "assets/Phosphor-LICENSE.txt"
  Delete "$INSTDIR\Geist-License.txt" ; Shipped with the former browser view.
  File "Convert to MP4.cmd"
  ClearErrors
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  Delete "$SMPROGRAMS\Replay150.lnk" ; The name before 0.2.24.
  CreateShortcut "$SMPROGRAMS\PlayItBack.lnk" "$INSTDIR\Replay150.exe" "--open"
  StrCmp $upgrading "yes" +2
  WriteRegStr HKCU "${START}" "Replay150" '"$INSTDIR\Replay150.exe"'
  WriteRegStr HKCU "${APP}" "DisplayName" "PlayItBack"
  WriteRegStr HKCU "${APP}" "DisplayVersion" "3.4.0"
  WriteRegStr HKCU "${APP}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${APP}" "DisplayIcon" "$INSTDIR\Replay150.exe"
  System::Call 'shell32::SHChangeNotify(i 0x8000000, i 0, p 0, p 0)' ; Shows the new icon without signing out.
  StrCmp $upgrading "yes" 0 +3
  Exec '"$INSTDIR\Replay150.exe"'
  Goto +2
  Exec '"$INSTDIR\Replay150.exe" --open'
  IfErrors 0 +2
  MessageBox MB_OK "Setup could not complete all steps. Check your account permissions and run Setup again."
SectionEnd

Section "Uninstall"
  !insertmacro CheckRunning
  StrCpy $INSTDIR "$LOCALAPPDATA\Replay150"
  DeleteRegValue HKCU "${START}" "Replay150"
  DeleteRegKey HKCU "${APP}"
  DeleteRegValue HKCU "Software\Microsoft\DirectX\UserGpuPreferences" "$INSTDIR\Replay150.exe"
  DeleteRegValue HKCU "Software\Microsoft\DirectX\UserGpuPreferences" "$INSTDIR\ffmpeg.exe"
  Delete "$SMPROGRAMS\PlayItBack.lnk"
  Delete "$INSTDIR\Replay150.exe"
  Delete "$INSTDIR\ffmpeg.exe"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\FFmpeg.txt"
  Delete "$INSTDIR\FFmpeg-License.txt"
  Delete "$INSTDIR\PresentMon.exe"
  Delete "$INSTDIR\PresentMon.old"
  Delete "$INSTDIR\PresentMon-License.txt"
  RMDir /r "$INSTDIR\Share" ; Copies made for Discord. Never holds the clips themselves.
  Delete "$INSTDIR\Benchmark\*.*"
  RMDir "$INSTDIR\Benchmark"
  Delete "$INSTDIR\Inter-License.txt"
  Delete "$INSTDIR\Phosphor-License.txt"
  Delete "$INSTDIR\Geist-License.txt"
  Delete "$INSTDIR\Convert to MP4.cmd"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
