#!/bin/bash
# PMail：轻量个人邮件服务器（Go 单二进制，装后 Web 引导配置域名与管理员）。
# 下载走加速镜像优先、官方 GitHub 直链兜底，全部来源按固定 SHA256 强校验；幂等可重复执行。
set -euo pipefail
umask 077

PMAIL_VERSION='v2.9.10'
PMAIL_SHA256_AMD64='a2f49b25277cc7464cbede02b5625984b71d97a98a749493a48c7dc052ee0aee'
PMAIL_SHA256_ARM64='b5e6e1347e944b1321c9f619a8a150dd2bd5649c11e8edc78c705a3042846964'
# 下载源：加速镜像在前（国内可达性优先），官方直链兜底；镜像前缀拼在完整 GitHub URL 前。
PMAIL_DL_MIRRORS='https://ghfast.top/ https://ghproxy.net/ https://mirror.ghproxy.com/ https://gh.llkk.cc/'
PMAIL_PORTS='25 80 110 443 465 587 993 995'

pmail_fail() { printf '错误: %s\n' "$*" >&2; return 1; }

pmail_arch() {
  case $(uname -m) in
    x86_64|amd64) printf amd64 ;;
    aarch64|arm64) printf arm64 ;;
    *) pmail_fail '不支持的 CPU 架构（仅支持 x86_64/aarch64）'; return 1 ;;
  esac
}

pmail_init() {
  [[ $(id -u) == 0 ]] || { pmail_fail '需要 root（面板安装任务以 root 执行）'; return 1; }
  for tool in python3 curl flock systemctl; do
    command -v "$tool" >/dev/null || { pmail_fail "缺少工具 $tool（请预先安装）"; return 1; }
  done
  ROOT=/opt/pmail
  MARK=/var/lib/hanyuxin-pmail.installed
  exec 9>/run/lock/hanyuxin-pmail.lock
  flock -n 9 || { pmail_fail '其他 PMail 安装任务正在执行'; return 1; }
  WORK=$(mktemp -d /tmp/hanyuxin-pmail.XXXXXX)
  trap 'rm -rf -- "$WORK"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
}

pmail_check_ports() {
  command -v ss >/dev/null || return 0
  local p
  for p in 25 "$WEB_PORT"; do
    if ss -tlnH "sport = :$p" 2>/dev/null | grep -q .; then
      pmail_fail "端口 $p 已被其他进程监听（如已有邮件服务）。请先停用/卸载占用进程后再安装 PMail"; return 1
    fi
  done
}

pmail_open_firewall() {
  local ports="$PMAIL_PORTS" p
  case " $ports " in *" $WEB_PORT "*) ;; *) ports="$ports $WEB_PORT" ;; esac
  if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q '^Status: active'; then
    for p in $ports; do ufw allow "$p/tcp" >/dev/null 2>&1 || true; done
    echo '==> 已在 ufw 放行邮件与 Web 端口'
  elif command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
    for p in $ports; do
      firewall-cmd --permanent --add-port="$p/tcp" >/dev/null 2>&1 || true
      firewall-cmd --add-port="$p/tcp" >/dev/null 2>&1 || true
    done
    firewall-cmd --reload >/dev/null 2>&1 || true
    echo '==> 已在 firewalld 放行邮件与 Web 端口'
  else
    echo '==> 未检测到生效的 ufw/firewalld，跳过本机放行；云服务器请自行在安全组放行: 25/80/110/443/465/587/993/995'
  fi
}

pmail_download() {
  local sha prefix url ok=''
  case $ARCH in
    amd64) sha=$PMAIL_SHA256_AMD64 ;;
    arm64) sha=$PMAIL_SHA256_ARM64 ;;
  esac
  local url_path="https://github.com/Jinnrry/PMail/releases/download/$PMAIL_VERSION/linux_${ARCH}.zip"
  for prefix in $PMAIL_DL_MIRRORS ''; do
    url="${prefix}${url_path}"
    echo "==> 尝试下载: $url"
    if curl --proto '=https' --proto-redir '=https' -fsSL --retry 2 --connect-timeout 20 --max-time 300 \
        --max-filesize 536870912 -o "$WORK/pmail-linux.zip" "$url" 2>/dev/null; then
      if python3 - "$WORK/pmail-linux.zip" "$sha" <<'PY'
import hashlib, sys
with open(sys.argv[1], 'rb') as f:
    sys.exit(0 if hashlib.file_digest(f, 'sha256').hexdigest() == sys.argv[2].lower() else 1)
PY
      then
        ok=1
        break
      fi
      echo '  来源 SHA256 校验不匹配，丢弃并尝试下一来源'
    else
      echo '  来源下载失败，尝试下一来源'
    fi
    rm -f -- "$WORK/pmail-linux.zip"
  done
  [[ -n $ok ]] || { pmail_fail '全部下载来源失败（镜像与官方直连均不可达或校验不通过）'; return 1; }
}

# 仅解出主二进制（zip 内插件为独立进程，按需另装），按名字直读无解包路径问题。
pmail_extract() {
  python3 - "$WORK/pmail-linux.zip" "$WORK/pmail" "pmail_linux_$ARCH" <<'PY'
import sys, zipfile
src, dst, member = sys.argv[1:]
with zipfile.ZipFile(src) as zf:
    info = zf.getinfo(member)
    assert info.file_size < 64 * 1024 * 1024
    with zf.open(member) as s, open(dst, 'xb') as d:
        for chunk in iter(lambda: s.read(1024 * 1024), b''):
            d.write(chunk)
PY
}

pmail_verify_service() {
  systemctl is-active --quiet pmail || return 1
  curl --noproxy '*' -fsS --max-time 10 -o /dev/null "http://127.0.0.1:$WEB_PORT/" || return 1
}

pmail_main() {
  local raw_port="{{web_port}}"
  case "$raw_port" in
    ''|'{{'*) echo '错误: 请填写参数 web_port（或清单 params 漏声明）'; exit 1 ;;
  esac
  WEB_PORT=${PANEL_PARAM_WEB_PORT:-80}
  [[ $WEB_PORT =~ ^[1-9][0-9]{0,4}$ && $WEB_PORT -le 65535 ]] || { pmail_fail 'web_port 必须为 1-65535 的整数'; return 1; }
  pmail_init
  ARCH=$(pmail_arch)
  echo "==> 实例: ${PANEL_APP_NAME:-unknown} | 版本 $PMAIL_VERSION | 架构 $ARCH | Web 引导端口 $WEB_PORT"
  if [[ -f $MARK && -x $ROOT/pmail ]]; then
    echo '==> PMail 已安装过，跳过安装（如需更换版本请先卸载本应用再重装）'
    systemctl is-active --quiet pmail || systemctl start pmail >/dev/null 2>&1 || true
    pmail_verify_service || { pmail_fail 'PMail 已安装但服务未就绪，请查看面板脚本日志排查'; return 1; }
    echo "==> 完成: PMail 服务运行中，访问 http://<服务器IP>:$WEB_PORT 进入管理"
    return 0
  fi
  pmail_check_ports
  pmail_download
  echo '==> 解包并校验主程序'
  pmail_extract
  chmod 0755 -- "$WORK/pmail"
  echo "==> 安装到 $ROOT 并注册 systemd 服务（pmail）"
  [[ ! -L $ROOT ]] || { pmail_fail "$ROOT 不得为软链接"; return 1; }
  mkdir -p -- "$ROOT"
  install -m 0755 -- "$WORK/pmail" "$ROOT/pmail"
  cat > /etc/systemd/system/pmail.service <<EOF
[Unit]
Description=PMail Mail Server
After=network.target

[Service]
Type=simple
WorkingDirectory=$ROOT
ExecStart=$ROOT/pmail -p $WEB_PORT
Restart=on-failure
RestartSec=5
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
EOF
  chmod 0644 /etc/systemd/system/pmail.service
  systemctl daemon-reload
  systemctl enable --now pmail >/dev/null 2>&1 || systemctl restart pmail >/dev/null 2>&1 || true
  pmail_open_firewall
  echo '==> 验证服务（等待监听）'
  local i
  for i in $(seq 1 15); do
    pmail_verify_service && break
    sleep 2
  done
  pmail_verify_service || { pmail_fail '服务或本机 HTTP 验证失败；排查: systemctl status pmail 与面板脚本日志'; return 1; }
  printf 'version=%s\n' "$PMAIL_VERSION" > "$MARK"
  echo "==> 完成: PMail 已安装并启动；请用浏览器访问 http://<服务器IP>:$WEB_PORT 完成引导配置（域名与管理员账号在引导页设置）"
  echo '==> 提示: DKIM/SPF 等 DNS 记录在引导完成后按 PMail 页面提示配置；邮件端口 25/80/110/443/465/587/993/995 需在云安全组放行'
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then pmail_main "$@"; fi