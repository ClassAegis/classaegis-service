<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# 消息通知协议与实现

## 指令

保留现有 SEND_MESSAGE；不指定 mode 时仍为系统 Toast。

```json
{"title":"课堂通知","body":"请于课间完成设备检查","mode":"marquee","ttlSeconds":15}
```

- title：最多 120 个 Unicode 字符，默认“课佑消息”。
- body：必填，1～4000 字符的纯文本；不会作为脚本或 XAML 执行。
- mode：toast、normal、marquee、typewriter、blink、fullscreen。
- ttlSeconds：整数 1～300，默认 10。系统 Toast 的实际时长由 Windows 控制。

大屏模式在实际 ContentRendered 后才返回成功，result 包含 notification.id、mode、state、createdAt、updatedAt、ttlSeconds，以及 delivery=displayed、readConfirmed=false。消息 ID 使用原始指令 msgId。系统 Toast 只返回 submitted_to_windows，不保证实际显示、不能查询或远程关闭。

MESSAGE_STATUS（payload={}）返回 items；只包含 ID、模式、时间和状态，不回传消息正文。状态 starting/displayed/closing 为非终态；acknowledged 是点击“已阅 / 关闭”，dismissed 是 Esc，expired 是到期，closed 是远程关闭，failed 是显示进程异常。普通窗口右上角按钮/Alt+F4 关闭按 dismissed 记录。

MESSAGE_CLOSE（payload={"id":"原始消息ID"}）只结束本 Ability 实例跟踪的那一个窗口。返回 closing 表示停止请求已发出，随后查询确认 closed。不存在的 ID 返回失败。大屏同时最多一条，先关闭或等待到期再发送。

## 客户端接入

工具箱新增“消息通知”，使用已有 Tauri start_local_task/list_local_tasks/cancel_local_task 通道中的 SEND_MESSAGE、MESSAGE_STATUS、MESSAGE_CLOSE；发送和关闭需要确认。

窗口渲染使用 Windows 自带 PowerShell STA + WPF，脚本内嵌到 Ability。数据通过 stdin 的 Base64 JSON 传入，命令参数和脚本不拼接消息正文；Windows 启动路径固定，渲染进程不监听网络端口。单窗口最多 5 分钟并带独立进程看门狗。历史在内存中保留最近 50 条，Ability 重启清空。

窗口在当前交互式会话显示；Session 0 服务、无桌面会话和多用户会话分发需要后续伴随进程。任务成功是已显示，不是已阅读；状态变化目前通过 MESSAGE_STATUS 查询，不重复发送原命令终态回执。

## 验证

普通单测：go test ./internal/notification ./internal/ability ./internal/core。
真实桌面测试：设置 CLASSAEGIS_TEST_ANNOUNCEMENT=1，再执行 go test ./internal/notification -run TestRealWindows -count=1 -v。测试会短暂展示五种 1 秒通知及远程关闭测试。
UI 合约测试：node cmd/ui/build/test-functions.cjs，模拟桥接且不会操作真实桌面。

设计参考与功能差异见 remote-control-comparison.md。
