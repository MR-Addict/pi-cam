# pi-cam

树莓派本地视频监控：CSI 摄像头经 MediaMTX 硬件编码推流，由自研 Go 单二进制提供登录、状态 API、逆向代理和内嵌的 React 界面。面向局域网、低延迟、低开销设计。

当前支持单路 1080p30 H.264：浏览器优先 WebRTC，失败自动降级到 LL-HLS；同时开放带认证的 RTSP。多个本地用户权限相同，可作为独立本地服务运行，也方便放在 nginx 反向代理之后。

## 架构

```
OV5647 (CSI)
   │ libcamera (MediaMTX 内置)
   ▼
mediamtx  ── 采集 + 硬件 H.264 编码 (VPU)
   ├─ 127.0.0.1:8889  WHEP 信令 ─┐
   ├─ 127.0.0.1:8888  LL-HLS  ───┤ 反向代理（需登录）
   ├─ 127.0.0.1:9997  Control API│
   ├─ :8554           RTSP（用户认证）
   └─ :8189/udp       WebRTC ICE（媒体直连）
                                 │
浏览器 ──HTTP :8080──► pi-cam（Go 单二进制，内嵌 Web UI）
                          /api/health      健康检查（免登录）
                          /api/login|logout|session
                          /api/cameras     摄像头与 MediaMTX 状态
                          /api/system      温度/负载/内存/运行时间
                          /<cam>/whep      WHEP 信令代理
                          /<cam>/           HLS 代理
```

- 浏览器 WebRTC 媒体不经过 `pi-cam`，只经 `:8189/udp` 直连 MediaMTX。
- `pi-cam` 作为媒体/API 与界面之间的 BFF，后续多摄像头、设置、事件等功能都在这里扩展。
- MediaMTX 固定 `v1.22.1`，官方 arm64 二进制，随部署脚本校验 SHA-256 安装。

## 目录

```
cmd/pi-cam/           入口：服务启动、hash-password 子命令
internal/config/      YAML 配置加载与校验
internal/auth/        bcrypt 校验、内存会话、登录失败限速
internal/camera/      MediaMTX Control API 客户端
internal/system/      procfs/sysfs 状态采集
internal/server/      HTTP API、认证中间件、WHEP/HLS 反代、静态资源
internal/webui/       go:embed 内嵌前端构建产物（不提交）
web/                  React + TypeScript + Vite 前端
deploy/               systemd 单元、配置模板、install.sh
docs/                 运维与排错
out/                  构建与部署临时产物，Git 忽略（含凭据）
```

## 部署

目标机要求：Raspberry Pi 4、已识别并能出帧的 CSI 摄像头、Raspberry Pi OS / Debian 13、systemd、可 SSH 登录并有免密 sudo 权限的 `pi` 用户。

```sh
./deploy/install.sh rpi
```

脚本会：构建前端和 arm64 二进制 → 下载并校验 MediaMTX → 创建 `mediamtx`、`pi-cam` 系统用户 → 安装 `/usr/local/bin/{pi-cam,mediamtx}`、`/etc/pi-cam/config.yaml`、`/etc/mediamtx/mediamtx.yml`、两个 systemd 单元 → 启用并重启服务 → 做健康检查。

- 用户保存在 `out/deploy/credentials.txt`（0600，Git 忽略），每行一个 `用户名=密码`；首次部署会生成 `admin` 和随机密码。
- 多用户：直接在该文件中追加或修改 `用户名=密码` 行，再运行 `./deploy/install.sh rpi`。脚本会为每个用户生成 pi-cam bcrypt 哈希和 MediaMTX 哈希；所有用户权限相同。
- 单个用户改密也可以运行 `PI_CAM_PASSWORD='新密码' ./deploy/install.sh rpi`（默认用户 `admin`，可用 `PI_CAM_USER` 指定已有用户名）。
- 如果 `rpi` 的 mDNS 名称不稳定，可指定 IP：

```sh
PI_CAM_SSH_OPTS="-o HostName=192.168.8.221" ./deploy/install.sh rpi
```

访问 `http://<rpi-ip>:8080/`。RTSP 地址 `rtsp://<rpi-ip>:8554/cam`，任意配置用户的用户名和密码均可登录和拉流。

### 端口

| 端口 | 协议 | 监听 | 用途 |
| --- | --- | --- | --- |
| 8080 | TCP | 所有接口 | pi-cam Web 界面、API、WHEP/HLS 反代（需登录） |
| 8554 | TCP | 所有接口 | RTSP（Basic 认证） |
| 8189 | UDP | 所有接口 | WebRTC ICE 媒体 |
| 8888 / 8889 / 9997 | TCP | 仅 127.0.0.1 | MediaMTX HLS / WHEP 信令 / Control API |

MediaMTX 的 RTMP、SRT、MoQ、metrics、pprof、playback、录像均关闭。

## 配置

- `deploy/config.example.yaml`：pi-cam 配置模板，`users` 为 `username` + bcrypt `password_hash` 列表，部署时填充并落到 `/etc/pi-cam/config.yaml`（`root:pi-cam 0640`）。
- `deploy/mediamtx.example.yml`：MediaMTX 配置模板，部署时按相同用户列表填充 `authInternalUsers`（`sha256:` 哈希，权限均为只读 `cam`），落到 `/etc/mediamtx/mediamtx.yml`（`root:mediamtx 0640`）。
- 默认画面：1920×1080@30、H.264 Baseline 4.1、4 Mbps、IDR 周期 30 帧、硬件编码。OV5647 的 1080p 为传感器中心裁切；要完整视野可改 1296×972。
- 摄像头参数、bitrate 等直接改 `deploy/mediamtx.example.yml` 后重跑部署脚本；MediaMTX 的 `paths.cam` 与 pi-cam 的 `cameras[0]` 的 `id` 需保持一致。

### 作为本地服务与 nginx 反向代理

- 服务默认监听 `:8080`；仅本机使用时把 `/etc/pi-cam/config.yaml` 的 `listen` 改为 `127.0.0.1:8080` 即可。
- nginx 反代到 `http://127.0.0.1:8080` 时转发 `Host` 和 `X-Forwarded-For`（或 `X-Real-IP`）；pi-cam 仅在请求来自本机回环地址时信任这些头，用于登录限速。
- WebRTC 媒体走 UDP 8189，不经过 HTTP/nginx；nginx 只需反代 HTTP（页面、API、WHEP 信令、HLS）。
- systemd 单元只保留常规运行参数（用户、重启、启动顺序），未启用沙箱加固；HTTP 层也未附加 CSP/X-Frame-Options 等限制。

## 开发与测试

```sh
make build      # 前端 + 本机二进制 + linux/arm64 二进制（-s -w 去符号后 UPX 压缩）
make test       # 构建前端后运行 go test ./...
make vet
make verify     # test + vet + build
```

需要本机已安装 `upx`（`brew install upx`）。`pi-cam` 的 linux/arm64 产物构建时带 `-ldflags="-s -w"`，随后用 `upx --best --lzma` 压缩；MediaMTX 首次部署时解压到 `out/deploy/mediamtx.raw` 并压缩为 `out/deploy/mediamtx` 缓存，后续部署如果 raw 未变化则直接复用。压缩结果会在上传前用 `upx -t` 校验。

前端开发可运行 `cd web && pnpm dev`，默认把 `/api` 与 `/cam` 代理到 `http://192.168.8.221:8080`，可用 `VITE_DEV_TARGET` 覆盖。

## 当前验证结果

- 摄像头：OV5647，`rpicam-still` 输出 1920×1080 JPEG，硬件 H.264 1080p30 编码正常（约 3.6 Mbps，单核约 20%）。
- 部署后：WebRTC 播放 1920×1080、30 fps、约 4 Mbps，往返延迟个位数毫秒；HLS 降级可播放；RTSP 用户认证通过、无认证 401。
- 性能：2 路 WebRTC 观看时 `mediamtx` + `mtxrpicam` + `pi-cam` 合计约 0.37 个核（整机 4 核约 9%），常驻内存合计约 96 MB，温度约 41°C。
- 供电仍有 `Undervoltage detected!` 记录，长期运行前建议更换足额 5V/3A 电源。
- UPX 压缩：`pi-cam` 11.7 MB → 去符号 8.3 MB → UPX 2.4 MB（29%）；`mediamtx` 66.9 MB → UPX 24.7 MB（37%）；目标机两个二进制合计约 27 MB（原 78.6 MB）。UPX 版本启动时会自解压，MediaMTX 从启动到画面就绪约 2.4 秒，常驻内存与未压缩版本基本一致。

更多运维与排错见 [docs/operations.md](docs/operations.md)。
