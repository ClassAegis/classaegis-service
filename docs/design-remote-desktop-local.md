<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# 本地远程桌面预览（第一阶段）

当前实现是独立的 `screenserver.exe`，用于先验证 Windows 当前用户会话的桌面采集链路。

## 使用

```powershell
screenserver.exe -listen 127.0.0.1:39819 -fps 5 -width 1280 -quality 55 -max-seconds 600
```

启动时必须由当前用户确认采集。程序只绑定 `127.0.0.1`，不会接受局域网连接；默认最多运行 10 分钟，达到时限自动停止。浏览器可打开：

- `http://127.0.0.1:39819/stream.mjpg`：本地 MJPEG 预览
- `http://127.0.0.1:39819/status`：状态和帧计数
- `POST http://127.0.0.1:39819/stop`：停止采集

Windows 版本使用当前交互用户会话中的 PowerShell/System.Drawing 截图，输出 JPEG 后由本地 HTTP 服务复用最新帧。该实现是第一阶段联调方案，性能和多显示器支持有限；后续应替换为 DXGI Desktop Duplication 或 Windows Graphics Capture，并接入 H.264/WebRTC。

## 未包含

- 云端或 SP 信令
- 远程输入控制
- 文件、剪贴板和音频转发
- 局域网监听

这些功能必须在会话授权、审计和 Windows 用户会话助手完成后再加入。
