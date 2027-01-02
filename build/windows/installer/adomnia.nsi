; adOmnia Windows installer (NSIS 3, Unicode).
;
; All black, like the app: every page, control and the title bar are painted by DarkPage
; below, whatever the Windows theme. The side panel and header bitmaps (the white adOmnia
; mark on black) come from scripts/generate-installer-assets.ps1 and are committed.
;
; Per-user install: no administrator rights, no UAC prompt. The application goes to
; %LOCALAPPDATA%\Programs\adOmnia, the same folder scripts/install.ps1 uses, so the
; in-app updater can replace adomnia.exe in place without elevation.
;
; Build (from the repository root, after `wails3 task windows:build`):
;   makensis /DVERSION=1.2.3 /DVI_VERSION=1.2.3.0 build\windows\installer\adomnia.nsi
; Optional: /DAPP_EXE=<path> /DOUTFILE=<path>
;           /DADOMNIA_SHIM=<path> /DADOMNIA_CMD=<path>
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
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\adOmnia"
!define UPDATER_STAGED ".adomnia.exe.update"
!define WEBVIEW2_CLIENT "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
!define WEBVIEW2_DOWNLOAD "https://go.microsoft.com/fwlink/p/?LinkId=2124703"

!define ASSETS_DIR "assets"

Name "${APP_NAME}"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\adOmnia"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText " "
SetFont "Segoe UI" 9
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

!include "dark-theme.nsh"

!define MUI_WELCOMEFINISHPAGE_BITMAP "${ASSETS_DIR}\welcome.bmp"
!define MUI_UNWELCOMEFINISHPAGE_BITMAP "${ASSETS_DIR}\welcome.bmp"
!define MUI_HEADERIMAGE
!define MUI_HEADERIMAGE_RIGHT
!define MUI_HEADERIMAGE_BITMAP "${ASSETS_DIR}\header.bmp"
!define MUI_HEADERIMAGE_UNBITMAP "${ASSETS_DIR}\header.bmp"

; ── Copy: technical, monospace voice, no marketing fluff ────────────────────
!define MUI_WELCOMEPAGE_TITLE "adOmnia ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "Your agent writes the code. adOmnia proves it works.$\r$\n$\r$\nCode Studio, APIs, databases, Kafka, load testing and diagrams in one native window.$\r$\n$\r$\nNo account, no cloud: your data stays on this machine. Installs for you only, without administrator rights.$\r$\n$\r$\nOpen source, MIT license."
!define MUI_COMPONENTSPAGE_TEXT_TOP "Select the components to install."
!define MUI_COMPONENTSPAGE_TEXT_COMPLIST "Components"
!define MUI_DIRECTORYPAGE_TEXT_TOP "Choose the install folder. Per-user, no admin rights."
!define MUI_DIRECTORYPAGE_TEXT_DESTINATION "Install folder"
!define MUI_INSTFILESPAGE_FINISHHEADER_SUB "Installation complete"
!define MUI_INSTFILESPAGE_FINISHHEADER_TEXT "adOmnia ${VERSION} has been installed."
!define MUI_FINISHPAGE_TITLE "Installation complete"
!define MUI_FINISHPAGE_TEXT "adOmnia ${VERSION} is ready.$\r$\n$\r$\nLaunch it from the Start menu, the desktop shortcut, or the adomnia command."
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE_NAME}"
!define MUI_FINISHPAGE_RUN_TEXT "Launch adOmnia"
!define MUI_FINISHPAGE_LINK "Release notes"
!define MUI_FINISHPAGE_LINK_LOCATION "${RELEASES_PAGE}/tag/v${VERSION}"
!define MUI_UNCONFIRMPAGE_TEXT_TOP "Remove adOmnia from this computer?"
!define MUI_UNCONFIRMPAGE_TEXT_LOCATION "Installed at:"
!define MUI_COMPONENTSPAGE_NODESC

; ── Pages ───────────────────────────────────────────────────────────────────
; MIT asks for no click-through, so there is no license page: the welcome page names it.
!insertmacro DarkPage WELCOME
!insertmacro DarkPage COMPONENTS
!insertmacro DarkPage DIRECTORY
!insertmacro DarkPage INSTFILES
!insertmacro DarkPage FINISH

!insertmacro DarkUnPage CONFIRM
!insertmacro DarkUnPage COMPONENTS
!insertmacro DarkUnPage INSTFILES

!insertmacro MUI_LANGUAGE "English"

; ── Init ────────────────────────────────────────────────────────────────────
Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "${APP_NAME} requires 64-bit Windows 10 or later."
    SetErrorLevel 1
    Quit
  ${EndIf}
FunctionEnd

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
; removes exactly that entry again. PowerShell edits the value: NSIS strings stop
; at 1024 characters and would destroy a longer Path.
!macro EditUserPath ACTION
  InitPluginsDir
  File "/oname=$PLUGINSDIR\user-path.ps1" "..\launchers\user-path.ps1"
  nsExec::ExecToLog '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$PLUGINSDIR\user-path.ps1" -Action ${ACTION} -Dir "$INSTDIR\bin"'
  Pop $0
  ${If} $0 == 0
    SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "STR:Environment" /TIMEOUT=5000
  ${Else}
    DetailPrint "The user Path was not changed ($0)."
  ${EndIf}
!macroend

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
  !insertmacro EditUserPath Add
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

; Right-click "Open with adOmnia" on files and folders, and adOmnia in the "Open with" list of source
; and text files. install-cli owns these registry entries (HKCU\Software\Classes), shared with
; portable copies; the Path it also checks is already set above.
Section "Open with adOmnia in File Explorer" SecExplorer
  nsExec::ExecToLog '"$INSTDIR\${APP_EXE_NAME}" install-cli'
  Pop $0
  ${If} $0 != 0
    DetailPrint "File Explorer entries not added ($0)."
  ${EndIf}
SectionEnd

Section "Desktop shortcut" SecDesktop
  CreateShortCut "$DESKTOP\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE_NAME}" "" "$INSTDIR\${APP_EXE_NAME}" 0
SectionEnd

; ── Uninstaller ──────────────────────────────────────────────────────────────

Section "-un.${APP_NAME}"
  Call un.WaitForAppClosed
  !insertmacro EditUserPath Remove
  ; Before the executable goes: it removes its own File Explorer entries.
  nsExec::ExecToLog '"$INSTDIR\${APP_EXE_NAME}" install-cli --remove'
  Pop $0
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
