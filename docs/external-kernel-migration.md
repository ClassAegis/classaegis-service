<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# 外部内核迁移分支

迁移分支的外围工作流单独产出 UI、框架依赖版 Widget、Ability、Launcher、Screen 和安装辅助程序，并附来源清单与原有许可。没有 Windows 安装包或第三方运行时。

本分支用于核对外围组件和内核之间的边界。移除了旧 Core 入口及其设备注册、MQTT、调度、回执、UI 服务和持久任务实现，也移除了依赖旧内核的 Debug 和 Ctl。历史版本及许可仍可从原有 Git 引用获取。

- Ability、Widget、Tauri/Vue、启动器、安装辅助程序和屏幕服务继续保留。保留 `internal/ipc`、通知和校园协议数据结构。安装侧兼容代码移至 `internal/legacyinstall`，其中包括 TOML 解析、Windows 服务探测和 DPAPI 交接。Wake-on-LAN 的输入校验仍在 Ability，实际传输能力仍依赖内核。
- 外部内核需要兼容启动器与 SCM 的 `-config`、`-service`，以及现有数据目录、服务名、凭据转换、升级回退和健康探测。
- UI 需要现有回环 HTTP、认证令牌、状态快照、事件流、任务 ID 与重启恢复。Ability 需要现有本机认证 IPC、能力协商、任务状态及通知事件补传。新内核只有注册、心跳和只读任务原型，暂时无法承接这些接口。
- 完整安装器构建在此分支停用，防止把缺少兼容层的组合交付给终端。后续必须用外部二进制恢复暂存与校验，并实际跑完整安装、升级、卸载、看门狗和托盘回归。正常构建与发布继续使用原主线。
