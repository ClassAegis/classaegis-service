# ClassAegis 查杀部署与验收

## Windows 内置模式

打包前将官方 Windows x64 发行包的解压目录设为 CLASSAEGIS_CLAMAV_DIR，将 freshclam 校验过的 main.cvd、daily.cvd、bytecode.cvd 所在目录设为 CLASSAEGIS_CLAMAV_DB。执行 cmd/ui 的 npm run tauri:build。安装包内 bin/clamav 带有 clamd、freshclam、依赖库和初始病毒库。发行许可见 licenses/ClamAV-COPYING.txt。参考版本 1.4.7，源码 https://github.com/Cisco-Talos/clamav/tree/clamav-1.4.7 。

默认使用 %ProgramData%\ClassAegis\av。服务首次启动将缺失的库导入 database 子目录，优先使用已部署的同名 CLD 或 CVD。配置示例见 conf/config.example.toml。修改 [av] 后重启能力服务。运行账户需要对数据库、隔离目录及日志目录有写权限。将配置与程序目录的写权限限定给受信任的管理员和运行账户。database_dir 与 quarantine_dir 必须为独立专用目录。管理器在 database_dir 上级写入 clamd.conf 和 freshclam.conf。

- deployment = "embedded" 由能力服务以前台子进程运行 clamd，异常退出后每 15 秒重试，Windows 作业对象随父进程退出清理子进程。Windows 使用 127.0.0.1:3310，Unix 默认使用本地套接字。
- update_mode = "online" 启动时及每两小时由 freshclam 向 database.clamav.net 检查更新，可在病毒库管理中手动更新。
- update_mode = "private" 配合 private_mirror = "http://mirror.intranet" 写入 PrivateMirror。仅使用指定镜像。更新失败会告警，已有可用库可继续扫描。
- 气隙部署在首次启动前设置 update_mode = "offline"，此模式只加载本地库。将通过可信部署流程验证的病毒库在同卷临时目录准备好，再原子替换到 database_dir，确保同名 CLD 与 CVD 只保留一份。点击“重载病毒库”并确认。RELOADING 仅表示接受请求，稍后刷新版本并检查日志。启动时缺库或库损坏会导致服务不可用，投放有效库后由管理器重试。

## Sidecar 与独立服务

同 Pod 设 deployment = "sidecar"，优先以空目录卷共享 socket = "/run/clamav/clamd.sock"，双方使用同一 UID。共享相同绝对路径且守护进程有读权限时设 shared_paths = true。也可用 127.0.0.1:3310。同 Pod 禁止发布端口。外部部署由服务端管理 freshclam、病毒库和日志，客户端支持发送 RELOAD。服务端最小配置如下。

```conf
Foreground yes
DatabaseDirectory /var/lib/clamav
LocalSocket /run/clamav/clamd.sock
LocalSocketMode 600
MaxThreads 4
MaxQueue 16
MaxScanTime 540000
StreamMaxLength 1536M
MaxFileSize 1536M
MaxScanSize 2047M
AlertExceedsMax yes
ConcurrentDatabaseReload no
LogTime yes
```

本机 TCP 用 TCPAddr 127.0.0.1 和 TCPSocket 3310 替代两条 LocalSocket 指令。独立实例设置 deployment = "service"。跨主机优先使用本机认证代理经双向 TLS 连接服务端网关。clamd 协议无认证且文件内容为明文，禁止暴露到不可信网络。直接内网连接必须先在服务端防火墙或 NetworkPolicy 默认拒绝入站，只允许指定业务源 IP 访问 TCP 3310，绑定指定私网 IP，再配置 allow_remote = true 和 address = "10.0.0.8:3310"。远程只使用 INSTREAM。客户端配置无法代替服务端防火墙。

全量病毒库通常占用约 1–2 GB 内存。每个 clamd 至少预留 2 GiB，建议 4 GiB 以上并按大文件并发实测调整。Pod 的 clamd 容器建议使用以下配额，并给临时目录预留并发流与解压空间。

```yaml
resources:
  requests:
    memory: 2Gi
    cpu: "1"
    ephemeral-storage: 8Gi
  limits:
    memory: 6Gi
    cpu: "4"
    ephemeral-storage: 16Gi
```

客户端默认 2 个并发，threads 可设 1–4。多实例共享时按所有实例合计并发规划，预留控制请求容量。排队上限 3 秒，单文件请求上限 600 秒，控制请求上限 5 秒。调整文件限制时同步修改 max_file_size_mb、StreamMaxLength、MaxFileSize 和 MaxScanSize。内置模式单文件支持 1–2047 MiB。

## 判定与隔离

本地可见文件使用 SCAN，其他文件使用 zINSTREAM 加 NUL、四字节大端分块长度及零长度结束块。每个连接只发送一次命令。完整且目标匹配的 OK 才通过。FOUND 自动隔离，旧版 report 也执行隔离。超限、断连、权限错误、隔离失败与未知响应均返回 ERROR。取消或未完成的任务不能作为放行凭据。接入文件流程时只允许成功且 verdict 为 OK 的结果通过。现有 AV_SCAN 是本地按需和定时查杀入口。

隔离区使用 Unix 0700、文件 0600，Windows 使用仅进程账户完全控制的受保护 ACL。写入隔离副本与 JSON 索引并同步落盘后移除源文件。索引保存原路径、UTC 时间、病毒名、大小及 SHA-256。恢复校验哈希并排他创建，恢复和永久删除均需用户明确确认。隔离文件为明文，运行账户、可接管权限的管理员或离线磁盘访问者仍可能读取。源文件被占用或改变时检查隔离失败告警，核实残留副本。

内置服务的标准输出及错误接入 logs/ability.log。按 request、size、verdict、virus、durationMs 排查。外部服务将前台日志和业务日志接入同一收集器，按时间和目标关联。监控 ALERT、E_AV_UNAVAILABLE、E_AV_INCOMPLETE 与更新失败。

## 复测

设置 CLAMAV_TEST_BIN、CLAMAV_TEST_DB 指向程序及官方库目录，运行 go test ./internal/ability/av -run TestRealClamd -count=1 -v。CLAMAV_LARGE=1 启用 1025 MiB 流测试，CLAMAV_PRIVATE_TEST=1 模拟私有镜像不可达。默认发送 EICAR 测试流并用无害文件及临时测试签名验证隔离。CLAMAV_EICAR_FILE=1 在专用测试机上验证 EICAR 文件全流程。go test ./... 包括协议异常、授权与 64 请求并发测试。
