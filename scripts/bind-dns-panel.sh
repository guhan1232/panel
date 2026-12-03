#!/bin/bash
# Installation is intentionally blocked until an independently reviewed immutable
# installer revision and its actual SHA256 are entered here. Never pin a live branch.
set -euo pipefail
umask 077
BIND_INSTALLER_URL=''
BIND_INSTALLER_SHA256=''

bind_fail() { printf '错误: %s\n' "$*" >&2; return 1; }
bind_check_pin() {
  [[ $BIND_INSTALLER_URL =~ ^https://cnb.cool/hanyuxin/dns-hanyuxin-BIND/-/git/raw/[a-f0-9]{40}/install-nodejs.sh$ && $BIND_INSTALLER_SHA256 =~ ^[a-f0-9]{64}$ ]] || {
    bind_fail '尚无经独立审核的安装器固定提交和 SHA256；已禁止下载/执行可变上游。'; return 1
  }
}
bind_fetch() {
  bind_check_pin || return 1
  curl --proto '=https' --proto-redir '=https' -fsSL --retry 2 --connect-timeout 20 --max-time 120 --max-filesize 4194304 -o "$WORK/installer.sh" "$BIND_INSTALLER_URL" || return 1
  python3 - "$WORK/installer.sh" "$BIND_INSTALLER_SHA256" <<'PY'
import hashlib, sys
with open(sys.argv[1], 'rb') as f:
    if hashlib.file_digest(f, 'sha256').hexdigest() != sys.argv[2]:
        sys.exit('安装器 SHA256 不匹配，拒绝执行')
PY
}
bind_credentials() {
  # No sed parsing, stdout markers, command-line passwords or guessed credentials.
  # Reinstall uses only the actual bootstrap file, not the requested new password.
  python3 - "$BOOTSTRAP" "$PANEL_INFO_FILE" "$PORT" <<'PY'
import json, os, stat, sys
from pathlib import Path
src, dst, port = sys.argv[1:]
try:
    for file in (src, dst):
        s = os.lstat(file)
        assert stat.S_ISREG(s.st_mode) and s.st_uid == os.getuid()
        assert s.st_mode & 0o077 == 0
    parent = os.stat(Path(dst).parent)
    assert parent.st_uid == os.getuid() and parent.st_mode & 0o077 == 0
    with open(src) as f: data = json.load(f)
    user, password = data['username'], data['password']
    assert isinstance(user, str) and user and isinstance(password, str) and password
    with open(dst, 'w') as f:
        json.dump({'URL': 'http://127.0.0.1:' + port, 'USER': user,
                   'PASS': password, 'PORTS': port}, f, ensure_ascii=False)
except Exception:
    sys.exit('无法安全读取实际凭据；未输出任何密码')
PY
}
bind_verify_service() {
  systemctl is-active --quiet bind-panel || return 1
  # A successful installer is not sufficient; verify the local HTTP service too.
  curl --noproxy '*' -fsS --max-time 10 -o /dev/null "http://127.0.0.1:$PORT/" || return 1
}
bind_main() {
  PORT=${PANEL_PARAM_PORT:-16723}
  [[ $PORT =~ ^[1-9][0-9]{0,4}$ && $PORT -le 65535 ]] || { bind_fail 'port 必须为 1-65535'; return 1; }
  bind_check_pin || return 1
  [[ $(id -u) == 0 ]] || { bind_fail '需要 root'; return 1; }
  for tool in python3 flock curl systemctl; do
    command -v "$tool" >/dev/null || { bind_fail "缺少 $tool"; return 1; }
  done
  [[ -n ${PANEL_INFO_FILE:-} && -f $PANEL_INFO_FILE && ! -L $PANEL_INFO_FILE ]] || { bind_fail '需要面板提供受限 JSON 凭据通道'; return 1; }
  exec 9>/run/lock/hanyuxin-bind-panel.lock
  flock -n 9 || { bind_fail '其他 BIND 任务正在执行'; return 1; }
  WORK=$(mktemp -d /tmp/hanyuxin-bind.XXXXXX)
  trap 'rm -rf -- "$WORK"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  bind_fetch
  PANEL_ADMIN_PASSWORD=${PANEL_PARAM_ADMIN_PASS:-}
  if [[ -z $PANEL_ADMIN_PASSWORD ]]; then
    PANEL_ADMIN_PASSWORD=$(python3 -c 'import secrets; print(secrets.token_urlsafe(24))')
  fi
  export PANEL_ADMIN_PASSWORD
  # Suppress third-party installer output entirely: its logging has not been
  # proven secret-free, including errors. No raw installer log is persisted.
  if ! PANEL_PORT="$PORT" PANEL_ADMIN_USERNAME=hanyuxin NGINX_MAINLINE=0 \
      npm_config_registry=https://registry.npmmirror.com bash "$WORK/installer.sh" >/dev/null 2>&1; then
    unset PANEL_ADMIN_PASSWORD
    bind_fail '固定版本安装器执行失败（为保护凭据，未保存其输出）'; return 1
  fi
  unset PANEL_ADMIN_PASSWORD
  bind_verify_service || { bind_fail '服务或本机 HTTP 验证失败，不能确认安装完成'; return 1; }
  BOOTSTRAP=/opt/bind-panel/instance/bootstrap-admin.json
  bind_credentials
  printf '完成: bind-panel 服务和 HTTP 已验证；凭据仅传入受限登录信息通道。\n'
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then bind_main "$@"; fi
