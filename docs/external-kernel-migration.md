<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# 外部内核迁移分支

迁移分支的外围工作流单独产出 UI、框架依赖版 Widget、Ability、Launcher、Screen 和安装辅助程序，并附来源清单与原有许可。没有 Windows 安装包或第三方运行时。

本分支用于核对外围组件和内核之间的边界。移除了旧 Core 入口及其设备注册、MQTT、调度、回执、UI 服务和持久任务实现，也移除了依赖旧内核的 Debug 和 Ctl。历史版本及许可仍可从原有 Git 引用获取。

- Ability、Widget、Tauri/Vue、启动器、安装辅助程序和屏幕服务继续保留。保留 `internal/ipc`、通知和校园协议数据结构。安装侧兼容代码移至 `internal/legacyinstall`，其中包括 TOML 解析、Windows 服务探测和 DPAPI 交接。Wake-on-LAN 的输入校验仍在 Ability，实际传输能力仍依赖内核。

## Windows 接入范围

设置 `[agent].external_core = true` 会启用外部内核适配。共用配置须保留 `device.school_code` 和 `device.sn`，并配置独立的本机 `agent.ipc_token`。外部模式不使用 MQTT 令牌作为本机认证。未设置该开关时，外围继续使用原来的回环 HTTP，社区版构建和发布继续使用主线。

| 环节 | 外部模式行为 | 尚待补齐 |
| --- | --- | --- |
| Launcher、SCM | 沿用 `bin\ClassAegisCore.exe -config <路径>` 和 SCM 的 `-service -config <路径>`。同名 SCM 服务存在或无法确认归属时，不启动前台 Core | 正式安装、升级、卸载、看门狗与回退验证 |
| 数据、凭据 | 共用配置供本机接入。服务的 Nexus 配置、TLS 材料及回执库放在 `%ProgramData%\ClassAegis\core-private`。安装辅助程序已有目录保护逻辑 | 安全布置新凭据，处理旧 MQTT、DPAPI 和持久状态的迁移、备份与回退 |
| Ability | 通过 `\\.\pipe\ClassAegis.Core.Status.v1` 登记当前登录会话的桌面模块，定期续租。未启动任务执行器和计划任务 | 接入可执行能力、任务结果与通知补传 |
| Tauri、Vue | 复用 `get_status`、`wait_core_change` 和 `stop_core_watch`。原生命令校验本机管道所有者后请求状态，隐藏、最小化和销毁时取消等待，重开时补完整快照 | 正式版托盘重建、断线和多会话实测 |
| 本地任务和 Widget | 本地执行能力为空。UI 显示只读，任务接口明确返回暂不可用 | 本地任务 ID 与重启恢复、Widget 通知和已阅 |
| 校内只读任务 | Nexus 到 Core 仍使用原 `device_info` 设备协议 | Spring 与 Nexus 的设备绑定目前需手动配置，注册与心跳尚未同步到 Spring |

完整安装器构建仍在迁移分支停用。正式切换前须恢复外部二进制暂存及校验，并在隔离机器完成安装、升级与回退验收。回退须恢复同一版本的 Core、外围和共用配置，并保留新旧内核各自的数据及凭据。
