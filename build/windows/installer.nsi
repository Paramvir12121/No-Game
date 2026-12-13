; No-Game installer (per-user, no admin rights needed).
; Build: makensis -DVERSION=0.1.0 -DEXE=..\..\dist\NoGame.exe -DOUTFILE=..\..\dist\NoGame-0.1.0-setup.exe installer.nsi

Unicode true
!include "MUI2.nsh"

!ifndef VERSION
  !define VERSION "0.0.0"
!endif
!ifndef EXE
  !define EXE "..\..\dist\NoGame.exe"
!endif
!ifndef OUTFILE
  !define OUTFILE "..\..\dist\NoGame-${VERSION}-setup.exe"
!endif

; Signing: -DSIGNCMD=<a command taking the file to sign> signs the
; uninstaller as it is written and the installer once it is built
; (build.ps1 passes its sign.cmd when NOGAME_SIGN is set).
!ifdef SIGNCMD
  !uninstfinalize '"${SIGNCMD}" "%1"' = 0
  !finalize '"${SIGNCMD}" "%1"' = 0
!endif

; Silent install and uninstall (/S, as the Microsoft Store and winget
; run it): every message box has its silent answer (/SD). A strict
; block still stops it; data is kept.

!define APPNAME "No-Game"
!define UNINSTKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\NoGame"

Name "${APPNAME}"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\NoGame"
InstallDirRegKey HKCU "Software\NoGame" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${APPNAME}"
VIAddVersionKey "FileDescription" "${APPNAME} installer"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "Paramvir Singh"

!define MUI_ICON "..\..\assets\icon.ico"
!define MUI_UNICON "..\..\assets\icon.ico"
!define MUI_FINISHPAGE_RUN "$INSTDIR\NoGame.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Start No-Game"

!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

; Stop a running copy unless a strict block forbids it. --uninstall-check
; exits 1 during a strict block, 3 when it can't read its database (so it
; can't tell), and otherwise tells the watchdog not to restart the app.
;
; taskkill /F gives the app no chance to undo its website blocking, so the
; Windows proxy setting would keep pointing at a script nobody serves.
; Browsers then go direct, but Windows waits for the dead address on every
; connection and shows "Use setup script" on. Remove the setting if it is
; ours (its URL ends in /nogame.pac; anyone else's is left alone) and tell
; running programs, as the app does.
!define INETSETTINGS "Software\Microsoft\Windows\CurrentVersion\Internet Settings"
!macro StopApp UN
Function ${UN}StopApp
  IfFileExists "$INSTDIR\NoGame.exe" 0 done
  ExecWait '"$INSTDIR\NoGame.exe" --uninstall-check' $0
  StrCmp $0 "1" 0 readable
    MessageBox MB_ICONSTOP "A strict block is active. No-Game can't be updated or removed until it ends." /SD IDOK
    Abort
  readable:
  StrCmp $0 "3" 0 checked
    MessageBox MB_ICONSTOP "No-Game can't read its database to check for a strict block, so it can't be updated or removed now. The log in $LOCALAPPDATA\NoGame\logs says why." /SD IDOK
    Abort
  checked:
  ; Only a clear yes (0) goes on: a crash or a check that couldn't run
  ; mustn't be a way round a strict block.
  StrCmp $0 "0" kill 0
    MessageBox MB_ICONSTOP "No-Game couldn't check for a strict block (code $0), so it can't be updated or removed now. Restart Windows and try again." /SD IDOK
    Abort
  kill:
  nsExec::Exec 'taskkill /F /T /IM NoGame.exe'
  Pop $0
  Sleep 800
  done:
  ; Look for "/nogame.pac" anywhere in AutoConfigURL.
  ReadRegStr $1 HKCU "${INETSETTINGS}" "AutoConfigURL"
  StrLen $2 "/nogame.pac"
  StrCpy $3 0
  search:
    StrCpy $4 $1 $2 $3
    StrCmp $4 "" proxydone
    StrCmp $4 "/nogame.pac" 0 next
      ; The script ours replaced (a company's or a VPN's) comes back.
      ReadRegStr $5 HKCU "Software\NoGame" "WebBlockReplaced"
      StrCmp $5 "" 0 putback
        DeleteRegValue HKCU "${INETSETTINGS}" "AutoConfigURL"
        Goto told
      putback:
        WriteRegStr HKCU "${INETSETTINGS}" "AutoConfigURL" $5
        DeleteRegValue HKCU "Software\NoGame" "WebBlockReplaced"
      told:
      System::Call 'wininet::InternetSetOptionW(p 0, i 39, p 0, i 0) i'
      System::Call 'wininet::InternetSetOptionW(p 0, i 37, p 0, i 0) i'
      Goto proxydone
    next:
    IntOp $3 $3 + 1
    Goto search
  proxydone:
  ; Ours put back or gone: a script remembered as replaced is out of date.
  DeleteRegValue HKCU "Software\NoGame" "WebBlockReplaced"
FunctionEnd
!macroend
!insertmacro StopApp ""
!insertmacro StopApp "un."

Section "Install"
  Call StopApp
  SetOutPath "$INSTDIR"
  File "/oname=NoGame.exe" "${EXE}"
  File "..\..\assets\icon.ico"
  File "..\..\THIRD_PARTY_NOTICES.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"

  CreateDirectory "$SMPROGRAMS\${APPNAME}"
  CreateShortcut "$SMPROGRAMS\${APPNAME}\${APPNAME}.lnk" "$INSTDIR\NoGame.exe" "" "$INSTDIR\icon.ico"
  CreateShortcut "$SMPROGRAMS\${APPNAME}\Uninstall ${APPNAME}.lnk" "$INSTDIR\Uninstall.exe"

  WriteRegStr HKCU "Software\NoGame" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTKEY}" "DisplayName" "${APPNAME}"
  WriteRegStr HKCU "${UNINSTKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTKEY}" "Publisher" "Paramvir Singh"
  WriteRegStr HKCU "${UNINSTKEY}" "DisplayIcon" "$INSTDIR\icon.ico"
  WriteRegStr HKCU "${UNINSTKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTKEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINSTKEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTKEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTKEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  Call un.StopApp
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "NoGame"
  Delete "$INSTDIR\NoGame.exe"
  Delete "$INSTDIR\icon.ico"
  Delete "$INSTDIR\THIRD_PARTY_NOTICES.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\${APPNAME}\${APPNAME}.lnk"
  Delete "$SMPROGRAMS\${APPNAME}\Uninstall ${APPNAME}.lnk"
  RMDir "$SMPROGRAMS\${APPNAME}"
  DeleteRegKey HKCU "${UNINSTKEY}"
  DeleteRegKey HKCU "Software\NoGame"
  MessageBox MB_YESNO|MB_DEFBUTTON2 "Also delete your tasks, schedules and stats?" /SD IDNO IDNO keep
    RMDir /r "$APPDATA\NoGame"
    RMDir /r "$LOCALAPPDATA\NoGame"
  keep:
SectionEnd
