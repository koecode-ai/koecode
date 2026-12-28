; The signed engine carries the pair, including when copied to the
; service's stable bin directory. Never overwrite a running OpenConsole.
!macro NSIS_HOOK_POSTINSTALL
  ClearErrors
  ExecWait '"$INSTDIR\koecode.exe" --prepare-conpty' $0
  ${If} ${Errors}
  ${OrIf} $0 != 0
    SetErrorLevel 1
    Abort
  ${EndIf}
!macroend

!macro NSIS_HOOK_PREUNINSTALL
  ${If} ${FileExists} "$INSTDIR\koecode.exe"
    ExecWait '"$INSTDIR\koecode.exe" --remove-conpty'
  ${EndIf}
  ${If} $UpdateMode <> 1
  ${AndIf} ${FileExists} "$LOCALAPPDATA\${PRODUCTNAME}\engine\bin\koecode.exe"
    ExecWait '"$LOCALAPPDATA\${PRODUCTNAME}\engine\bin\koecode.exe" --remove-conpty'
  ${EndIf}
!macroend
