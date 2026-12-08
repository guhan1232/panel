#!/bin/bash
# iRedMail：完整邮件服务器套件（Postfix/Dovecot/MariaDB/NGINX/iRedAdmin/Roundcube/Fail2ban，可选 SOGo）。
# 安装前强制环境检测（发行版/内存/磁盘/FQDN 主机名/已有冲突组件/端口占用），任一不满足即提示
# 先准备对应环境、绝不带病安装；tarball 走加速镜像优先 + 官方直链兜底并按固定 SHA256 强校验；
# 安装期间软件包走官方镜像站 + 清华 pip 镜像。幂等（已安装跳过，iRedMail 不支持重复安装）。
set -euo pipefail
umask 077

IREDMAIL_VERSION='1.8.11'
IREDMAIL_SHA256='2e98a8597205c9cbf7c7176f23acb871990b20373d832f7dbd7b5cbb1d6b11db'
IREDMAIL_DL_MIRRORS='https://ghfast.top/ https://ghproxy.net/ https://mirror.ghproxy.com/ https://gh.llkk.cc/'
# 安装期间 iRedMail 自身软件包镜像（官方下载站，国内可达）与 pip 镜像。
IREDMAIL_PKG_MIRROR='https://dl.iredmail.org'
PIP_MIRROR='https://pypi.tuna.tsinghua.edu.cn/simple'
IREDMAIL_PORTS='25 110 143 465 587 993 995 80 443'
SUPPORT_LIST='Debian 12/13、Ubuntu 22.04/24.04/26.04、CentOS Stream/Rocky/Alma/RHEL 9/10'

ired_fail() { printf '错误: %s\n' "$*" >&2; return 1; }

ired_rand() { python3 -c 'import secrets; print(secrets.token_urlsafe(24))'; }

# ---- 环境检测：不满足一律明确提示先准备对应环境 ----

ired_check_distro() {
  [[ -r /etc/os-release ]] || { ired_fail "无法读取 /etc/os-release，无法识别系统。iRedMail $IREDMAIL_VERSION 仅支持: $SUPPORT_LIST"; return 1; }
  local id='' ver='' major='' ok=''
  id=$(. /etc/os-release && printf '%s' "${ID:-}")
  ver=$(. /etc/os-release && printf '%s' "${VERSION_ID:-}")
  major=${ver%%.*}
  case $id in
    debian) if [[ $ver == 12 || $ver == 13 ]]; then ok=1; fi ;;
    ubuntu) if [[ $ver == '22.04' || $ver == '24.04' || $ver == '26.04' ]]; then ok=1; fi ;;
    rocky|almalinux|centos|rhel) if [[ $major == 9 || $major == 10 ]]; then ok=1; fi ;;
  esac
  [[ -n $ok ]] || { ired_fail "当前系统 $id $ver 不受 iRedMail $IREDMAIL_VERSION 支持。仅支持: $SUPPORT_LIST。请先更换/准备受支持的系统环境（全新服务器）后再安装本应用"; return 1; }
}

ired_check_hostname() {
  local hn
  hn=$(hostname -f 2>/dev/null) || hn=$(hostname 2>/dev/null) || hn=''
  if [[ $hn != *.* || $hn == localhost* ]]; then
    ired_fail "主机名不是 FQDN（当前: ${hn:-空}）。iRedMail 强制要求 FQDN 主机名，请先在服务器上执行: hostnamectl set-hostname mail.$MAIL_DOMAIN ，并在 /etc/hosts 添加一行「服务器公网IP mail.$MAIL_DOMAIN mail」后重新安装"
    return 1
  fi
  [[ $hn != "$MAIL_DOMAIN" ]] || { ired_fail "主机名（$hn）不能与首个邮件域名相同，请先按上述方式把主机名改为 mail.$MAIL_DOMAIN 一类的 FQDN 再安装"; return 1; }
}

ired_check_conflicts() {
  local found='' p
  if command -v dpkg-query >/dev/null; then
    for p in nginx apache2 mysql-server mariadb-server postgresql slapd postfix dovecot-core amavisd-new clamav-daemon; do
      if dpkg-query -W -f='${Status}' "$p" 2>/dev/null | grep -qx 'install ok installed'; then found="$found $p"; fi
    done
  elif command -v rpm >/dev/null; then
    for p in nginx httpd mariadb-server mysql-server postgresql-server openldap-servers postfix dovecot amavisd-new clamav-server; do
      if rpm -q "$p" >/dev/null 2>&1; then found="$found $p"; fi
    done
  fi
  [[ -z $found ]] || { ired_fail "检测到已安装的邮件/Web/数据库相关组件:$found 。iRedMail 要求部署在全新干净服务器（会重写 Nginx/数据库/邮件组件配置）。请先在终端卸载上述组件，或更换一台全新服务器后再安装"; return 1; }
}

ired_check_ports() {
  command -v ss >/dev/null || return 0
  local p busy=''
  for p in $IREDMAIL_PORTS; do
    if ss -tlnH "sport = :$p" 2>/dev/null | grep -q .; then busy="$busy $p"; fi
  done
  [[ -z $busy ]] || { ired_fail "以下端口已被监听:$busy 。iRedMail 需要这些端口全部空闲:$IREDMAIL_PORTS 。请先停止/卸载占用进程（已有邮件服务、Web 服务、Docker 端口转发等）后再安装"; return 1; }
}

ired_check_resources() {
  local mem swap disk total
  mem=$(awk '/^MemTotal:/ {printf "%d", $2/1024}' /proc/meminfo)
  swap=$(awk 'NR>1 && NF {s+=$3} END {printf "%d", s/1024}' /proc/swaps)
  disk=$(df -Pm / | awk 'NR==2 {print $4}')
  total=$((mem + swap))
  if (( total < 2000 )); then
    ired_fail "内存不足：iRedMail 全家桶（含 MariaDB/Amavisd/ClamAV）至少需要 2GB 内存（当前内存 ${mem}MB + swap ${swap}MB）。请先升级服务器内存或添加不少于 2GB 的 swap 后再安装"
    return 1
  fi
  if [[ $WEBMAIL == sogo ]] && (( total < 3000 )); then
    ired_fail "选择 SOGo 组件需要至少 3GB 内存（当前合计 ${total}MB）。请先升级内存/swap，或改用 Roundcube（轻量推荐）"
    return 1
  fi
  if (( disk < 10000 )); then
    ired_fail "磁盘空间不足：根分区可用 ${disk}MB，iRedMail 建议 ≥10GB（软件包 + 数据库 + 邮件存储随用量增长）。请先清理或扩容磁盘后再安装"
    return 1
  fi
}

ired_check_tools() {
  local t
  for t in curl tar bzip2 python3 flock systemctl sha256sum; do
    command -v "$t" >/dev/null || { ired_fail "缺少工具 $t。请先安装对应环境（Debian/Ubuntu: apt-get update && apt-get install -y $t；RHEL 系: dnf install -y $t）后再安装本应用"; return 1; }
  done
}

# ---- 安装 ----

ired_init() {
  [[ $(id -u) == 0 ]] || { ired_fail '需要 root（面板安装任务以 root 执行）'; return 1; }
  BASE=/opt/hanyuxin-iredmail
  MARK=/var/lib/hanyuxin-iredmail.installed
  INSTALL_LOG=/var/log/hanyuxin-iredmail-install.log
  exec 9>/run/lock/hanyuxin-iredmail.lock
  flock -n 9 || { ired_fail '其他 iRedMail 任务正在执行'; return 1; }
  WORK=$(mktemp -d /tmp/hanyuxin-iredmail.XXXXXX)
  trap 'rm -rf -- "$WORK"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
}

ired_download() {
  local prefix url ok=''
  local url_path="https://github.com/iredmail/iRedMail/archive/refs/tags/$IREDMAIL_VERSION.tar.gz"
  for prefix in $IREDMAIL_DL_MIRRORS ''; do
    url="${prefix}${url_path}"
    echo "==> 尝试下载: $url"
    if curl --proto '=https' --proto-redir '=https' -fsSL --retry 2 --connect-timeout 20 --max-time 300 \
        --max-filesize 67108864 -o "$WORK/iredmail.tar.gz" "$url" 2>/dev/null; then
      if python3 - "$WORK/iredmail.tar.gz" "$IREDMAIL_SHA256" <<'PY'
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
    rm -f -- "$WORK/iredmail.tar.gz"
  done
  [[ -n $ok ]] || { ired_fail '全部下载来源失败（镜像与官方直连均不可达或校验不通过）'; return 1; }
}

ired_prepare() {
  SRC="$BASE/iRedMail-$IREDMAIL_VERSION"
  [[ ! -L $BASE ]] || { ired_fail "$BASE 不得为软链接"; return 1; }
  mkdir -p -- "$BASE"
  [[ ! -e $SRC ]] || rm -rf -- "$SRC"
  tar -xzf "$WORK/iredmail.tar.gz" -C "$BASE"
  [[ -f $SRC/iRedMail.sh ]] || { ired_fail '解包后未找到 iRedMail.sh，tarball 内容异常'; return 1; }
}

# 生成与官方交互安装器等价的完整 config（缺变量会触发交互在无人值守下挂死），
# 文件 0400 仅 root 可读；结尾 #EOF 为官方安装器识别必需标记。
ired_write_config() {
  local cfg="$SRC/config"
  local p_bind p_admin_tok p_mlmmj p_netdata p_mysql p_amavis p_iredadmin p_rcm p_sogo p_sieve p_iredapd p_f2b
  p_bind=$(ired_rand)
  p_admin_tok=$(ired_rand)
  p_mlmmj=$(ired_rand)
  p_netdata=$(ired_rand)
  p_mysql=$(ired_rand)
  p_amavis=$(ired_rand)
  p_iredadmin=$(ired_rand)
  p_rcm=$(ired_rand)
  p_sogo=$(ired_rand)
  p_sieve=$(ired_rand)
  p_iredapd=$(ired_rand)
  p_f2b=$(ired_rand)
  cat > "$cfg" <<EOF
export STORAGE_BASE_DIR='/var/vmail'
export WEB_SERVER='NGINX'
export BACKEND_ORIG='MARIADB'
export BACKEND='MYSQL'
export VMAIL_DB_BIND_PASSWD='$p_bind'
export VMAIL_DB_ADMIN_PASSWD='$p_admin_tok'
export MLMMJADMIN_API_AUTH_TOKEN='$p_mlmmj'
export NETDATA_DB_PASSWD='$p_netdata'
export MYSQL_ROOT_PASSWD='$p_mysql'
export FIRST_DOMAIN='$MAIL_DOMAIN'
export DOMAIN_ADMIN_PASSWD_PLAIN='$ADMIN_PASS'
export USE_IREDADMIN='YES'
export USE_ROUNDCUBE='YES'
EOF
  if [[ $WEBMAIL == sogo ]]; then
    echo "export USE_SOGO='YES'" >> "$cfg"
  fi
  cat >> "$cfg" <<EOF
export USE_FAIL2BAN='YES'
export AMAVISD_DB_PASSWD='$p_amavis'
export IREDADMIN_DB_PASSWD='$p_iredadmin'
export RCM_DB_PASSWD='$p_rcm'
export SOGO_DB_PASSWD='$p_sogo'
export SOGO_SIEVE_MASTER_PASSWD='$p_sieve'
export IREDAPD_DB_PASSWD='$p_iredapd'
export FAIL2BAN_DB_PASSWD='$p_f2b'
export IREDMAIL_MIRROR='$IREDMAIL_PKG_MIRROR'
export PIP_MIRROR_SITE='$PIP_MIRROR'
#EOF
EOF
  chown root:root "$cfg"
  chmod 0400 "$cfg"
}

ired_run() {
  : > "$INSTALL_LOG" && chmod 0600 "$INSTALL_LOG"
  echo "==> 开始 iRedMail 自动安装（通常 10-30 分钟，取决于网络；日志: $INSTALL_LOG）"
  local rc=0
  (
    cd "$SRC"
    AUTO_USE_EXISTING_CONFIG_FILE=y \
    AUTO_INSTALL_WITHOUT_CONFIRM=y \
    AUTO_CLEANUP_REMOVE_SENDMAIL=y \
    AUTO_CLEANUP_REPLACE_FIREWALL_RULES=n \
    AUTO_CLEANUP_RESTART_FIREWALL=n \
    AUTO_CLEANUP_REPLACE_MYSQL_CONFIG=y \
    bash iRedMail.sh
  ) >> "$INSTALL_LOG" 2>&1 || rc=$?
  echo '==> iRedMail 安装器输出（尾部）:'
  tail -30 "$INSTALL_LOG" >&2 || true
  [[ $rc == 0 ]] || { ired_fail "iRedMail 安装器失败（退出码 $rc）。完整日志: $INSTALL_LOG（注意: 不重写防火墙规则，已保证面板端口不被改动）"; return 1; }
}

ired_open_firewall() {
  local p
  if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q '^Status: active'; then
    for p in $IREDMAIL_PORTS; do ufw allow "$p/tcp" >/dev/null 2>&1 || true; done
    echo '==> 已在 ufw 放行邮件与 Web 端口'
  elif command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
    for p in $IREDMAIL_PORTS; do
      firewall-cmd --permanent --add-port="$p/tcp" >/dev/null 2>&1 || true
      firewall-cmd --add-port="$p/tcp" >/dev/null 2>&1 || true
    done
    firewall-cmd --reload >/dev/null 2>&1 || true
    echo '==> 已在 firewalld 放行邮件与 Web 端口'
  else
    echo '==> 未检测到生效的 ufw/firewalld，跳过本机放行；云服务器请自行在安全组放行: 25/110/143/465/587/993/995/80/443'
  fi
}

ired_verify_service() {
  local svc
  for svc in postfix dovecot nginx; do
    systemctl is-active --quiet "$svc" || return 1
  done
  systemctl is-active --quiet mariadb || systemctl is-active --quiet mysql || return 1
  if [[ $WEBMAIL == sogo ]]; then
    curl --noproxy '*' -k -fsS --max-time 10 -o /dev/null https://127.0.0.1/SOGo/ || return 1
  else
    curl --noproxy '*' -k -fsS --max-time 10 -o /dev/null https://127.0.0.1/mail/ || return 1
  fi
  curl --noproxy '*' -k -fsS --max-time 10 -o /dev/null https://127.0.0.1/iredadmin/ || return 1
}

# 凭据仅走面板受限登录信息通道（权限/属主校验同既有脚本），不回显到日志。
ired_write_info() {
  local user="postmaster@$MAIL_DOMAIN"
  if [[ -n ${PANEL_INFO_FILE:-} && -f $PANEL_INFO_FILE && ! -L $PANEL_INFO_FILE ]]; then
    if python3 - "$PANEL_INFO_FILE" "$user" "$ADMIN_PASS" <<'PY'
import json, os, stat, sys
dst, user, password = sys.argv[1:]
try:
    s = os.lstat(dst)
    assert stat.S_ISREG(s.st_mode) and s.st_uid == os.getuid() and s.st_mode & 0o077 == 0
    parent = os.stat(os.path.dirname(os.path.abspath(dst)))
    assert parent.st_uid == os.getuid() and parent.st_mode & 0o077 == 0
    with open(dst, 'w') as f:
        json.dump({'URL': 'https://127.0.0.1/iredadmin/', 'USER': user,
                   'PASS': password, 'PORTS': '25,110,143,465,587,993,995,80,443'}, f, ensure_ascii=False)
except Exception:
    sys.exit('凭据通道校验失败')
PY
    then
      echo '==> 管理员凭据已写入面板「登录信息」'
    else
      echo '==> 警告: 登录信息通道写入失败；管理员密码请用 root 查看下方 config 文件' >&2
    fi
  else
    echo "==> 管理员密码请用 root 查看: $SRC/config（DOMAIN_ADMIN_PASSWD_PLAIN）与 $SRC/iRedMail.tips"
  fi
}

ired_main() {
  local raw_domain="{{mail_domain}}" raw_pass="{{admin_pass}}" raw_webmail="{{webmail}}"
  case "$raw_domain" in
    ''|'{{'*) echo '错误: 请填写参数 mail_domain（或清单 params 漏声明）'; exit 1 ;;
  esac
  case "$raw_webmail" in
    ''|'{{'*) echo '错误: 请填写参数 webmail（或清单 params 漏声明）'; exit 1 ;;
  esac
  MAIL_DOMAIN=${PANEL_PARAM_MAIL_DOMAIN:-}
  ADMIN_PASS=${PANEL_PARAM_ADMIN_PASS:-}
  WEBMAIL=${PANEL_PARAM_WEBMAIL:-roundcube}
  [[ $MAIL_DOMAIN =~ ^[a-z0-9][a-z0-9.-]*[a-z0-9]$ && $MAIL_DOMAIN == *.* && ${#MAIL_DOMAIN} -le 253 ]] || { ired_fail 'mail_domain 必须为合法小写域名（如 example.com，且不能与主机名相同）'; return 1; }
  if [[ -n $ADMIN_PASS ]]; then
    printf '%s' "$ADMIN_PASS" | LC_ALL=C grep -qE '^[A-Za-z0-9_.@+*-]{8,64}$' || { ired_fail 'admin_pass 仅允许字母/数字/_.@+*- 字符，长度 8-64'; return 1; }
  fi
  [[ $WEBMAIL == roundcube || $WEBMAIL == sogo ]] || { ired_fail 'webmail 仅支持 roundcube/sogo'; return 1; }
  ired_check_tools
  if [[ -z $ADMIN_PASS ]]; then
    ADMIN_PASS=$(ired_rand)
  fi
  ired_init
  echo "==> 实例: ${PANEL_APP_NAME:-unknown} | 版本 $IREDMAIL_VERSION | 邮件域名 $MAIL_DOMAIN | Webmail $WEBMAIL"
  if [[ -f $MARK ]]; then
    echo '==> iRedMail 已安装过，跳过（iRedMail 不支持重复安装；如需重装请先按官方文档清理或重置服务器）'
    return 0
  fi
  echo '==> 环境检测（发行版 / FQDN 主机名 / 已有冲突组件 / 端口 / 内存磁盘）'
  ired_check_distro
  ired_check_hostname
  ired_check_conflicts
  ired_check_ports
  ired_check_resources
  echo '==> 环境检测全部通过'
  ired_download
  echo "==> 解包安装器到 $BASE"
  ired_prepare
  ired_write_config
  ired_run
  ired_verify_service || { ired_fail '邮件服务或 Web 入口验证失败，不能确认安装完成；完整日志: /var/log/hanyuxin-iredmail-install.log'; return 1; }
  ired_open_firewall
  ired_write_info
  printf 'version=%s domain=%s\n' "$IREDMAIL_VERSION" "$MAIL_DOMAIN" > "$MARK"
  echo '==> 完成: iRedMail 已安装并验证'
  if [[ $WEBMAIL == sogo ]]; then
    echo "==> 管理后台: https://<服务器IP>/iredadmin/（账号 postmaster@$MAIL_DOMAIN）；Webmail: https://<服务器IP>/SOGo/"
  else
    echo "==> 管理后台: https://<服务器IP>/iredadmin/（账号 postmaster@$MAIL_DOMAIN）；Webmail: https://<服务器IP>/mail/"
  fi
  echo "==> 后续: 请为 $MAIL_DOMAIN 配置 DNS 记录（A/MX/SPF/DKIM；DKIM 公钥见 /var/lib/dkim/$MAIL_DOMAIN.pem 或管理后台）"
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then ired_main "$@"; fi