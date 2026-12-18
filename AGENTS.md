# 开发规范

- 先读 [README.md](README.md) 和 [docs/operations.md](docs/operations.md)。
- 本项目是面向树莓派的低开销视频监控：媒体热路径交给 MediaMTX，`pi-cam` 只做认证、状态 API、WHEP/HLS 反向代理和内嵌 Web UI。不要自研媒体协议栈或对视频做软件转码。
- 后端 Go 使用标准库优先，保持单二进制 `CGO_ENABLED=0`；前端为 React + TypeScript（strict）+ Vite，构建产物由 `internal/webui/dist` 嵌入。
- 发布二进制需去符号（`-ldflags="-s -w"`）并用 `upx --best --lzma` 压缩；部署脚本同样用 UPX 压缩 MediaMTX，缺失 `upx` 时构建/部署直接失败。
- 新增业务能力优先走 `/api/*` 与独立组件/路由，保持已有接口路径与鉴权语义稳定；所有 `/api/*`（除 health、login、logout）和流代理都必须经过会话校验。用户统一通过 `users` 列表配置，所有用户权限相同，不引入角色分级。
- 服务保持可作为本地服务直接运行或被 nginx 反代：不恢复严格 systemd 沙箱或 HTTP 安全头限制；来自回环的 `X-Forwarded-For` / `X-Real-IP` 可用于获取真实客户端 IP。
- 凭据、真实配置与部署产物只放在 Git 忽略的 `out/`；不得提交密码、哈希或 cookie。日志不得输出密码。
- 改动后至少执行 `make verify`；涉及目标机行为的改动重新部署并验证健康检查、未登录 401、登录后状态接口与播放。
- 文档只记录当前行为，中文，简洁。
