# pi-cam

树莓派本地视频监控：CSI 摄像头经 MediaMTX 采集并硬件 H.264 编码，`pi-cam` 提供 Apple HomeKit 摄像头、多用户登录、状态 API、WHEP/HLS 反向代理和内嵌 React 界面。

## 架构

```
摄像头 → mediamtx（采集 + 硬件 H.264）
           ├─ 127.0.0.1:8889  WHEP 信令
           ├─ 127.0.0.1:8888  LL-HLS
           ├─ 127.0.0.1:9997  Control API
           ├─ :8554           RTSP → pi-cam → Apple「家庭」（SRTP / JPEG）
           └─ :8189/udp       WebRTC 媒体
浏览器 → :8080 pi-cam（页面、/api/*、/rpi_cam/whep、/rpi_cam/）
```

WebRTC 媒体走 UDP 8189 直连 MediaMTX，不经过 `pi-cam` 或 HTTP 反向代理。

## 端口

| 端口 | 协议 | 监听 | 用途 |
| --- | --- | --- | --- |
| 8080 | TCP | 所有接口 | pi-cam 页面、API、WHEP/HLS 反向代理 |
| 8554 | TCP | 所有接口 | RTSP（用户认证，仅 TCP） |
| 8189 | UDP | 所有接口 | WebRTC 媒体 |
| 51826 | TCP | 所有接口 | HomeKit 配对、控制和快照 |
| 5353 / 动态端口 | UDP | 局域网 | mDNS 发现 / HomeKit 加密视频和控制反馈 |
| 8888 / 8889 / 9997 | TCP | 127.0.0.1 | MediaMTX HLS / WHEP 信令 / Control API |

## 部署

本机需要 Go、pnpm、Git 和 `upx`；目标机为 arm64 Linux、systemd，`pi` 用户可免密 sudo。启用 HomeKit 时，部署脚本会按需通过 apt 安装 FFmpeg。

```sh
./deploy/install.sh rpi
```

`rpi` 名称不可用时指定 IP：

```sh
PI_CAM_SSH_OPTS="-o HostName=192.168.8.221" ./deploy/install.sh rpi
```

安装位置：

- `/usr/local/bin/pi-cam`、`/usr/local/bin/mediamtx`（均经 UPX 压缩）
- `/etc/pi-cam/config.yaml`、`/etc/mediamtx/mediamtx.yml`
- `/etc/systemd/system/pi-cam.service`、`/etc/systemd/system/mediamtx.service`

访问 `http://<rpi-ip>:8080/`。RTSP 地址为 `rtsp://<rpi-ip>:8554/rpi_cam`。

## Apple HomeKit

部署模板默认启用 HomeKit。在同一局域网的「家庭」App 中选择「添加配件」→「更多选项」→ `rpi_cam`，输入部署终端显示的配对码。

- `out/deploy/homekit-pin.txt` 保存 8 位配对码，首次启用时自动生成，以后复用。也可以预先写入指定的 8 位数字。树莓派上的设备身份和配对记录保存在 `/var/lib/pi-cam/homekit/`，重启和部署时保留。
- HomeKit 使用 `cameras` 第一项的 `id`，Web 显示 `name`（树莓派摄像头）。设 `homekit.enabled: false` 后重新部署可关闭 HomeKit。
- 支持 JPEG 快照和两路实时观看，无音频和 HKSV。1280×720@15、640×360@30、320×240@15 由 MediaMTX 按需调用 FFmpeg 转码，其他请求（含 720p@30）直接转发 1080p 主流。码率不随网络变化。

## 用户

Web 登录有效期为 30 天（`session_ttl: 720h`），从登录时开始计算。会话保存在内存中，重启 `pi-cam` 后需要重新登录。

`out/deploy/credentials.txt` 每行一个用户，格式为 `用户名=密码`，所有用户权限相同。首次部署会生成 `admin` 和随机密码。修改该文件后重新运行 `./deploy/install.sh rpi`，脚本会同步生成 pi-cam 的 bcrypt 哈希和 MediaMTX 的 `sha256:` 哈希。Web 与 RTSP 使用同一组用户。

## 配置

- `deploy/config.example.yaml`：部署脚本填充 `users` 和 `homekit.pin`。`listen` 默认 `:8080`，仅本机服务或放在 nginx 后时可改为 `127.0.0.1:8080`；请求来自回环地址时使用 `X-Forwarded-For` / `X-Real-IP` 作为客户端 IP。
- `deploy/mediamtx.example.yml`：MediaMTX 配置模板，部署脚本填充用户后写入 `/etc/mediamtx/mediamtx.yml`。默认 1920×1080@30、H.264 Baseline 4.0、4 Mbps、硬件编码。修改视频参数时同步更新 `cameras`。
- 修改 `deploy/*.example.*` 后重新部署即可生效。

## 构建

```sh
make build   # 前端 + 本机二进制 + linux/arm64 二进制（-s -w 后 UPX 压缩）
make vet
```

Makefile 在 `out/` 中为 `brutella/dnssd` 应用 `deploy/dnssd-v1.2.14.patch`，修复配对时更新 mDNS 记录与服务注册之间的竞态。直接运行 `go build` 会跳过此补丁。

前端开发：`cd web && pnpm dev`，接口与流代理到 `VITE_DEV_TARGET`（默认 `http://192.168.8.221:8080`）。
