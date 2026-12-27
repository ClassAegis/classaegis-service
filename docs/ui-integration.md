<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# 桌面界面对接说明

## 当前入口

Vue 页面通过 cmd/ui/src/bridge.js 的 window.ocm 访问 Tauri 固定命令。
原生实现位于 cmd/ui/src-tauri/src/main.rs，入口已经注册到 invoke_handler。
界面偏好由 cmd/ui/src/preferences.js 管理；外观由 appearance.js 管理。

| 页面方法 | Tauri 命令 | 返回数据 |
|---|---|---|
| getStatus() | get_status | 成功为 { ok: true, data: 状态对象 }；失败拒绝 Promise |
| getAppInfo() | get_app_info | { name, version, protocol, configPath } |
| minimizeWindow() | window_minimize | 成功无数据；失败拒绝 Promise |
| closeWindow() | window_close | 隐藏主窗口，后台驻留 |

get_status 由原生端读取本机配置并查询 127.0.0.1:39817/status，认证信息不传入页面。
Core 的 HTTP 响应直接返回状态对象，Tauri 再包裹 ok/data，不要在 Core 重复包裹。

## 状态字段

| 字段 | 类型 | 页面用途 |
|---|---|---|
| sn | string | 首页设备编号；隐藏设置只影响显示 |
| connected | boolean | 连接通道检查 |
| abilityAlive | boolean | 能力服务检查 |
| agentVersion | string | 首页服务版本，独立于桌面程序版本 |
| schoolCode | string | 当前未展示 |
| protocolVersion | string | 当前未展示 |

核心可达且 connected 与 abilityAlive 均为 true 时显示运行正常；任一为 false 时显示需要关注。
查询失败时核心显示不可达，连接与能力显示待检查。当前全面体检只刷新这三项运行状态。
首页自动刷新只在页面挂载期间运行；手动模式仍在进入首页时读取一次，并允许点击体检。

## 已接入的业务能力（2026-11-12）

FeatureView.vue 显示分类入口；点击卡片后进入独立二级页面，由 FeatureActions.vue 按 operation 加载对应能力。返回与顶部面包屑回到分类，侧栏点击重置到分类入口。featureOperations.js 定义页面映射，任务数据继续由共享 tasks.js 管理，切页不取消正在执行的扫描；入口页提供返回进行中任务的按钮。消息通知与硬件清单各有单独工具入口。对接下列真实能力：

- 杀毒：快速/全盘/自定义扫描、状态、病毒库信息、本地签名库加载、隔离区查询与恢复/删除。UI 扫描固定只报告，不自动隔离。
- 清理：选择分类、先扫描再确认清理、状态与最近记录；分类变化后重新扫描。CLEAN_RUN 会重新扫描当场删除，不保证只删除此前列表中的文件。
- 弹窗：读取实际状态、启停、完整规则文件（含白名单）更新、只读拦截记录。
- 工具：进程列表、工作集修剪、使用时长/TCP 流量、ARP 邻居、WOL 发送、设备/显示/音频/摄像头清单。
- 还原、软件管理、启动项管理和远程桌面会话尚无对应 UI 服务接口，点击说明具体缺口，不伪造结果。摄像头清单不会开启采集。

### 原生命令与本地任务协议

| bridge 方法 | Tauri 固定命令 | Core 接口 |
|---|---|---|
| startTask(action, payload, confirmed) | start_local_task | POST /ui/tasks |
| listTasks() | list_local_tasks | GET /ui/tasks |
| cancelTask(id) | cancel_local_task | POST /ui/tasks/cancel |

原生层按 TOML 的 agent.ipc_token 读取凭据；空值时回退到 device.mqtt_token 的 ocm- 前缀。支持 TOML 注释和引号；不把认证信息传入页面。HTTP 请求在阻塞工作线程执行，使用固定回环地址、超时和响应大小限制。

Core 与 Tauri 双层限制允许的 action（见 internal/core/ui_tasks.go 与 ui_backend.rs），不允许通用 shell、任意可执行文件、重启或其他未开放的远程指令。Core 返回任务状态原始对象，业务失败保留 code/message。

POST /ui/tasks 请求示例：

```json
{"type":"AV_SCAN","payload":{"mode":"custom","paths":["C:/test"]},"confirmed":false}
```

HTTP 202 返回 id/type/status/createdAt/updatedAt。GET 返回 {"tasks":[...]}，每项还可含 progress/result/code/message/cancelRequested。任务状态为 EXECUTING、SUCCESS、FAILED、CANCELLED。UI 的 ui- 前缀进度只进入本地任务，不冒充 SP 指令回执。

扫描/清理可以用 POST /ui/tasks/cancel（{"id":"ui-..."}）请求取消；正在停止不等于已经取消，最终以能力返回的 cancelled 为准。其他短操作不提供虚假取消。

任务在 Core 内存中保留最近 100 条，重启清空；页面切换不取消任务。UI 每 1.5 秒轮询正在执行的任务；核心断开期间保留已知状态并显示错误，恢复连接后继续查询。操作接收与终态写入 core.log。清理、恢复/删除隔离文件、病毒库/规则更新、弹窗启停、工作集修剪、WOL 需要 UI 确认，并由 Core 检查 confirmed。

这套本地任务接口不是云平台契约，不改变 MQTT 的 HMAC 校验流程。

开机启动由安装与服务配置管理，系统通知和课堂免打扰等待消息服务接入。

## 消息通知（0.1.5）

工具箱 MessageActions.vue 接入 SEND_MESSAGE / MESSAGE_STATUS / MESSAGE_CLOSE，使用现有本地任务通道；发送/关闭须确认，MESSAGE_STATUS 只读。完整参数、状态与云端指令示例见 design-messages.md。默认 Toast 保持兼容，显式选择 normal/marquee/typewriter/blink/fullscreen 才使用大屏窗口。
用户已阅只由消息窗口按钮反馈，窗口渲染成功不算已阅；状态目前通过查询获得。窗口不会在所有会话自动显示，仍受当前 Windows 交互会话限制。

## 验证范围

从仓库根目录执行 npm run build --prefix cmd/ui，再执行 node cmd/ui/build/test-appearance.cjs 和 node cmd/ui/build/test-functions.cjs。
Playwright 模块可通过 PLAYWRIGHT_MODULE 指定，测试使用本机 Edge 和模拟桥接响应。
该测试覆盖页面、偏好与状态分支，不代表 Core、Ability 或安装后的系统集成已经验证。
二级页测试覆盖入口替换、返回、任务恢复、页面隔离、清理确认和消息轮询退出；跨程序联调需另行验证真实状态接口、认证失败、断线恢复与托盘恢复。

原生端验证：cargo test --manifest-path cmd/ui/src-tauri/Cargo.toml --release --offline。Go 对接测试：go test ./internal/core；覆盖认证拒绝、指令白名单、确认、重复任务、进度/取消以及真实 Ability 的受限目录扫描。UI 测试使用模拟桥，不执行本机清理。

## 0.1.8 二级操作页数据可视化

`VisualWorkbench.vue` 负责主结果图，`FeatureActions.vue` 保持原任务提交、确认与取消协议。`workbenchData.js` 统一容量、计数、耗时和扫描终态转换。未返回的指标必须显示未知，不得补零或虚构完成进度。

- AV_SCAN：实时 `progress.percent/processed/threats`；终态 `result.scannedFiles/scannedBytes/threatsTotal/durationMs/threats/cancelled`。SUCCESS 但 cancelled=true 仍显示停止。
- CLEAN_SCAN：按 `categories[].bytes` 生成多色容量环和分类条，读取 `totalBytes/totalFiles/durationMs`；修改分类后需重新扫描。CLEAN_RUN 使用 `deletedBytes` 表示实际释放，旧扫描清理后失效。
- POPUP_STATUS：`enabled/watching/rules.block/rules.whitelist/stats.blockedTotal`，未知状态不显示已关闭；POPUP_GET_EVENTS.events 渲染事件时间线。
- PROC_LIST.processes：按 workingSet 排序，条形仅为进程间相对占用。返回 truncated 时标明快照截断。
- DISPLAY_LIST.displays、DISPLAY_ADAPTERS.adapters、DISPLAY_EDID.edid、AUDIO_LIST_DEVICES.devices、CAMERA_LIST.devices：切换展示对应类别的图示、设备名与实际状态。
- WOL_ARP.hosts：IP/MAC 列表；ARP 不作为在线判定。WOL_WAKE 成功只表示发包。
- DEVICE_INFO：computer/os/memoryBytes/cpu/disks；磁盘条为 (size-freeSpace)/size。
- 消息预览仅用 Vue 文本插值，支持六种布局示意，不触发 SEND_MESSAGE；发送仍需用户确认，送达以 MESSAGE_STATUS 回执为准。

前端核验命令：`npm run build --prefix cmd/ui`、`node cmd/ui/build/test-functions.cjs`、`node cmd/ui/build/test-appearance.cjs`、`node cmd/ui/build/test-workbench.cjs`。Playwright 路径可用 PLAYWRIGHT_MODULE 指定，截图可用 CLASSAEGIS_PREVIEW_DIR 指定。测试使用模拟桥，不执行本机清理、相机或麦克风采集。

## 0.1.9 软件列表

软件管理入口的“查看已装软件”进入 `SoftwareInventory.vue`。页面提交 `SOFTWARE_LIST`，展示 `items/count/desktopCount/storeCount/knownSizeBytes/sizeKnownCount/coverage/warnings/partial/truncated`，并基于 `source/scopes/name/publisher/version/installDate/estimatedSizeBytes` 提供筛选、排序、分页和详情弹窗。

Ability 的 software 模块只读 Windows 软件来源：机器级和 32/64 位卸载注册表视图、已加载用户配置和可读取的 AppX/Store 包。相同来源、名称、版本、发布者和包标识的记录合并 scope；没有可靠大小或日期就保留未知。`SOFTWARE_UNINSTALL` 没有加入 UI allowlist。

新增测试：`go test ./internal/ability/software ./internal/core`、`node cmd/ui/build/test-software.cjs`。测试覆盖数据映射、来源统计、搜索、Store 筛选、详情、失败回执和无浏览器错误。
