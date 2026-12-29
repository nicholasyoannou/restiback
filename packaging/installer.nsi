; Installs Restiback for the current user, without administrator rights.
; Built by build.ps1. Silent: Restiback-x.y.z-setup.exe /S
Unicode true
ManifestDPIAware true
RequestExecutionLevel user
SetCompressor /SOLID lzma

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"

!ifndef NAME ; tests build a copy with another name, which cannot touch a real installation
  !define NAME "Restiback"
!endif
!define EXE "${NAME}.exe"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${NAME}"
!define WEBVIEW "Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

Name "${NAME}"
OutFile "..\bin\${NAME}-${VERSION}-setup.exe"
InstallDir "$LOCALAPPDATA\Programs\${NAME}"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${NAME}"
VIAddVersionKey "FileDescription" "${NAME} setup"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "MIT License"

!define MUI_ICON "..\assets\icon.ico"
!define MUI_UNICON "..\assets\icon.ico"
!define MUI_FINISHPAGE_RUN "$INSTDIR\${EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "Open ${NAME}"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Section
  ; The new program closes any running copy, wherever that is. It refuses while a backup or restore is at work.
  InitPluginsDir
  File "/oname=$PLUGINSDIR\${EXE}" "..\bin\${EXE}"
  DetailPrint "Closing ${NAME}"
  nsExec::ExecToLog '"$PLUGINSDIR\${EXE}" stop'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_OK|MB_ICONEXCLAMATION "${NAME} is backing up or restoring right now. Wait until it is done, or stop it in ${NAME}, then run this setup again. Nothing was changed." /SD IDOK
    SetErrorLevel 2
    Abort "Not installed: a backup or restore is running."
  ${EndIf}

  ; Windows 11 has WebView2 built in. Windows 10 may not.
  SetRegView 64
  ReadRegStr $1 HKLM "SOFTWARE\WOW6432Node\${WEBVIEW}" "pv"
  ${If} $1 == ""
    ReadRegStr $1 HKCU "Software\${WEBVIEW}" "pv"
  ${EndIf}
  ${If} $1 == ""
    DetailPrint "Installing Microsoft WebView2"
    File "/oname=$PLUGINSDIR\webview2.exe" "MicrosoftEdgeWebview2Setup.exe"
    ExecWait '"$PLUGINSDIR\webview2.exe" /silent /install'
  ${EndIf}

  SetOutPath "$INSTDIR"
  File "..\bin\${EXE}"
  File "/oname=LICENSE.txt" "..\LICENSE"
  File "..\bin\THIRD-PARTY.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\${NAME}.lnk" "$INSTDIR\${EXE}"

  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "${NAME}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\${EXE}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  SectionGetSize 0 $2
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" $2

  ; "Update now" in the program runs this setup silently and expects to be opened again.
  ${GetParameters} $3
  ClearErrors
  ${GetOptions} $3 "/RELAUNCH" $4
  ${IfNot} ${Errors}
    Exec '"$INSTDIR\${EXE}"'
  ${EndIf}
SectionEnd

Section "Uninstall"
  StrCpy $1 ""
  MessageBox MB_YESNO|MB_DEFBUTTON2|MB_ICONQUESTION "Also remove your settings, history and saved backup password from this PC?$\r$\n$\r$\nYour backups are not deleted either way. If you choose Yes, you need your own copy of the backup password to open them again." /SD IDNO IDNO keep
  StrCpy $1 "--forget"
  keep:
  nsExec::ExecToLog '"$INSTDIR\${EXE}" uninstall $1'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_OK|MB_ICONEXCLAMATION "${NAME} is still busy with a backup, a restore or uploads to a cloud drive. Wait until that is done, then uninstall again." /SD IDOK
    SetErrorLevel 2
    Abort "Not uninstalled: ${NAME} is busy."
  ${EndIf}
  Delete "$INSTDIR\${EXE}"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\THIRD-PARTY.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\${NAME}.lnk"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd
