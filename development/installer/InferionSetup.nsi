Unicode true
Name "Inferion"
OutFile "InferionSetup.exe"
InstallDir "$LOCALAPPDATA\Inferion\Stable"
RequestExecutionLevel user
SetCompressor /SOLID lzma
Icon "app-icon.ico"
UninstallIcon "app-icon.ico"
!include "MUI2.nsh"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\InferionLauncher.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Open Inferion and start Worker"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Function .onInit
  SetShellVarContext current
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "SetupCheck.exe"
  ExecWait '"$PLUGINSDIR\SetupCheck.exe"' $0
  IfErrors blocked
  StrCmp $0 "0" ok blocked
  blocked:
    MessageBox MB_OK|MB_ICONSTOP "Close Inferion Desktop and gracefully stop the existing Worker after active jobs and updates finish. Then run this installer again."
    Abort
  ok:
  IfFileExists "$INSTDIR\*.*" 0 fresh
    MessageBox MB_OK|MB_ICONSTOP "This stable pilot installer supports a fresh installation only. Uninstall the previous managed installation first. Existing node data will be preserved."
    Abort
  fresh:
FunctionEnd

Section "Inferion"
  SetShellVarContext current
  SetOutPath "$INSTDIR"
  File "InferionDesktop.exe"
  File "InferionLauncher.exe"
  File "InferionWorker.exe"
  File "app-icon.ico"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateDirectory "$SMPROGRAMS\Inferion"
  CreateShortcut "$SMPROGRAMS\Inferion\Inferion.lnk" "$INSTDIR\InferionLauncher.exe" "" "$INSTDIR\app-icon.ico"
  CreateShortcut "$DESKTOP\Inferion.lnk" "$INSTDIR\InferionLauncher.exe" "" "$INSTDIR\app-icon.ico"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\InferionStable" "DisplayName" "Inferion"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\InferionStable" "DisplayVersion" "0.8.30"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\InferionStable" "DisplayIcon" "$INSTDIR\InferionDesktop.exe"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\InferionStable" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\InferionStable" "NoModify" 1
  WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\InferionStable" "NoRepair" 1
SectionEnd

Function un.onInit
  SetShellVarContext current
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "SetupCheck.exe"
  ExecWait '"$PLUGINSDIR\SetupCheck.exe"' $0
  IfErrors blocked
  StrCmp $0 "0" ok blocked
  blocked:
    MessageBox MB_OK|MB_ICONSTOP "Inferion is still running. Do not force-stop an active Worker. Close Desktop and stop Worker safely before uninstalling."
    Abort
  ok:
FunctionEnd

Section "Uninstall"
  SetShellVarContext current
  Delete "$INSTDIR\InferionDesktop.exe"
  Delete "$INSTDIR\InferionLauncher.exe"
  Delete "$INSTDIR\InferionWorker.exe"
  Delete "$INSTDIR\app-icon.ico"
  Delete "$INSTDIR\Uninstall.exe"
  Delete "$SMPROGRAMS\Inferion\Inferion.lnk"
  RMDir "$SMPROGRAMS\Inferion"
  Delete "$DESKTOP\Inferion.lnk"
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\InferionStable"
  RMDir "$INSTDIR"
  ; Never remove InferionStable user data (identity, credentials, models, runtimes, logs).
SectionEnd
