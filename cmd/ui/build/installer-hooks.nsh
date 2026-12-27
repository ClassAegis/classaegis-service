; SPDX-License-Identifier: AGPL-3.0-only
!define CLASSAEGIS_SETUP_EXE "${__FILEDIR__}\stage\bin\ClassAegisSetup.exe"
!define CLASSAEGIS_MANIFEST "${__FILEDIR__}\stage\components.json"
Var UpgradePending
Var ClassAegisLegacyRoot
Var ClassAegisMaintenanceRoot
Var ClassAegisPreviousRoot

!macro CLASSAEGIS_STOP_PROCESSES INSTALLATION_DIRECTORY PREFIX
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File /oname=ClassAegisSetup.exe "${CLASSAEGIS_SETUP_EXE}"

  System::Call 'kernel32::GetCurrentProcessId() i .r9'
  DetailPrint "正在关闭本安装目录中的课佑程序……"
  nsExec::ExecToLog '"$PLUGINSDIR\ClassAegisSetup.exe" -action prepare -root "${INSTALLATION_DIRECTORY}" -owner $9'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_ICONSTOP "无法完成重装维护准备，安装或卸载已停止。错误码：$0。详情见：$TEMP\ClassAegis-maintenance-$9.log"
    Call ${PREFIX}ClassAegisReleaseMaintenance
    Abort
  ${EndIf}
  SetOutPath "$INSTDIR"
!macroend

!macro UpgradeAction ACTION
  System::Call 'kernel32::GetCurrentProcessId() i .r9'
  nsExec::ExecToLog '"$PLUGINSDIR\ClassAegisSetup.exe" -action "${ACTION}" -root "$INSTDIR" -owner $9'
  Pop $0
!macroend

!macro NSIS_HOOK_PREINSTALL
  ${If} $ClassAegisLegacyRoot != ""
  ${AndIf} $INSTDIR != $ClassAegisLegacyRoot
    MessageBox MB_ICONSTOP "旧版兼容升级必须使用原安装目录：$ClassAegisLegacyRoot。请返回修改安装目录。"
    Abort
  ${EndIf}
  StrCpy $ClassAegisMaintenanceRoot "$INSTDIR"
  !insertmacro CLASSAEGIS_STOP_PROCESSES "$INSTDIR" ""
  File "/oname=$PLUGINSDIR\components.json" "${CLASSAEGIS_MANIFEST}"
  StrCpy $UpgradePending 1
  !insertmacro UpgradeAction backup
  ${If} $0 != 0
    Call ClassAegisReleaseMaintenance
    Abort "组件备份失败，请检查维护日志 $TEMP\ClassAegis-maintenance-$9.log"
  ${EndIf}
!macroend

!macro NSIS_HOOK_PREUNINSTALL
  StrCpy $ClassAegisMaintenanceRoot "$INSTDIR"
  !insertmacro CLASSAEGIS_STOP_PROCESSES "$INSTDIR" "un."
!macroend

!macro NSIS_HOOK_BEFORE_OLD_UNINSTALL
  ${If} $WixMode <> 1
    ReadRegStr $4 SHCTX "${MANUPRODUCTKEY}" ""
    ${If} $4 != ""
      StrCpy $ClassAegisPreviousRoot "$4"
      !insertmacro CLASSAEGIS_STOP_PROCESSES "$4" ""
    ${Else}
      StrCpy $ClassAegisMaintenanceRoot "$INSTDIR"
      !insertmacro CLASSAEGIS_STOP_PROCESSES "$INSTDIR" ""
    ${EndIf}
  ${EndIf}
!macroend

!macro CLASSAEGIS_VERIFY
  !insertmacro UpgradeAction verify
  ${If} $0 == 0
    !insertmacro UpgradeAction commit
  ${EndIf}
  ${If} $0 != 0
    Call ClassAegisReleaseMaintenance
    Abort "组件校验或配置初始化失败，详情见 $TEMP\ClassAegis-maintenance-$9.log"
  ${EndIf}
  StrCpy $UpgradePending 0
!macroend

!macro NSIS_HOOK_POSTINSTALL
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Run" "ClassAegisService" '$\"$INSTDIR\ClassAegisService.exe$\" --background'
  Call ClassAegisReleaseMaintenance
  nsis_tauri_utils::RunAsUser "$INSTDIR\ClassAegisService.exe" "--background"
  CreateShortcut "$SMPROGRAMS\ClassAegis - Start All.lnk" "$INSTDIR\bin\ClassAegisSetup.exe" '-action start -root "$INSTDIR"' "$INSTDIR\ClassAegisService.exe"
!macroend

!macro NSIS_HOOK_POSTUNINSTALL
  DeleteRegValue HKLM "Software\Microsoft\Windows\CurrentVersion\Run" "ClassAegisService"
  Call un.ClassAegisReleaseMaintenance
  Delete "$SMPROGRAMS\ClassAegis - Start All.lnk"
!macroend

!macro CLASSAEGIS_RELEASE_MAINTENANCE_FUNCTION PREFIX
Function ${PREFIX}ClassAegisReleaseMaintenance
  System::Call 'kernel32::GetCurrentProcessId() i .r9'
  !if "${PREFIX}" == ""
    ${If} $UpgradePending == 1
      StrCpy $UpgradePending 0
      !insertmacro UpgradeAction rollback
      ${If} $0 != 0
        MessageBox MB_ICONSTOP "恢复未完成，请保留备份目录并使用本安装包重试。日志：$TEMP\ClassAegis-maintenance-$9.log" /SD IDOK
      ${EndIf}
    ${EndIf}
  !endif
  ${If} $ClassAegisMaintenanceRoot != ""
    nsExec::ExecToLog '"$PLUGINSDIR\ClassAegisSetup.exe" -action complete -root "$ClassAegisMaintenanceRoot" -owner $9'
    Pop $0
  ${EndIf}
  ${If} $ClassAegisPreviousRoot != ""
    nsExec::ExecToLog '"$PLUGINSDIR\ClassAegisSetup.exe" -action complete -root "$ClassAegisPreviousRoot" -owner $9'
    Pop $0
  ${EndIf}
FunctionEnd
!macroend

!insertmacro CLASSAEGIS_RELEASE_MAINTENANCE_FUNCTION ""
!insertmacro CLASSAEGIS_RELEASE_MAINTENANCE_FUNCTION "un."

!define MUI_CUSTOMFUNCTION_ABORT ClassAegisReleaseMaintenance
!define MUI_CUSTOMFUNCTION_UNABORT un.ClassAegisReleaseMaintenance
Function .onInstFailed
  Call ClassAegisReleaseMaintenance
FunctionEnd
Function un.onUninstFailed
  Call un.ClassAegisReleaseMaintenance
FunctionEnd
