; Dark theme for the adOmnia installer: include after MUI2.nsh and LogicLib.nsh, define the
; pages with DarkPage / DarkUnPage. Kept apart so a preview script can show every page
; without installing anything.

!include "WinMessages.nsh"

; ── Look: black surfaces, white text, the adOmnia mark ──────────────────────
!define DARK_BG 000000
!define DARK_FIELD 141414
!define DARK_TEXT F2F2F2
!define DARK_MUTED 9A9A9A
; The same colors as COLORREF (0x00BBGGRR) for common-control messages.
!define DARK_BG_REF 0x000000
!define DARK_FIELD_REF 0x141414
!define DARK_TEXT_REF 0xF2F2F2
!define DARK_BAR_REF 0xFFFFFF

!define MUI_BGCOLOR ${DARK_BG}
!define MUI_TEXTCOLOR ${DARK_TEXT}
!define MUI_FINISHPAGE_LINK_COLOR ${DARK_MUTED}
; Checkboxes without visual style, so their text takes the light color.
!define MUI_FORCECLASSICCONTROLS

!macro DarkPage PAGE
  !define MUI_PAGE_CUSTOMFUNCTION_SHOW DarkPage
  !insertmacro MUI_PAGE_${PAGE}
!macroend
!macro DarkUnPage PAGE
  !define MUI_PAGE_CUSTOMFUNCTION_SHOW un.DarkPage
  !insertmacro MUI_UNPAGE_${PAGE}
!macroend
; ── Dark theme ─────────────────────────────────────────────────────────────────
; Win32 dialogs follow the system theme, so every page repaints its controls on show:
; statics, checkboxes and edits through SetCtlColors (checkboxes and group boxes lose their
; visual style first, or Windows ignores the text color), push buttons and scrollbars through
; the DarkMode_Explorer theme (Windows 10 1809+; older systems keep light buttons), tree,
; list and progress bar through their own color messages.
!macro DarkControl UN
Function ${UN}DarkControl ; $R0 = control
  System::Call 'user32::GetClassNameW(p R0, w .R1, i 64) i'
  System::Call 'user32::GetWindowLongW(p R0, i -16) i .R2'
  ${If} $R1 == "Button"
    IntOp $R3 $R2 & 0xF
    ${If} $R3 <= 1
      System::Call 'uxtheme::SetWindowTheme(p R0, w "DarkMode_Explorer", p 0)'
    ${ElseIf} $R3 = 7 ; BS_GROUPBOX: its light 3D frame cannot be recolored, and the page text names the field
      ShowWindow $R0 ${SW_HIDE}
    ${Else}
      System::Call 'uxtheme::SetWindowTheme(p R0, w " ", w " ")'
      SetCtlColors $R0 ${DARK_TEXT} ${DARK_BG}
    ${EndIf}
  ${ElseIf} $R1 == "Static"
    System::Call 'user32::GetDlgCtrlID(p R0) i .R3'
    ${If} $R3 = 1035
    ${OrIf} $R3 = 1036
    ${OrIf} $R3 = 1045
      ; The etched separators under the header and above the buttons draw in system colors
      ; whatever their style, and MUI shows them again on every page: they shrink to nothing.
      System::Call 'user32::SetWindowPos(p R0, p 0, i 0, i 0, i 0, i 0, i 0x16)'
    ${Else}
      SetCtlColors $R0 ${DARK_TEXT} ${DARK_BG}
    ${EndIf}
  ${ElseIf} $R1 == "Edit"
    System::Call 'uxtheme::SetWindowTheme(p R0, w "DarkMode_CFD", p 0)'
    SetCtlColors $R0 ${DARK_TEXT} ${DARK_FIELD}
  ${ElseIf} $R1 == "SysTreeView32"
    System::Call 'uxtheme::SetWindowTheme(p R0, w "DarkMode_Explorer", p 0)'
    SendMessage $R0 0x111D 0 ${DARK_BG_REF} ; TVM_SETBKCOLOR
    SendMessage $R0 0x111E 0 ${DARK_TEXT_REF} ; TVM_SETTEXTCOLOR
  ${ElseIf} $R1 == "SysListView32"
    System::Call 'uxtheme::SetWindowTheme(p R0, w "DarkMode_Explorer", p 0)'
    SendMessage $R0 0x1001 0 ${DARK_FIELD_REF} ; LVM_SETBKCOLOR
    SendMessage $R0 0x1026 0 ${DARK_FIELD_REF} ; LVM_SETTEXTBKCOLOR
    SendMessage $R0 0x1024 0 ${DARK_TEXT_REF} ; LVM_SETTEXTCOLOR
  ${ElseIf} $R1 == "msctls_progress32"
    System::Call 'uxtheme::SetWindowTheme(p R0, w " ", w " ")'
    SendMessage $R0 0x0409 0 ${DARK_BAR_REF} ; PBM_SETBARCOLOR
    SendMessage $R0 0x2001 0 ${DARK_FIELD_REF} ; PBM_SETBKCOLOR
  ${EndIf}
FunctionEnd

; Paints every child of $R4.
Function ${UN}DarkChildren
  StrCpy $R0 0
  loop:
    FindWindow $R0 "" "" $R4 $R0
    StrCmp $R0 0 done
    Call ${UN}DarkControl
    Goto loop
  done:
FunctionEnd

Function ${UN}DarkPage
  Push $R0
  Push $R1
  Push $R2
  Push $R3
  Push $R4
  ; Dark title bar (DWMWA_USE_IMMERSIVE_DARK_MODE), window and buttons around the page.
  System::Call 'dwmapi::DwmSetWindowAttribute(p $HWNDPARENT, i 20, *i 1, i 4)'
  SetCtlColors $HWNDPARENT ${DARK_TEXT} ${DARK_BG}
  StrCpy $R4 $HWNDPARENT
  Call ${UN}DarkChildren
  ; The page itself: the inner dialog and its controls.
  FindWindow $R4 "#32770" "" $HWNDPARENT
  SetCtlColors $R4 ${DARK_TEXT} ${DARK_BG}
  Call ${UN}DarkChildren
  Pop $R4
  Pop $R3
  Pop $R2
  Pop $R1
  Pop $R0
FunctionEnd
!macroend
!insertmacro DarkControl ""
!insertmacro DarkControl "un."

