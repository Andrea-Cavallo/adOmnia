; adOmnia Windows installer (NSIS 3, Unicode).
;
; Per-user install: no administrator rights, no UAC prompt. The application goes to
; %LOCALAPPDATA%\Programs\adOmnia, the same folder scripts/install.ps1 uses, so the
; in-app updater can replace adomnia.exe in place without elevation.
;
; Build (from the repository root, after `wails3 task windows:build`):
;   makensis /DVERSION=1.2.3 /DVI_VERSION=1.2.3.0 build\windows\installer\adomnia.nsi
; Optional: /DAPP_EXE=<path to adomnia.exe> /DOUTFILE=<path to setup.exe>
;           /DADOMNIA_SHIM=<path to the WSL/Git Bash launcher>
;           /DADOMNIA_CMD=<path to the cmd/PowerShell launcher>
;
; Silent install / upgrade: adomnia-setup.exe /S [/D=C:\path]   (/D must be last)
; Silent uninstall:        "%LOCALAPPDATA%\Programs\adOmnia\uninstall.exe" /S
;
; User data (%APPDATA%\adomnia: workspaces, collections, settings, vault) is never
; touched by an install or an upgrade. The uninstaller removes it only when the user
; explicitly ticks the option, and never in silent mode.

Unicode true
ManifestDPIAware true
ManifestSupportedOS all

!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "LogicLib.nsh"
!include "WinMessages.nsh"
!include "x64.nsh"

!ifndef VERSION
  !error "Pass the release version: makensis /DVERSION=1.2.3 ..."
!endif
!ifndef VI_VERSION
  !define VI_VERSION "0.0.0.0"
!endif
!ifndef APP_EXE
  !define APP_EXE "..\..\..\bin\adomnia.exe"
!endif
!ifndef OUTFILE
  !define OUTFILE "..\..\..\dist\adomnia-${VERSION}-windows-amd64-setup.exe"
!endif
; Command launchers (repo: build\windows\launchers) installed in $INSTDIR\bin
; (the bin\code pattern of VS Code).
!ifndef ADOMNIA_SHIM
  !define ADOMNIA_SHIM "..\launchers\adomnia"
!endif
!ifndef ADOMNIA_CMD
  !define ADOMNIA_CMD "..\launchers\adomnia.cmd"
!endif

!define APP_NAME "adOmnia"
!define APP_EXE_NAME "adomnia.exe"
!define PUBLISHER "Andrea Cavallo"
!define HOMEPAGE "https://github.com/Andrea-Cavallo/adOmnia"
!define RELEASES_PAGE "https://github.com/Andrea-Cavallo/adOmnia/releases"
; The updater reads this key to recognise an installed copy and keeps DisplayVersion current.
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\adOmnia"
; Staged copy the in-app updater may leave next to the executable after a failed swap.
!define UPDATER_STAGED ".adomnia.exe.update"
!define WEBVIEW2_CLIENT "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
!define WEBVIEW2_DOWNLOAD "https://go.microsoft.com/fwlink/p/?LinkId=2124703"

Name "${APP_NAME}"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\adOmnia"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText "${APP_NAME} ${VERSION}"
ShowInstDetails nevershow
ShowUninstDetails nevershow

VIProductVersion "${VI_VERSION}"
VIFileVersion "${VI_VERSION}"
VIAddVersionKey "ProductName" "${APP_NAME}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "${APP_NAME} ${VERSION} Setup"
VIAddVersionKey "CompanyName" "${PUBLISHER}"
VIAddVersionKey "LegalCopyright" "MIT License, ${PUBLISHER}"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "Install ${APP_NAME} ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "Local-first API and development toolbox.$\r$\n$\r$\n${APP_NAME} installs for your Windows account only: no administrator rights are needed, and updates install from inside the app.$\r$\n$\r$\nYour workspaces, collections and settings stay on this computer and are kept on upgrade."
!define MUI_COMPONENTSPAGE_NODESC
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE_NAME}"
!define MUI_FINISHPAGE_RUN_TEXT "Launch ${APP_NAME}"
!define MUI_FINISHPAGE_LINK "Release notes"
!define MUI_FINISHPAGE_LINK_LOCATION "${RELEASES_PAGE}/tag/v${VERSION}"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "..\..\..\LICENSE"
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_COMPONENTS
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

; Waits until adomnia.exe in $INSTDIR can be opened for writing, so an upgrade never
; half-replaces a running application. Silent runs fail instead of prompting.
!macro WaitForAppClosed UN
Function ${UN}WaitForAppClosed
  IfFileExists "$INSTDIR\${APP_EXE_NAME}" 0 done
  retry:
    ClearErrors
    FileOpen $0 "$INSTDIR\${APP_EXE_NAME}" a
    ${IfNot} ${Errors}
      FileClose $0
      Goto done
    ${EndIf}
    IfSilent 0 +3
      SetErrorLevel 2
      Quit
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "${APP_NAME} is still running.$\r$\n$\r$\nClose every ${APP_NAME} window, then click Retry." IDRETRY retry
    Quit
  done:
FunctionEnd
!macroend
!insertmacro WaitForAppClosed ""
!insertmacro WaitForAppClosed "un."

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "${APP_NAME} requires 64-bit Windows 10 or later."
    SetErrorLevel 1
    Quit
  ${EndIf}
FunctionEnd

; WebView2 ships with Windows 11 and current Windows 10. Its absence is reported once,
; with a link to Microsoft's installer; adOmnia cannot start without it.
Function WarnMissingWebView2
  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\${WEBVIEW2_CLIENT}" "pv"
  ${If} $0 == ""
    ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\${WEBVIEW2_CLIENT}" "pv"
  ${EndIf}
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    IfSilent done
    MessageBox MB_YESNO|MB_ICONINFORMATION "${APP_NAME} needs the Microsoft Edge WebView2 Runtime, which is not installed on this computer.$\r$\n$\r$\nOpen Microsoft's download page now?" IDNO done
    ExecShell "open" "${WEBVIEW2_DOWNLOAD}"
  ${EndIf}
  done:
FunctionEnd

; ── User PATH ──────────────────────────────────────────────────────────────────
; The install adds $INSTDIR\bin to the Path of the current user (HKCU), so the
; "adomnia" command works in cmd, PowerShell, WSL and Git Bash; the uninstaller
; removes exactly that entry again. Entries are matched whole and case-insensitively.

; Searches $R2 for $R3 and sets $R4 to the character offset of the first match,
; or to -1 when absent. StrCmp is case-insensitive.
!macro FindEntryFn UN
Function ${UN}FindEntry
  StrCpy $R4 -1
  StrLen $R5 $R2
  StrLen $R6 $R3
  StrCmp $R6 "" find_done
  StrCpy $R7 0
  find_loop:
    IntOp $R8 $R7 + $R6
    IntCmp $R8 $R5 find_check find_check find_done
  find_check:
    StrCpy $R9 $R2 $R6 $R7
    StrCmp $R9 $R3 find_found
    IntOp $R7 $R7 + 1
    Goto find_loop
  find_found:
    StrCpy $R4 $R7
  find_done:
FunctionEnd
!macroend
!insertmacro FindEntryFn ""
!insertmacro FindEntryFn "un."

; Appends $INSTDIR\bin to HKCU Environment\Path when the entry is not already there.
Function AddToUserPath
  ReadRegStr $0 HKCU "Environment" "Path"
  StrCpy $R2 ";$0;"
  StrCpy $R3 ";$INSTDIR\bin;"
  Call FindEntry
  IntCmp $R4 -1 add_path_missing add_path_done add_path_done
  add_path_missing:
    StrCmp $0 "" add_path_set
    StrCpy $0 "$0;$INSTDIR\bin"
    Goto add_path_write
  add_path_set:
    StrCpy $0 "$INSTDIR\bin"
  add_path_write:
    WriteRegExpandStr HKCU "Environment" "Path" $0
    SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "Environment" /TIMEOUT=5000
  add_path_done:
FunctionEnd

; Removes the exact entry AddToUserPath adds; every other entry is kept.
Function un.RemoveFromUserPath
  ReadRegStr $0 HKCU "Environment" "Path"
  StrCmp $0 "" remove_path_done
  StrCpy $R2 ";$0;"
  StrCpy $R3 ";$INSTDIR\bin;"
  Call un.FindEntry
  IntCmp $R4 -1 remove_path_done remove_path_done remove_path_cut
  remove_path_cut:
    StrLen $1 $R3
    IntOp $1 $1 - 1          ; cut ";$INSTDIR\bin" and keep the ";" of the next entry
    StrCpy $2 $R2 $R4        ; everything before the entry
    IntOp $3 $R4 + $1
    StrCpy $4 $R2 "" $3      ; everything after the entry
    StrCpy $0 "$2$4"         ; still ";"-wrapped
    StrCpy $0 $0 "" 1        ; drop the wrapper's leading ";"
    StrCmp $0 "" remove_path_write
    StrCpy $0 $0 -1          ; and its trailing ";"
  remove_path_write:
    WriteRegExpandStr HKCU "Environment" "Path" $0
    SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "Environment" /TIMEOUT=5000
  remove_path_done:
FunctionEnd

Section "${APP_NAME}" SecApp
  SectionIn RO
  SetOutPath "$INSTDIR"
  Call WaitForAppClosed
  SetOverwrite on
  File "/oname=${APP_EXE_NAME}" "${APP_EXE}"
  ; The "adomnia" command for cmd, PowerShell, WSL and Git Bash. A bare "adomnia"
  ; in WSL resolves only to the extension-less bin\adomnia script: WSL never falls
  ; back to adomnia.exe on the PATH (the VS Code bin\code pattern).
  CreateDirectory "$INSTDIR\bin"
  File "/oname=bin\adomnia" "${ADOMNIA_SHIM}"
  File "/oname=bin\adomnia.cmd" "${ADOMNIA_CMD}"
  Call AddToUserPath
!ifdef RG_EXE
  ; Find in Files uses the bundled ripgrep; without it the app falls back to its Go engine.
  File "/oname=bin\rg.exe" "${RG_EXE}"
!endif
!ifdef RG_LICENSE_DIR
  CreateDirectory "$INSTDIR\licenses"
  File "/oname=licenses\ripgrep-LICENSE-MIT" "${RG_LICENSE_DIR}\LICENSE-MIT"
  File "/oname=licenses\ripgrep-UNLICENSE" "${RG_LICENSE_DIR}\UNLICENSE"
!endif
  Delete "$INSTDIR\${UPDATER_STAGED}"
  WriteUninstaller "$INSTDIR\uninstall.exe"

  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "${PUBLISHER}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE_NAME},0"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "URLInfoAbout" "${HOMEPAGE}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "URLUpdateInfo" "${RELEASES_PAGE}"
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" "$0"

  Call WarnMissingWebView2
SectionEnd

Section "Start menu shortcut" SecStartMenu
  CreateShortCut "$SMPROGRAMS\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE_NAME}" "" "$INSTDIR\${APP_EXE_NAME}" 0
SectionEnd

Section "Desktop shortcut" SecDesktop
  CreateShortCut "$DESKTOP\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE_NAME}" "" "$INSTDIR\${APP_EXE_NAME}" 0
SectionEnd

; ── Uninstaller ──────────────────────────────────────────────────────────────

Section "-un.${APP_NAME}"
  Call un.WaitForAppClosed
  Call un.RemoveFromUserPath
  Delete "$INSTDIR\${APP_EXE_NAME}"
  Delete "$INSTDIR\${UPDATER_STAGED}"
  Delete "$INSTDIR\bin\adomnia"
  Delete "$INSTDIR\bin\adomnia.cmd"
  RMDir "$INSTDIR\bin"
  Delete "$INSTDIR\uninstall.exe"
  ; Only an empty folder is removed: files the user put there stay.
  RMDir "$INSTDIR"

  Delete "$SMPROGRAMS\${APP_NAME}.lnk"
  Delete "$DESKTOP\${APP_NAME}.lnk"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd

; Unticked by default, and never selected in a silent uninstall.
Section /o "un.Also delete my data (workspaces, collections, settings, vault)" SecUnData
  RMDir /r "$APPDATA\adomnia"
SectionEnd
