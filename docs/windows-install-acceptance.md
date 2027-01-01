<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# Windows 安装版验收

使用可信渠道取得安装包及对应 SHA-256。不要在宿主或任何使用中的终端执行安装、升级或卸载验收。

## 在任意 Windows 上只读预检

在仓库根目录运行。缺少旧安装包时，可单独预检新包。脚本校验 SHA-256、PE 头和产品版本，不执行安装器。归档完整性可另用 `7z t` 核对。

```powershell
.\cmd\ui\build\test-windows-install-acceptance.ps1 -Installer $new -Sha256 $newSha -ExpectedVersion '0.1.20'
.\cmd\ui\build\test-windows-install-preflight.ps1 -Installer $new -Sha256 $newSha -ExpectedVersion '0.1.20'
```

## 在可回滚的 Windows x64 客体内验收

1. 使用已有的独立虚拟机和测试账号，断开校园和生产网络。创建并确认可恢复的干净快照。把脚本和校验过的安装包复制到客体本地磁盘。从客体运行 `Get-CimInstance Win32_ComputerSystemProduct | Select-Object UUID`，记录客体名称与 UUID。快照由操作员在虚拟机平台确认，脚本无法从客体验证快照是否存在。
2. 在客体桌面启动提升权限的 64 位 PowerShell。设置下面参数后运行洁净安装场景。安装路径必须不存在，上级目录必须已经存在。安装器以静默模式运行。
3. 按提示从托盘打开、关闭、等待超过五分钟并重开主窗口。查看任务管理器中的界面进程和其 WebView2 子进程，记录打开、隐藏、释放和重开的变化。再从开始菜单运行 **ClassAegis - Start All**，确认打开应用和本机页面。仅在实际观察通过后输入 `PASS`。脚本分别停止独立客体中的 Core 和 Ability，检查 SCM 与 Launcher 各自拉起的新 PID。随后静默卸载，检查已知的服务、启动项、程序、注册及配置保留情况。
4. 在虚拟机平台还原快照，再用同样的客体参数运行升级场景。脚本先装旧版，再以 `/UPDATE` 原目录升级。升级前加入一条测试注释，比较配置文件 SHA-256，测试记录不包含配置正文。完成后再次还原快照，清除实验环境里的用户和系统状态。

```powershell
$guest = @{
    RunOnGuest = $true
    HostName = $hostComputerName
    GuestName = $guestComputerName
    GuestUuid = $guestUuid
    Snapshot = $cleanSnapshotName
    InstallRoot = 'C:\ClassAegis QA'
}
$package = @{ Installer = $new; Sha256 = $newSha; ExpectedVersion = '0.1.20' }
.\cmd\ui\build\test-windows-install-acceptance.ps1 @guest @package

# 还原快照后再执行升级场景
.\cmd\ui\build\test-windows-install-acceptance.ps1 @guest @package `
    -PreviousInstaller $old -PreviousSha256 $oldSha -PreviousVersion '0.1.19'
```

验收记录应注明两个包的版本、SHA-256、客体系统版本、WebView2 是否由安装包引入、验证到的进程与会话、快照回退结果，以及托盘的人工观测结果。重启客体验证登录项可作为追加用例。卸载默认保留配置和用户数据；同时检查不应留存的程序、启动项与快捷方式。多屏、混合 DPI 和跨用户会话需在实际具备这些条件的环境中测试。

## Widget 多屏与会话

运行 `dotnet run --project tests/widget/LayoutTests.csproj` 检查按目标 DPI 计算的像素坐标、负坐标、工作区变化、主屏切换和拔插后的目标选择。运行 `dotnet run --project tests/widget-state/QueueTests.csproj` 检查无法进入交互桌面、短暂丢失显示器后的恢复、期限边界与重复渲染事件。两组测试使用构造的显示器数据，未调用实际屏幕设置。

在隔离客体里把副屏放到主屏的左上方，分别设置 100% 与 150% 或 200% 缩放。依次查看指定显示器、主显示器、所有显示器上的通知，拔掉目标屏并接回，切换主屏与任务栏位置，检查窗口未抢焦点、卡片和通知不重叠、消息期限和已阅状态一致。用两个测试账号分别登录，检查通知和历史仅在所属会话可见。记录每个会话的显示器、缩放倍率与通知状态，并区分锁屏、断开和注销。
