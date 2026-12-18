#!/usr/bin/env bash
# Build pi-cam, install it with MediaMTX and both systemd units on the Raspberry Pi.
# Usage: ./deploy/install.sh [ssh-host]
# Optional env:
#   PI_CAM_SSH_OPTS="-o ..."   extra ssh/scp options, e.g. "-o HostName=192.168.8.221"
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

HOST="${1:-rpi}"
SSH_CMD=(ssh -o BatchMode=yes -o ConnectTimeout=10)
SCP_CMD=(scp -q -o BatchMode=yes -o ConnectTimeout=10)
if [ -n "${PI_CAM_SSH_OPTS:-}" ]; then
  read -r -a EXTRA_OPTS <<<"$PI_CAM_SSH_OPTS"
  SSH_CMD+=("${EXTRA_OPTS[@]}")
  SCP_CMD+=("${EXTRA_OPTS[@]}")
fi
remote() { "${SSH_CMD[@]}" "$HOST" "$@"; }

MEDIAMTX_VERSION="v1.22.1"
MEDIAMTX_ASSET="mediamtx_${MEDIAMTX_VERSION}_linux_arm64.tar.gz"
MEDIAMTX_BASE="https://github.com/bluenviron/mediamtx/releases/download/${MEDIAMTX_VERSION}"

DEPLOY_DIR="out/deploy"
CRED_FILE="${DEPLOY_DIR}/credentials.txt"
PIN_FILE="${DEPLOY_DIR}/homekit-pin.txt"
mkdir -p "$DEPLOY_DIR/rendered"
chmod 700 "$DEPLOY_DIR/rendered"

command -v upx >/dev/null 2>&1 || {
  echo "未找到 upx，请先安装（例如 brew install upx）" >&2
  exit 1
}

echo "==> 检查 SSH 连接"
remote true

echo "==> 准备 MediaMTX ${MEDIAMTX_VERSION}"
if [ ! -f "${DEPLOY_DIR}/${MEDIAMTX_ASSET}" ]; then
  curl -fL --retry 3 -o "${DEPLOY_DIR}/${MEDIAMTX_ASSET}" "${MEDIAMTX_BASE}/${MEDIAMTX_ASSET}"
fi
if [ ! -f "${DEPLOY_DIR}/checksums.sha256" ]; then
  curl -fsSL --retry 3 -o "${DEPLOY_DIR}/checksums.sha256" "${MEDIAMTX_BASE}/checksums.sha256"
fi
(cd "$DEPLOY_DIR" && grep "${MEDIAMTX_ASSET}\$" checksums.sha256 | shasum -a 256 -c -)
RAW_MEDIAMTX="${DEPLOY_DIR}/mediamtx.raw"
PACKED_MEDIAMTX="${DEPLOY_DIR}/mediamtx"
if [ ! -f "$RAW_MEDIAMTX" ]; then
  rm -rf "${DEPLOY_DIR}/mtx-extract"
  mkdir -p "${DEPLOY_DIR}/mtx-extract"
  tar -xzf "${DEPLOY_DIR}/${MEDIAMTX_ASSET}" -C "${DEPLOY_DIR}/mtx-extract" mediamtx
  mv "${DEPLOY_DIR}/mtx-extract/mediamtx" "$RAW_MEDIAMTX"
  rmdir "${DEPLOY_DIR}/mtx-extract"
fi
if ! upx -t -q "$PACKED_MEDIAMTX" >/dev/null 2>&1 || [ "$RAW_MEDIAMTX" -nt "$PACKED_MEDIAMTX" ]; then
  echo "==> UPX 压缩 MediaMTX"
  cp "$RAW_MEDIAMTX" "$PACKED_MEDIAMTX"
  upx --best --lzma -q "$PACKED_MEDIAMTX"
fi
upx -t -q "$PACKED_MEDIAMTX" >/dev/null

echo "==> 构建 pi-cam（前端 + 本机/arm64 二进制）"
make build

ADDRESS="$(remote "hostname -I | awk '{print \$1}'")"
if [ -z "$ADDRESS" ]; then
  echo "无法获取 rpi 的 IP 地址" >&2
  exit 1
fi

umask 077
# credentials.txt: one user per line, "username=password"; '#' comments are ignored.
if [ ! -f "$CRED_FILE" ]; then
  if remote "test -f /etc/pi-cam/config.yaml"; then
    echo "远程已有配置，但本机缺少 ${CRED_FILE}；请创建该文件（每行 用户名=密码）后重跑。" >&2
    exit 1
  fi
  GENERATED_PASSWORD="$(openssl rand -base64 24 | tr '+/' '-_' | tr -d '=' | cut -c1-20)"
  {
    echo "# 每行一个用户：用户名=密码；修改后重新运行 deploy/install.sh 生效。"
    printf 'admin=%s\n' "$GENERATED_PASSWORD"
  } >"$CRED_FILE"
  unset GENERATED_PASSWORD
fi
chmod 600 "$CRED_FILE"

valid_pin() {
  # HAP forbids repeated digits and the two eight-digit sequences.
  [[ "$1" =~ ^[0-9]{8}$ && "$1" != 12345678 && "$1" != 87654321 && -n "${1//${1:0:1}/}" ]]
}

HOMEKIT_ENABLED="$(awk '/^homekit:/{hk=1; next} /^[^[:space:]]/{hk=0} hk && $1 == "enabled:" {print $2; exit}' deploy/config.example.yaml)"
pin=''
case "$HOMEKIT_ENABLED" in
  true)
    if [ ! -f "$PIN_FILE" ]; then
      while ! valid_pin "$pin"; do
        pin="$(openssl rand -hex 32 | tr -d 'a-f' | cut -c1-8)"
      done
      printf '%s\n' "$pin" >"$PIN_FILE"
    fi
    chmod 600 "$PIN_FILE"
    pin="$(<"$PIN_FILE")"
    valid_pin "$pin" || { echo "${PIN_FILE} 中的 HomeKit 配对码无效" >&2; exit 1; }
    ;;
  false) ;;
  *) echo "homekit.enabled 必须为 true 或 false" >&2; exit 1 ;;
esac

echo "==> 渲染配置"
SEEN_USERS="${DEPLOY_DIR}/rendered/users.names"
PI_CAM_USERS_YAML="${DEPLOY_DIR}/rendered/pi-cam-users.yaml"
MTX_USERS_YAML="${DEPLOY_DIR}/rendered/mediamtx-users.yaml"
: >"$SEEN_USERS"
: >"$PI_CAM_USERS_YAML"
: >"$MTX_USERS_YAML"
while IFS= read -r cred_line || [ -n "$cred_line" ]; do
  cred_line="${cred_line%$'\r'}"
  case "$cred_line" in
    ''|'#'*) continue ;;
  esac
  case "$cred_line" in
    *=*) ;;
    *)
      echo "凭据格式错误，应为 用户名=密码" >&2
      exit 1
      ;;
  esac
  cred_user="${cred_line%%=*}"
  cred_pass="${cred_line#*=}"
  if ! printf '%s' "$cred_user" | grep -Eq '^[A-Za-z0-9_-]+$'; then
    echo "用户名不合法：${cred_user}" >&2
    exit 1
  fi
  if [ -z "$cred_pass" ]; then
    echo "用户 ${cred_user} 的密码为空" >&2
    exit 1
  fi
  if grep -qx "$cred_user" "$SEEN_USERS"; then
    echo "用户名重复：${cred_user}" >&2
    exit 1
  fi
  printf '%s\n' "$cred_user" >>"$SEEN_USERS"
  pi_hash="$(printf '%s' "$cred_pass" | out/pi-cam hash-password)"
  mtx_hash="sha256:$(printf '%s' "$cred_pass" | openssl dgst -sha256 -binary | openssl base64)"
  printf '  - username: "%s"\n    password_hash: "%s"\n' "$cred_user" "$pi_hash" >>"$PI_CAM_USERS_YAML"
  printf '  - user: "%s"\n    pass: "%s"\n    ips: []\n    permissions:\n      - action: read\n        path: rpi_cam\n' "$cred_user" "$mtx_hash" >>"$MTX_USERS_YAML"
done <"$CRED_FILE"
if [ ! -s "$SEEN_USERS" ]; then
  echo "${CRED_FILE} 中至少需要一个用户" >&2
  exit 1
fi
unset cred_line cred_user cred_pass pi_hash mtx_hash

printf '%s\n' "$pin" | awk -v repl="$PI_CAM_USERS_YAML" '
  NR == 1 { pin = $0; next }
  $0 == "__PI_CAM_USERS__" { while ((getline line < repl) > 0) print line; close(repl); next }
  { sub(/__HOMEKIT_PIN__/, pin); print }
' - deploy/config.example.yaml >"${DEPLOY_DIR}/rendered/pi-cam.yaml"
awk -v repl="$MTX_USERS_YAML" '
  $0 == "__MEDIAMTX_USERS__" { while ((getline line < repl) > 0) print line; close(repl); next }
  { print }
' deploy/mediamtx.example.yml >"${DEPLOY_DIR}/rendered/mediamtx.yml"
if grep -Eq '__PI_CAM_USERS__|__MEDIAMTX_USERS__|__HOMEKIT_PIN__' "${DEPLOY_DIR}/rendered/pi-cam.yaml" "${DEPLOY_DIR}/rendered/mediamtx.yml"; then
  echo "配置模板占位符替换失败" >&2
  exit 1
fi

echo "==> 上传到 ${HOST}"
remote "rm -rf /tmp/pi-cam-deploy && mkdir -p /tmp/pi-cam-deploy && chmod 700 /tmp/pi-cam-deploy"
"${SCP_CMD[@]}" out/pi-cam-linux-arm64 "${HOST}:/tmp/pi-cam-deploy/pi-cam"
"${SCP_CMD[@]}" "${DEPLOY_DIR}/mediamtx" "${HOST}:/tmp/pi-cam-deploy/mediamtx"
"${SCP_CMD[@]}" "${DEPLOY_DIR}/rendered/pi-cam.yaml" "${HOST}:/tmp/pi-cam-deploy/pi-cam.yaml"
"${SCP_CMD[@]}" "${DEPLOY_DIR}/rendered/mediamtx.yml" "${HOST}:/tmp/pi-cam-deploy/mediamtx.yml"
"${SCP_CMD[@]}" deploy/systemd/pi-cam.service deploy/systemd/mediamtx.service "${HOST}:/tmp/pi-cam-deploy/"

echo "==> 安装并启动 systemd 服务"
remote "bash -s -- ${HOMEKIT_ENABLED}" <<'REMOTE'
set -euo pipefail
DEPLOY=/tmp/pi-cam-deploy
SUDO=sudo

if [ "$1" = true ] && ! command -v ffmpeg >/dev/null; then
  echo "==> 安装 HomeKit 快照和预览流依赖 FFmpeg"
  $SUDO apt-get update
  $SUDO apt-get install -y --no-install-recommends ffmpeg
fi

for account in mediamtx pi-cam; do
  if ! id -u "$account" >/dev/null 2>&1; then
    $SUDO useradd --system --no-create-home --shell /usr/sbin/nologin "$account"
  fi
done
$SUDO usermod -aG video,render mediamtx

$SUDO install -d -m 0750 -o root -g pi-cam /etc/pi-cam
$SUDO install -d -m 0750 -o root -g mediamtx /etc/mediamtx

$SUDO install -m 0755 -o root -g root "$DEPLOY/pi-cam" /usr/local/bin/pi-cam
$SUDO install -m 0755 -o root -g root "$DEPLOY/mediamtx" /usr/local/bin/mediamtx
$SUDO install -m 0640 -o root -g pi-cam "$DEPLOY/pi-cam.yaml" /etc/pi-cam/config.yaml
$SUDO install -m 0640 -o root -g mediamtx "$DEPLOY/mediamtx.yml" /etc/mediamtx/mediamtx.yml
$SUDO install -m 0644 -o root -g root "$DEPLOY/pi-cam.service" /etc/systemd/system/pi-cam.service
$SUDO install -m 0644 -o root -g root "$DEPLOY/mediamtx.service" /etc/systemd/system/mediamtx.service

$SUDO /usr/local/bin/mediamtx --validate-conf=/etc/mediamtx/mediamtx.yml >/dev/null
$SUDO systemd-analyze verify /etc/systemd/system/mediamtx.service /etc/systemd/system/pi-cam.service
$SUDO systemctl daemon-reload
$SUDO systemctl enable mediamtx.service pi-cam.service
$SUDO systemctl restart mediamtx.service
sleep 2
$SUDO systemctl restart pi-cam.service
sleep 1
systemctl is-active --quiet mediamtx.service
systemctl is-active --quiet pi-cam.service
rm -rf "$DEPLOY"
REMOTE

echo "==> 冒烟测试 http://${ADDRESS}:8080"
for _ in $(seq 1 15); do
  if curl -fsS --max-time 2 "http://${ADDRESS}:8080/api/health" >/dev/null 2>&1; then
    break
  fi
  sleep 1
done
curl -fsS --max-time 3 "http://${ADDRESS}:8080/api/health" >/dev/null
UNAUTH_STATUS="$(curl -s -o /dev/null -w '%{http_code}' --max-time 3 "http://${ADDRESS}:8080/api/cameras")"
if [ "$UNAUTH_STATUS" != "401" ]; then
  echo "未登录访问 /api/cameras 返回 ${UNAUTH_STATUS}，预期 401" >&2
  exit 1
fi
if [ "$HOMEKIT_ENABLED" = true ]; then
  STATUS="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 3 -X POST "http://${ADDRESS}:51826/resource")"
  if [ "$STATUS" != "401" ]; then
    echo "未配对访问 HomeKit 快照返回 ${STATUS}，预期 401" >&2
    exit 1
  fi
fi

USER_LIST="$(awk '!/^#/ && /=/ { idx = index($0, "="); printf "%s ", substr($0, 1, idx - 1) }' "$CRED_FILE")"
echo
echo "部署完成"
echo "  地址: http://${ADDRESS}:8080/"
echo "  用户: ${USER_LIST}（密码见 ${CRED_FILE}，每行 用户名=密码）"
echo "  RTSP: rtsp://${ADDRESS}:8554/rpi_cam（用户名和密码同相应用户）"
if [ "$HOMEKIT_ENABLED" = true ]; then
  if [ -t 1 ]; then
    echo "  HomeKit 配对码: ${pin:0:3}-${pin:3:2}-${pin:5}"
  else
    echo "  HomeKit 配对码见 ${PIN_FILE}"
  fi
fi
