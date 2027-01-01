<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# Windows 完整安装包

**测试包、禁止外发**

版本 0.1.22，适用于 Windows 10/11 x64。

## 0.1.22 旧版覆盖升级

安装器用旧版组件基线识别已有安装，允许尚未包含 Widget 的 0.1.17 目录进入升级流程。新版安装包仍须包含 Widget，并在安装时验证包内组件的大小和 SHA-256。非专用目录、目录联接和硬链接仍会被拒绝。

## 0.1.21 Widget 多屏可靠性

桌面通知按目标屏的 DPI 和可用工作区重新定位，窗口移动不抢焦点。所有显示器模式下，桌面卡片默认跟随主屏。遇到显示器重新枚举，通知保留原 ID 和剩余期限，已展示时间不会被刷新。

## 0.1.20 校内通知联调

校园管理端支持定向发送通知及查询终端状态。Core 通过 MQTT 接收命令并上报执行回执，重连时可通过 HTTP 补拉未过期的待处理命令。Widget 的展示、已阅、关闭及到期事件由 Ability 和 Core 经校内 HTTP 接口上报。命令执行成功只表示终端已处理命令，人工已阅以通知事件为准。

## 0.1.19 本地任务和通知恢复

本地任务按原 ID 持久化。Core 重启后向 Ability 核对状态，无法确认的执行不会自动重跑。主窗口可见时通过状态推送获取变化，重连时补快照。Widget 和 Ability 的通知事件在确认前保留，Core 可在网络恢复后补传。

## 0.1.18 独立桌面通知

安装包包含 `bin\widget\ClassAegisWidget.exe` 及其 x64 .NET 和 WPF 运行文件。Widget 在交互式用户登录时启动，退出后可由下一条通知按需启动。主界面收起或释放 WebView2 时，Widget 仍能显示通知。安装维护按目标安装路径停止 Widget，卸载删除其登录启动项，用户 Widget 状态保留在本地用户配置目录。完整通知状态与显示器选项见 [消息通知协议](design-messages.md)。

## 0.1.14 开源许可与社区文档

项目原创代码与文档统一采用 AGPL-3.0-only，npm/Cargo/Tauri 元数据与关于页同步；安装向导展示 GNU 官方许可证全文。安装目录 licenses/ 包含项目许可证、许可范围及版权说明，docs/ 包含 SECURITY.md、CONTRIBUTING.md 和 CODE_OF_CONDUCT.md。第三方依赖和 NSIS 上游模板保留各自许可。

## 0.1.13 原生安装维护与旧版兼容升级

2026-11-14 的 Windows Application 1000 事件确认，0.1.12 安装准备阶段的 powershell.exe 在火绒 hramsi.dll 中发生 0xc0000005，退出码 -1073741819，脚本尚未创建维护日志。本版将安装准备、维护释放、配置初始化和正常后台启动改由原生 Go 程序 bin/ClassAegisSetup.exe 完成；NSIS 将其嵌入并解压到临时插件目录执行，安装过程不依赖 PowerShell，也不更改安全软件设置。

0.1.x 至 0.1.12 的旧卸载器仍依赖脚本，因此向导需要先卸载这些版本时，改为原目录覆盖升级，保留 conf/config.toml、设备编号与 IPC 密钥，并写入新版卸载器。兼容流程要求使用原安装目录；以后的原生版本仍正常调用卸载器。安装前先建立维护标记、关闭本目录组件并等待文件锁释放；初始化成功后才释放维护状态。失败显示错误码和维护日志路径。

开始菜单的 Start All 和界面自动启动后台均调用原生程序，按需请求 UAC。旧 PS1 文件仅作为历史兼容资源保留。组件清单新增 ClassAegisSetup.exe。

验证：全项目 Go 测试通过；新增测试覆盖中文路径、随机配置、已有配置字节保持不变、嵌套维护、并发安装器拒绝、失效标记和 PID 复用、只关闭安装目录内进程及重复维护。隔离的真实 x86 NSIS 安装/卸载测试已通过，确认 x64 原生辅助程序退出本目录组件、保留目录外同名进程、释放维护标记，并保留已有配置。完整目标机器覆盖升级仍需运行本安装包验收。

## 0.1.12 重装维护协议（历史记录）

修复 32 位 NSIS 启动 PowerShell 后无法通过 `Get-Process.Path` 识别 64 位组件的问题：维护脚本在 64 位 Windows 上经 Sysnative 切换到原生 PowerShell，不依赖 WMI 获取程序路径。关闭顺序为 Launcher、界面、Core、Ability 及辅助组件；只按本安装目录中的完整 EXE 路径匹配，等待进程退出和 EXE/DLL 文件锁释放后才覆盖。

安装器在根目录写入 `.classaegis-maintenance.json`，包含安装器 PID、进程启动时间和最长两小时有效期。新版 Launcher 每 250 毫秒检测维护请求并退出，启动脚本和子进程拉起也检查维护状态。旧版组件不认识协议时由维护脚本关闭。安装或卸载完成、取消或失败时释放标记；嵌套卸载程序保留父安装器的标记。安装器异常退出、PID 被复用或标记过期时自动失效，下次重装可覆盖旧标记。

失败信息写入 `%TEMP%\ClassAegis-maintenance-<安装器PID>.log`，错误弹窗显示退出码和日志路径。配置初始化仍保留已有 `conf/config.toml` 和 IPC 凭据；维护退出后由原安装向导的“运行程序”选项启动新版本。不会在用户取消安装后强行拉起窗口。

验证包括 x86 PowerShell 进入 x64 维护脚本、目录外同名进程保留、重复维护、标记释放及守护程序对活动/过期/已退出安装器的判断。

## 安装包组成

安装和卸载向导固定使用简体中文；安装程序、卸载程序、快捷方式及应用使用项目盾牌图标。安装与卸载在覆盖或删除文件前，按安装目录内的 EXE 完整路径关闭 Launcher、界面、Core、Ability 等组件，并等待退出。关闭失败会中止操作并显示中文提示。

受影响旧版使用上述原目录覆盖升级；其它版本在运行旧卸载程序之前执行退出检查。`build/installer.nsi` 来源于 tauri-bundler 2.10.4 的官方模板，增加旧版兼容升级分支和 `NSIS_HOOK_BEFORE_OLD_UNINSTALL`；升级 Tauri 打包工具时需要同步检查这两处。

自定义图标：在 `cmd/ui` 中执行 `npm run icons -- -Source "D:\assets\my-logo.png"`，会保持原图比例生成多尺寸 PNG 和 ICO，再执行 `npm run dist:service`。默认图源为 `build/icons/icon.png`，推荐透明背景、至少 512×512 的 PNG；托盘使用生成的 32×32 PNG。

- ClassAegisService.exe：当前 Vue + Tauri 界面。
- bin/widget/ClassAegisWidget.exe：处理普通公告、跑马灯、打字机、闪烁、全屏、提醒横幅和倒计时，支持状态查询和远程关闭。
- bin/ClassAegisCore.exe、ClassAegisAbility.exe、ClassAegisLauncher.exe：核心、能力宿主及守护启动器。
- bin/ClassAegisCtl.exe、ClassAegisDebug.exe：命令行与一体化调试工具。
- bin/ClassAegisScreen.exe：需要本机用户确认的限时屏幕预览程序，按需启动。
- bin/mpv.exe、d3dcompiler_43.dll、vulkan-1.dll、mpv/：RTMP/RTP 接收播放依赖，FFmpeg 解码库包含在 mpv 构建内；显卡驱动由目标机器提供。
- conf/：配置模板、病毒特征样例和弹窗规则样例；docs/、licenses/、components.json：使用说明、第三方声明及文件 SHA256。
- Microsoft WebView2 Evergreen 离线安装程序：机器缺少 WebView2 时由安装向导安装。

本包包含当前仓库已存在的软件；没有独立 Qt liveClient 和 FFmpeg 推流程序，不代表实现直播发布、录播或云端远程桌面。

0.1.6 修复 Windows 安装版配置查找及后台自动启动：使用当前 EXE 的目录定位配置和启动入口（0.1.13 起入口为原生 ClassAegisSetup.exe）。此前误用 Tauri PathResolver.executable_dir()；该接口表示用户的可执行文件目录，在 Windows 不支持，导致配置实际存在仍显示未找到，并跳过后台启动。配置读取失败现在显示尝试读取的完整路径及系统错误，便于定位。已有配置不重建、不更换凭据。

回归覆盖实际 Windows 当前 EXE 目录、含中文及空格的安装路径、OCM_CONFIG 覆盖与配置缺失路径，以及 Tauri 配置解析。实际安装目录联调确认 Launcher/Core/Ability 启动，AV_STATUS、CLEAN_STATUS、DISPLAY_LIST、MESSAGE_STATUS 经认证 IPC 返回成功；桌面自动化工具不可用，本次没有将真实界面按钮点击计为通过。

0.1.7 将查杀、清理、弹窗和工具箱的操作拆为独立二级页面。入口卡片跳转到对应页面，返回按钮与顶部面包屑回到分类；任务与进度通过共享任务列表保留，扫描期间可返回入口并再次查看进度。消息通知与硬件清单也各自提供入口。

## 安装与部署

0. 仅限 0.1.22 内部测试包、禁止外发。先备份配置、绑定和设备数据，暂停投递，结清旧任务，按服务端、管理端、终端顺序升级。旧指令缺少签名身份会返回 E_TASK_IDENTITY。回退按相反顺序，核对数据库、状态与组件版本。
   选择本地 NTFS 专用空目录，或使用校验过的新版安装包在原安装路径覆盖以修复旧机权限。安装器收紧目录与子项权限，SYSTEM、管理员和 ClassAegisCore 可写，Users 读执行。遇到链接、无关文件或校验失败请检查维护日志并中止。旧绑定由原激活账户提升安装，DPAPI 交接文件位于受限的 ProgramData/ClassAegis/core-private，服务重封后删除交接文件，原凭据供回退。无法用原账户时暂停升级。
   正式发布前须用受控证书签署 Windows 组件及安装包并加时间戳，JAR 使用发布证书签名，验签及复核 SHA-256 后再审批。
1. 运行 setup.exe，按向导选择目录。安装请求管理员权限。
2. 安装自动生成 conf/config.toml，启用 local_only 并为该设备生成独立随机 IPC 凭据。已有配置保持不变；无需云平台即可运行本机功能。默认不启用弹窗拦截和自动隔离，病毒库仍需加载正式库。
3. 打开 UI 时，如本机 Core 尚未运行，将通过 Windows UAC 请求启动后台。也可以从开始菜单运行 **ClassAegis - Start All**。后台组件请求管理员权限，UI 使用用户权限。
4. 要连接云平台，再配置该设备真实的平台地址、编号和凭据，并将 agent.local_only 改为 false、重启后台。Screen 与 mpv 按需使用，不随安装自动采集或播放。

病毒库 JSON 是演示特征样例，不是完整商业病毒库；需在 UI 中加载正式库。弹窗规则样例也需部署后显式配置或导入。安装包注册 ClassAegisCore Windows 服务，并为主界面和 Widget 设置登录启动项。

## 重新构建

使用 Windows x64、Go、Rust/MSVC、Tauri CLI、Node.js 和 .NET 8 SDK。将核验过的完整 mpv 解压目录设置为 CLASSAEGIS_MPV_DIR，目录需包含 mpv.exe、d3dcompiler_43.dll、Copyright.txt、LICENSE.GPL、LICENSE.LGPL，以及补充的 vulkan-1.dll 和 Vulkan-LICENSE.txt。固定依赖版本和来源见 THIRD-PARTY-NOTICES.txt。

在 cmd/ui 下执行 npm run dist。stage-service.ps1 编译 Go 组件、自包含发布 Widget 并生成组件哈希清单，Tauri 再构建 UI 和 NSIS 安装包。首次构建需恢复 .NET Windows x64 运行时包，并下载 Microsoft WebView2 离线依赖。mpv 固定版本与下载哈希见 build/THIRD-PARTY-NOTICES.txt。

生成安装包和核验其文件清单不等于完成目标机器安装测试；配置、平台联网、管理员操作与实际媒体播放仍需目标环境验收。

## 0.1.8 二级页面可视化

查杀用进度环、已检查文件、风险数、读取量和耗时突出结果；清理按实际分类字节数绘制容量环与比例条；进程提供工作集排行；硬件显示对应设备图示、名称与状态；网络显示 ARP 邻居，设备审计显示磁盘容量条；病毒库、隔离区、拦截和历史各自提供图形与关键指标。消息通知增加纯文本屏幕布局预览，预览不发送消息。详细返回数据收起到操作记录中。

未知数据以破折号和等待状态显示，失败、取消、完成分别呈现。已清理的旧扫描不能直接再次确认清理，需重新扫描。保留分类入口、返回导航、后台任务续行与真实操作确认。

验证：test-functions.cjs 检查操作协议与确认；test-appearance.cjs 检查主题和导航；test-workbench.cjs 通过模拟桥检查真实 Vue 渲染、数据映射、未知/失败/取消、两种主题、最小窗口和消息纯文本预览。截图数据为固定测试样例，不代表本机实际扫描结果。

## 0.1.9 软件清单

软件管理的“已装软件”已经接入 `SOFTWARE_LIST`。Ability 在 Windows 上读取 32/64 位卸载注册表视图、已加载用户的桌面软件注册信息，并尝试读取 Store 应用；列表支持名称、发布者、版本搜索，来源和安装范围筛选，大小与安装日期排序，分页和详情查看。

清单不会调用 `Win32_Product`、卸载程序或网络查询。注册表未提供大小、日期或安装位置时显示“未提供”；Store 或用户配置不可读时保留可用部分并显示警告。完整安装变更历史仍未接入。

## 0.1.10 软件操作与窗口适配

软件列表增加 Windows 软件图标和打开、卸载操作，操作时按软件 ID 重新核验清单。卸载需要用户二次确认，仅支持的安装范围提供按钮；启动卸载程序不代表卸载已经完成。

窗口启动时读取当前显示器工作区和 DPI 缩放，工作区足够时保持 980×660 逻辑像素，空间不足时按比例缩小，居中后显示。禁止手动调整窗口尺寸和最大化。尚未完成不同实体显示器和缩放设置的实机验收。
