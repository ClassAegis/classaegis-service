<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# 校内通知、配置和诊断处理

2026-11-13：先完成 Java SP 逻辑，再接 Go Core/Ability。本批未修改 Tauri 页面、未增加常驻进程。

## 启用

在设备 TOML 的 [agent] 设置：

```toml
campus_url = "https://sp.school.local/api/v1/device-channel/{sn}"
```

HTTPS 为正式要求，环回 HTTP 仅测试。Core 与 Ability 同时更新，并使用相同 ProgramData/数据目录。空字符串关闭新增通道。

完整接口说明位于同工作区 classaegis-server/server/docs/campus-operations.md。

## 行为

- 原有 Dispatcher 继续验签、去重和生成执行回执。
- Core 在通知执行前落盘 RECEIVED，检查 expiresAt；Ability 观察实际窗口状态落盘 DISPLAYED/ACKNOWLEDGED 等，Toast 仅记 SUBMITTED。
- 通知生命周期与指令 SUCCESS 分开；不会把“指令成功”当人工已阅。
- Core 每十五秒向 SP 对账，通过本机 Ability 应用配置，配置版本和静默策略落盘；旧版本及同版本不同内容拒绝。
- Windows 实际音量和静音由 Core Audio 读取；受控字段偏离目标时重新同步。
- DIAGNOSTICS_COLLECT 在 Core 收集版本、连接、运行指标、Ability/配置状态、回执积压、可获取的磁盘剩余空间和两份日志尾部各 48KiB；同请求使用同一快照。客户端与 SP 双重脱敏。
- HTTP 网络由 Core 执行，Ability 只写本地事件；设备凭据请求不跟随重定向。

## 存储和故障

%ProgramData%/ClassAegis/campus 保存配置、恢复点、events、reports 和 diagnostics 快照。单项原子落盘，仅收到匹配的 SP 确认后删除；每类待传队列最多 1000 项。语法损坏或永久拒绝项移至 review 并保留原文，认证/网络错误等待恢复。快照十四天后清理。

磁盘写入失败、无交互桌面、无音频端点会失败或记录错误。现有 Windows 渲染器仍要求交互式桌面，Session 0 不因此成为支持；不保证任意崩溃条件下桌面动作恰好执行一次。

## 验证

普通回归：go test ./...。

TestLiveCampusSP 默认跳过。Java CampusOperationsIT 在 SP_GO_CONTRACT=true 时运行 Go 联调并注入临时凭据，使用生产 Core/Ability、真实 HTTP/MySQL，但替换桌面与音频硬件。

实际结果见服务端 docs/campus-verification.md。
