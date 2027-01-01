<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# 消息通知协议与实现

## 指令

`SEND_MESSAGE` 的消息 ID 沿用原始指令 `msgId`。

```json
{"title":"课堂通知","body":"请于课间完成设备检查","mode":"marquee","ttlSeconds":15,"display":"primary"}
```

- `title` 最多 120 个字符，默认“课佑消息”。`body` 为必填纯文本，长度 1～4000。
- `mode` 可选 `toast`、`normal`、`marquee`、`typewriter`、`blink`、`fullscreen`，默认 `toast`。安装版的 `toast` 是课佑桌面横幅。
- `ttlSeconds` 为 1～300 的整数，默认 10，从窗口实际渲染开始计算。`expiresAt` 可设绝对到期时间，单位为 Unix 毫秒。
- `display` 可选 `primary`、`all` 或 Widget 托盘列出的 Windows 显示器设备名。省略时使用托盘设置。显示器拔除后，指定屏幕的窗口会移到可用屏幕。
- `SHOW_COUNTDOWN` 保留原有日期、时区和绝对到期约定，通过 Widget 的倒计时样式展示。

成功回执表示 Widget 已接受，`delivery` 是当前状态，可能为 `queued`、`starting` 或 `displayed`。重复 ID 返回原记录，`readConfirmed` 仅在该记录已阅时为真。状态由 `MESSAGE_STATUS` 查询，最多返回最近 50 条且不含正文。`displayedAt` 只在窗口实际绘制后记录。

Widget 每个会话同一时间展示一条消息，最多有 16 条进行中或等待中。最多排队 5 分钟，按先进先出展示；已到绝对期限的消息直接到期。`MESSAGE_CLOSE` 以 `{"id":"原始消息ID"}` 结束排队或展示中的消息。状态含 `acknowledged`（已阅）、`dismissed`（用户关闭）、`expired`、`closed` 和 `failed`。队列满返回 `E_NOTIFICATION_QUEUE_FULL`。无可用交互桌面时发送返回 `E_NO_INTERACTIVE_DESKTOP`。

## Windows 部署与恢复

安装器将自包含 x64 WPF Widget 部署在 `bin\widget`，登录时在用户桌面启动。用户可通过 Widget 托盘控制显示器、浅色或深色、桌面卡片和退出。安装维护只停止目标安装目录中的 Widget。用户手动退出会关闭当前与排队消息，之后收到新消息时 Ability 会按需启动它。Tauri 主窗口销毁不影响 Widget。

Ability 使用按当前用户 SID、会话和安装目录划分的本机命名管道，不通过服务端口发送正文，正常通知流程不开 PowerShell。未包含 Widget 的旧开发布局保留原有 WPF 脚本与系统 Toast。连接故障不会切换渲染器重试。

队列和最终状态保存在当前用户的 `%LOCALAPPDATA%\ClassAegis\Widget` 下。相同用户、登录会话和安装路径重启 Widget 后，尚未开始且未过期的消息会恢复。`starting` 和 `displayed` 在异常退出后标为 `failed`，避免再次弹出。历史状态最多 4096 条，终态至少保留 7 天，终态不保存正文。退出时保留历史。Widget 按会话保留校园通知生命周期记录。Ability 从这些记录恢复待交接事件，使用稳定事件 ID 提交给 Core。Core 落盘后确认接收，经校园 HTTP 接口上报，并在服务端确认前保留待传事件。Ability 或 Core 重启后继续处理未确认的事件，服务端按设备和事件 ID 去重。

## 验证

运行 `go test ./internal/notification ./internal/ability ./internal/core`。交互验证可将 `go test -c ./internal/ability` 生成的测试程序放在隔离安装布局的 `bin`，用 `TestWidgetLiveCommand` 调用实际桌面能力和 Widget 协议。Vue 工具箱合约使用 `node cmd/ui/build/test-functions.cjs` 验证。
