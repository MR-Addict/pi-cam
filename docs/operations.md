# 运维与排错

## 目标机布局

| 内容 | 路径 | 权限 |
| --- | --- | --- |
| pi-cam 二进制 | `/usr/local/bin/pi-cam` | `root:root 0755`，`-s -w` + UPX |
| MediaMTX 二进制 | `/usr/local/bin/mediamtx` | `root:root 0755`，UPX |
| pi-cam 配置 | `/etc/pi-cam/config.yaml` | `root:pi-cam 0640` |
| MediaMTX 配置 | `/etc/mediamtx/mediamtx.yml` | `root:mediamtx 0640` |
| systemd 单元 | `/etc/systemd/system/pi-cam.service`、`mediamtx.service` | `root:root 0644` |

服务用户：`pi-cam`（无附加组，不接触摄像头设备）；`mediamtx`（附加组 `video`、`render`）。

## 认证模型

- Web：用户名 + bcrypt 哈希存 pi-cam 配置；登录后发放 `HttpOnly; SameSite=Strict` 会话 cookie，有效期 7 天（进程重启后全部失效）。同一 IP 连续失败 5 次锁定 30 秒。会话保存在内存。
- 反代：`/<id>/whep*` 与 `/<id>/*`（HLS）都要求有效会话 cookie，未登录返回 401。
- MediaMTX 本机回环（`127.0.0.1`、`::1`）免密只读，供 pi-cam 反代和读取状态；因此不要在配置里给 MediaMTX 设置 `*TrustedProxies`，否则 MediaMTX 会把反代追加的 `X-Forwarded-For` 当成真实客户端 IP 而拒绝。
- RTSP：局域网客户端必须使用 `viewer` + 同一密码（MediaMTX 配置中存 `sha256:` 哈希），未认证返回 401。RTSP 只开 TCP。

## 常用命令

```sh
# 查看状态与日志
systemctl status mediamtx pi-cam
journalctl -u mediamtx -u pi-cam -f
journalctl -u mediamtx -n 50 --no-pager

# 校验配置并重启
sudo /usr/local/bin/mediamtx --validate-conf=/etc/mediamtx/mediamtx.yml
sudo systemctl restart mediamtx
sudo systemctl restart pi-cam

# 从 rpi 本机探测
curl -s http://127.0.0.1:8080/api/health
curl -s http://127.0.0.1:9997/v3/paths/list
```

## 排错

### 页面显示“摄像头离线”

1. 在 rpi 上确认 `rpicam-hello --list-cameras` 能看到摄像头，`rpicam-still -n -t 1500 -o /tmp/cam.jpg` 能写出文件。
2. 查看 `journalctl -u mediamtx -n 30`，常见问题：
   - CSI 排线接触不良或损坏：`Camera frontend has timed out`。
   - 摄像头被其他进程占用：`Device or resource busy`。
   - 摄像头型号与 `rpiCameraCodec`/profile 不兼容。
3. `curl -s http://127.0.0.1:9997/v3/paths/list` 中 `ready`、`online` 应为 `true`。

### WebRTC 连不上但 HLS 正常

- 浏览器必须能访问 rpi 的 UDP 8189；防火墙或跨网段会阻断媒体，界面会自动降级到 HLS。
- `journalctl -u mediamtx` 若出现 `error getting local interfaces`，检查 `mediamtx.service` 的 `RestrictAddressFamilies` 是否包含 `AF_NETLINK`。
- WHEP 回答里的 `a=candidate` 应包含 rpi 的局域网 IP 与 `8189 udp`。
- 浏览器 WebRTC 不支持带 B 帧的 H.264；当前固定 `baseline` profile 规避。

### HLS 返回 302 或 401

- `/cam/index.m3u8` 首次返回 302 到 `?cookieCheck=1` 是 MediaMTX 的正常行为，跟随跳转即可；明文 HTTP 下会话标识通过查询参数传递，hls.js 会自动处理。
- 先确认已登录：`curl -i http://<ip>:8080/cam/index.m3u8` 在未带 cookie 时返回 401 属于预期。

### 修改摄像头参数

编辑 `deploy/mediamtx.example.yml` 中 `paths.cam` 的 `rpiCamera*` 字段，然后重跑部署脚本。pi-cam 的 `cameras[0]` 只负责界面展示用的分辨率/帧率/码率，保持同步即可。

### 更换或找回密码

```sh
# 设置新密码（同时更新 pi-cam 与 MediaMTX 的哈希）
PI_CAM_PASSWORD='新密码' ./deploy/install.sh rpi
```

脚本会把新账号密码写回 `out/deploy/credentials.txt`。若该文件丢失但 rpi 已有配置，脚本会拒绝覆盖，需显式传入 `PI_CAM_PASSWORD`。

## 已知事项

- 两个二进制均使用 UPX 压缩，启动时自解压会带来少量启动耗时（MediaMTX 约 2.4 秒就绪），运行期 RSS 与未压缩版本基本一致；本机构建/部署需要安装 `upx`。
- 明文 HTTP，按设计不提供 HTTPS。
- 无音频、无录像、无多摄像头网格；数据模型和路由已按后续扩展预留。
- 供电不足会在 `dmesg` 留下 `Undervoltage detected!`，可能导致摄像头掉线或降频，建议使用足额 5V/3A 电源。
