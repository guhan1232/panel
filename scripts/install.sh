#!/bin/bash
# 云枢面板一键安装/升级脚本（仓库直连，安装即 HTTPS）
#
# 用法：
#   1) 全新安装（自动下载最新二进制，默认内置中间 CA 签发 HTTPS 证书）：
#      curl -fsSL https://cnb.cool/hanyuxin/panel/-/git/raw/main/scripts/install.sh | bash
#   2) 带中间 CA（叶子证书有效期跟随 CA，多久是多久）：
#      bash install.sh --ca-cert /path/ca.crt --ca-key /path/ca.key
#   3) 升级已安装面板（自动备份旧二进制，保留全部配置与数据）：
#      bash install.sh --upgrade
#   4) 本地二进制（老用法保留）：
#      bash install.sh --bin /path/clupanel
#
# 可选参数：
#   --listen :27958   监听地址（默认 :27958；已有配置则尊重现状）
#   --no-firewall     跳过防火墙端口自动放行
#   --force           非升级模式下忽略「已安装」检查强制重装
#
# 说明：默认由面板首次启动自动签发 HTTPS 证书（内置面板 ML-DSA-65 CA 需系统 OpenSSL 3.5+；
# 老 OpenSSL 系统面板会自动降级本地自签，面板/FRP 两条 CA 链不混用）。也可用 --ca-cert/--ca-key 指定自定义经典 CA。
set -euo pipefail

REPO="https://cnb.cool/hanyuxin/panel"
INSTALL_DIR=/opt/clupanel
SERVICE=clupanel
BIN_ARG="" ; CA_CERT_ARG="" ; CA_KEY_ARG="" ; LISTEN_ARG=""
UPGRADE=0 ; NO_FIREWALL=0 ; FORCE=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --bin)        BIN_ARG="$2"; shift 2 ;;
    --ca-cert)    CA_CERT_ARG="$2"; shift 2 ;;
    --ca-key)     CA_KEY_ARG="$2"; shift 2 ;;
    --listen)     LISTEN_ARG="$2"; shift 2 ;;
    --upgrade)    UPGRADE=1; shift ;;
    --no-firewall) NO_FIREWALL=1; shift ;;
    --force)      FORCE=1; shift ;;
    *) echo "未知参数: $1" >&2; exit 1 ;;
  esac
done

log() { echo -e "\033[36m==> \033[0m$*"; }
ok()  { echo -e "\033[32m ✓  \033[0m$*"; }
die() { echo -e "\033[31m安装失败: \033[0m$*" >&2; exit 1; }

[[ -n "$CA_CERT_ARG" && -z "$CA_KEY_ARG" ]] && die "--ca-cert 与 --ca-key 必须同时提供"
[[ -z "$CA_CERT_ARG" && -n "$CA_KEY_ARG" ]] && die "--ca-cert 与 --ca-key 必须同时提供"

[[ "$(uname -s)" == "Linux" ]] || die "面板仅支持 Linux"
[[ $EUID -eq 0 ]] || die "请使用 root 运行"

# ---- 0. 旧品牌安装自动迁移（hanyuxin -> clupanel）----
# 检测旧安装目录 /opt/hanyuxin：停旧服务 → 数据整体搬迁到新目录 → 旧二进制改名 →
# 清理旧 systemd/journald 配置 → 旧目录改名保留为 .migrated-<时间戳> 兜底回滚。
# 迁移后继续走常规安装/升级流程（新目录已有旧版二进制，--upgrade 语义不受影响）。
OLD_DIR=/opt/hanyuxin
OLD_SERVICE=hanyuxin
MIGRATED=0
if [[ -d "$OLD_DIR" && ! -f "$INSTALL_DIR/config.yaml" ]]; then
  log "检测到旧版安装 $OLD_DIR，自动迁移到 $INSTALL_DIR"
  systemctl stop "$OLD_SERVICE" 2>/dev/null || true
  mkdir -p "$INSTALL_DIR"
  cp -a "$OLD_DIR/." "$INSTALL_DIR/" || die "迁移旧数据失败（$OLD_DIR -> $INSTALL_DIR）"
  if [[ -f "$INSTALL_DIR/hanyuxin" ]]; then
    mv -f "$INSTALL_DIR/hanyuxin" "$INSTALL_DIR/clupanel"
    chmod +x "$INSTALL_DIR/clupanel"
  fi
  systemctl disable --now "$OLD_SERVICE" 2>/dev/null || true
  rm -f "/etc/systemd/system/${OLD_SERVICE}.service"
  rm -f "/etc/systemd/journald.conf.d/90-${OLD_SERVICE}.conf"
  systemctl daemon-reload 2>/dev/null || true
  mv "$OLD_DIR" "${OLD_DIR}.migrated-$(date +%Y%m%d%H%M%S)" 2>/dev/null || true
  MIGRATED=1
  log "迁移完成，旧目录保留为 ${OLD_DIR}.migrated-*（确认运行正常后可手动删除）"
fi

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64) ARTIFACT="clupanel-linux-amd64" ;;
  aarch64) ARTIFACT="clupanel-linux-arm64" ;;
  *) die "暂不支持架构: $ARCH" ;;
esac

# 依赖预检：默认模式证书由面板自身签发（纯 Go 兜底），脚本仅需 curl；
# python3/openssl 仅 --ca-cert/--ca-key 自定义 CA 模式需要，进入该分支时再检查
command -v curl >/dev/null || die "需要 curl"

# 升级语义：已安装且未显式 --upgrade 时提示用 --upgrade（--force 覆盖此检查；
# 刚完成旧品牌迁移时跳过提示，让一次脚本调用完成迁移+安装新版）
if [[ "$MIGRATED" == "0" && -x "$INSTALL_DIR/clupanel" && "$UPGRADE" == "0" && "$FORCE" == "0" && -z "$BIN_ARG" ]]; then
  echo -e "\033[33m检测到已安装 $INSTALL_DIR/clupanel。\033[0m"
  echo "  升级版本请使用: bash $0 --upgrade"
  echo "  强制重装请使用: bash $0 --force"
  exit 1
fi

# ---- 1. 获取二进制 ----
mkdir -p "$INSTALL_DIR"
if [[ -n "$BIN_ARG" ]]; then
  log "使用本地二进制: $BIN_ARG"
  cp -f "$BIN_ARG" "$INSTALL_DIR/clupanel.tmp"
else
  log "从仓库获取面板二进制（$ARTIFACT）..."
  # N1：清单改读 CI 维护的 release/upgrade-manifest.json（走 /-/git/raw/；/-/raw/ 直链会被
  # git 网页兜底劫持成 HTML，release/<二进制> raw 直链超 100MiB 限额返回 413/HTML）。
  # 按架构取 arch.<arch>.url/sha256；无清单、无地址或无哈希一律失败，不再降级为未校验安装。
  ARCH_KEY="${ARTIFACT##*-linux-}"   # amd64 | arm64
  MANIFEST_URL="$REPO/-/git/raw/main/release/upgrade-manifest.json"
  # REL-04：外呼设连接/总超时边界，失败快速进入失败分支而非悬挂
  MANIFEST="$(curl -fsSL --connect-timeout 10 --max-time 30 "$MANIFEST_URL" 2>/dev/null || true)"  BIN_URL="" ; BIN_SHA=""
  if [[ -n "$MANIFEST" ]]; then
    if command -v python3 >/dev/null 2>&1; then
      ARCH_ROW="$(printf '%s' "$MANIFEST" | ARCH_KEY="$ARCH_KEY" python3 -c 'import json,sys,os
try:
  k=os.environ["ARCH_KEY"]
  a=(json.load(sys.stdin).get("arch") or {}).get(k) or {}
  print(str(a.get("url") or ""), str(a.get("sha256") or ""))
except Exception: print("")' 2>/dev/null || true)"
      BIN_URL="${ARCH_ROW%% *}"
      BIN_SHA=""
      [[ "$ARCH_ROW" == *" "* ]] && BIN_SHA="${ARCH_ROW#* }"
    elif command -v jq >/dev/null 2>&1; then
      BIN_URL="$(printf '%s' "$MANIFEST" | jq -r --arg k "$ARCH_KEY" '.arch[$k].url // ""' 2>/dev/null || true)"
      BIN_SHA="$(printf '%s' "$MANIFEST" | jq -r --arg k "$ARCH_KEY" '.arch[$k].sha256 // ""' 2>/dev/null || true)"
    else
      die "需要 python3 或 jq 解析版本清单（$MANIFEST_URL）"
    fi
  fi
  [[ -n "$BIN_URL" ]] || die "无法获取版本清单或缺少 $ARCH_KEY 下载地址（$MANIFEST_URL）"
  [[ -n "$BIN_SHA" ]] || die "版本清单未提供 sha256，拒绝安装未经校验的二进制"
  curl -fL --retry 3 --retry-delay 2 --connect-timeout 10 --max-time 600 -o "$INSTALL_DIR/clupanel.tmp" "$BIN_URL" || die "二进制下载失败: $BIN_URL"
  # 校验是 ELF 而非 HTML 错误页
  head -c 4 "$INSTALL_DIR/clupanel.tmp" | grep -q "ELF" || die "下载内容不是有效的 ELF 二进制（检查 Release 是否已上传）"
  # E4：SHA256 校验强制——清单必有哈希（缺失已在上方 die），系统缺 sha256sum 则中止
  if command -v sha256sum >/dev/null 2>&1; then
    echo "$BIN_SHA  $INSTALL_DIR/clupanel.tmp" | sha256sum -c - >/dev/null 2>&1 || die "SHA256 校验失败（下载不完整或被篡改）"
    ok "SHA256 校验通过"
  else
    die "系统缺少 sha256sum，无法完成完整性校验"
  fi
  # REL-03：升级模式统一备份旧二进制（下载与 --bin 两条路径同等恢复能力；失败可一键回滚）
  if [[ "$UPGRADE" == "1" && -f "$INSTALL_DIR/clupanel" ]]; then
    BAK="$INSTALL_DIR/clupanel.bak-$(date +%Y%m%d%H%M%S)"
    cp -f "$INSTALL_DIR/clupanel" "$BAK"
    log "已备份旧版本 -> $BAK（回滚: cp $BAK $INSTALL_DIR/clupanel && systemctl restart $SERVICE）"
  fi
fi
# 原子替换（--bin 与下载两条路径统一在此生效；此前 mv 误在 else 内导致 --bin 模式从未真正安装）
chmod +x "$INSTALL_DIR/clupanel.tmp"
mv -f "$INSTALL_DIR/clupanel.tmp" "$INSTALL_DIR/clupanel"
chmod +x "$INSTALL_DIR/clupanel"

# ---- 2. 生成基础配置（首装才生成；已有配置尊重现状） ----
CONFIG_EXISTED=0
[[ -f "$INSTALL_DIR/config.yaml" ]] && CONFIG_EXISTED=1
if [[ ! -f "$INSTALL_DIR/config.yaml" ]]; then
  log "生成配置（默认启用 HTTPS）..."
  ENT=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' | cut -c1-8)
  cat > "$INSTALL_DIR/config.yaml" <<EOF
server:
  listen: ${LISTEN_ARG:-:27958}
  entrance: $ENT
  tls:
    enabled: true
data_dir: data
log_dir: logs
log_level: info
EOF
fi

# ---- 3. 证书：默认由面板首启自动签发（内置 ML-DSA CA）；--ca-cert/--ca-key 自定义 CA 由脚本签发 ----
CA_RAW_BASE="$REPO/-/git/raw/main/internal/selfcert/pki"
CERT_MODE=existing
if [[ -n "$CA_CERT_ARG" && -n "$CA_KEY_ARG" ]]; then
  CERT_MODE=custom
elif [[ "$CONFIG_EXISTED" == "0" ]] || ! grep -qE '^\s+cert:\s*\S+' "$INSTALL_DIR/config.yaml"; then
  CERT_MODE=panel
fi

if [[ "$CERT_MODE" == "custom" ]]; then
  command -v openssl >/dev/null || die "自定义 CA 脚本签发需要 openssl"
  command -v python3 >/dev/null || die "自定义 CA 模式写配置需要 python3"
  CA_DIR="$INSTALL_DIR/certs/ca"
  mkdir -p "$CA_DIR"
  log "使用自定义中间 CA 签发面板证书（有效期跟随 CA）..."
  openssl x509 -in "$CA_CERT_ARG" -noout >/dev/null 2>&1 || die "CA 证书无效"
  cp -f "$CA_CERT_ARG" "$CA_DIR/ca.crt"
  cp -f "$CA_KEY_ARG" "$CA_DIR/ca.key"
  chmod 600 "$CA_DIR/ca.key"
  openssl x509 -in "$CA_DIR/ca.crt" -noout >/dev/null 2>&1 || die "CA 证书无效"
  mkdir -p "$INSTALL_DIR/certs"
  PANEL_IP=$(curl -fss --max-time 5 ifconfig.me 2>/dev/null || hostname -I | awk '{print $1}')
  PANEL_IP=${PANEL_IP:-127.0.0.1}
  # REL-04：拼入 SAN 前校验为合法 IPv4，探测返回错误页/垃圾响应时回退 127.0.0.1，
  # 不把任意响应写入证书
  if [[ ! "$PANEL_IP" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]]; then
    log "公网 IP 探测结果非 IPv4（${PANEL_IP}），SAN 回退为 127.0.0.1"
    PANEL_IP=127.0.0.1
  fi
  END_STR=$(openssl x509 -in "$CA_DIR/ca.crt" -noout -enddate | cut -d= -f2)
  date -d "$END_STR" +%s >/dev/null 2>&1 || die "无法解析 CA 有效期"
  CA_DAYS=$(( ($(date -d "$END_STR" +%s) - $(date +%s)) / 86400 ))
  [[ "$CA_DAYS" -gt 1 ]] || die "CA 剩余有效期不足 2 天，请更换 CA 后续签"
  cat > "$INSTALL_DIR/certs/panel.ext" <<EOF
basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth
subjectAltName=IP:${PANEL_IP},IP:127.0.0.1,IP:::1,DNS:localhost
EOF
  openssl ecparam -genkey -name prime256v1 -out "$INSTALL_DIR/certs/panel.key" 2>/dev/null
  openssl req -new -key "$INSTALL_DIR/certs/panel.key" -subj "/CN=${PANEL_IP}/O=mianban" -out "$INSTALL_DIR/certs/panel.csr"
  openssl x509 -req -in "$INSTALL_DIR/certs/panel.csr" -CA "$CA_DIR/ca.crt" -CAkey "$CA_DIR/ca.key" \
    -CAserial "$CA_DIR/ca.srl" -CAcreateserial -days "$CA_DAYS" -extfile "$INSTALL_DIR/certs/panel.ext" \
    -out "$INSTALL_DIR/certs/panel.crt" 2>/dev/null || die "CA 签发失败（检查自定义 CA 证书与私钥是否匹配；ML-DSA CA 需 OpenSSL 3.5+）"
  rm -f "$INSTALL_DIR/certs/panel.csr"
  cat "$INSTALL_DIR/certs/panel.crt" "$CA_DIR/ca.crt" > "$INSTALL_DIR/certs/panel.chain.crt"
  chmod 600 "$INSTALL_DIR/certs/panel.key"
  log "CA 签发完成（剩余 $CA_DAYS 天），证书链已拼接"
  python3 - "$INSTALL_DIR/config.yaml" "$INSTALL_DIR" <<'PY'
import sys, re
p, d = sys.argv[1], sys.argv[2]
s = open(p).read()
if re.search(r'^  tls:', s, re.M):
    s = re.sub(r'^  tls:\n(?:    .*\n)*', f'  tls:\n    enabled: true\n    cert: {d}/certs/panel.chain.crt\n    key: {d}/certs/panel.key\n', s, flags=re.M)
else:
    s = s.replace('server:\n', f'server:\n  tls:\n    enabled: true\n    cert: {d}/certs/panel.chain.crt\n    key: {d}/certs/panel.key\n', 1)
open(p, 'w').write(s)
PY
elif [[ "$CERT_MODE" == "panel" ]]; then
  # 配置里 tls.enabled=true 且不写 cert/key：面板首启 serve() 自动 Ensure 签发
  # （OpenSSL>=3.5 走内置 ML-DSA CA；老 OpenSSL/无 openssl 环境面板纯 Go 兜底自签，两条 CA 链不混用）
  log "证书将由面板首次启动自动签发（内置 ML-DSA-65 CA；系统 OpenSSL<3.5 时自动降级本地自签）..."
  mkdir -p "$INSTALL_DIR/certs/ca"
  # 根证书仅用于客户端导入信任（可选资源，下载失败不阻断安装）
  curl -fsSL "$CA_RAW_BASE/rootcag.crt" -o "$INSTALL_DIR/certs/ca/rootcag.crt" \
    || log "面板根证书下载失败（不影响运行，可手动获取: $CA_RAW_BASE/rootcag.crt）"

  # ---- Let's Encrypt 免费签发预检（仅全新安装）：四条全过 → 首启兜底证书就绪后自动签发
  # ---- 受信任的公共 CA IP 证书（短期证书自动续期免重启）；任一不过 → 沿用兜底，安装不受影响。
  # ---- 升级模式不打标记：不替已装用户擅自换 CA，需要时在面板「系统设置 → 网络与证书」手动签发。
  if [[ "$CONFIG_EXISTED" == "0" ]]; then
    LE_OK=1 ; LE_REASON=""
    # ① 公网 IPv4（多源探测，与面板 selfcert.PublicIPs 同源思路；NAT 1:1 映射下出口 IP = 入站 IP）
    PANEL_IP=$(curl -fss --max-time 5 ifconfig.me 2>/dev/null || curl -fss --max-time 5 api.ipify.org 2>/dev/null || hostname -I 2>/dev/null | awk '{print $1}')
    if [[ ! "$PANEL_IP" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]]; then
      LE_OK=0 ; LE_REASON="未探测到公网 IPv4（${PANEL_IP:-空}）"
    else
      IFS='.' read -r i1 i2 i3 i4 <<< "$PANEL_IP"
      # RFC1918 / 回环 / 链路本地 / CGNAT 100.64/10 / 未指定地址，逐段 ≤255
      if (( i1 == 10 || i1 == 127 || i1 == 169 || i1 == 0 \
           || ( i1 == 172 && i2 >= 16 && i2 <= 31 ) \
           || ( i1 == 192 && i2 == 168 ) \
           || ( i1 == 100 && i2 >= 64 && i2 <= 127 ) \
           || i1 > 255 || i2 > 255 || i3 > 255 || i4 > 255 )); then
        LE_OK=0 ; LE_REASON="探测地址非公网 IP（$PANEL_IP）"
      fi
    fi
    # ② Let's Encrypt API 可达（签发全程需连 ACME 目录）
    if [[ "$LE_OK" == "1" ]] && ! curl -fss --max-time 8 https://acme-v02.api.letsencrypt.org/directory >/dev/null 2>&1; then
      LE_OK=0 ; LE_REASON="Let's Encrypt API 不可达（网络受限或被墙）"
    fi
    # ③ 80 端口无未知长期占用：nginx/apache/caddy 由面板签发时自动临时让位，不算拦截；
    #    其他未知进程占用会导致 HTTP-01 验证失败 → 预检不通过
    if [[ "$LE_OK" == "1" ]] && command -v ss >/dev/null 2>&1; then
      OCCUPANT=$(ss -ltnp 2>/dev/null | awk '$4 ~ /:80$/ {print}' | grep -oP 'users:\(\("\K[^",]+' | head -1 || true)
      if [[ -n "$OCCUPANT" && ! "$OCCUPANT" =~ ^(nginx|apache2|httpd|caddy)$ ]]; then
        LE_OK=0 ; LE_REASON="80 端口被 $OCCUPANT 占用（HTTP-01 验证需要 80）"
      fi
    fi
    if [[ "$LE_OK" == "1" ]]; then
      sed -i '/^  tls:$/a\    acme_first_boot: true' "$INSTALL_DIR/config.yaml"
      ok "LE 预检通过：首启将自动签发 Let's Encrypt IP 证书（公共 CA，浏览器直接信任；自动续期免重启）"
      log "  签发走 HTTP-01：需 80 端口外网可达约 10 秒（云安全组请放行 TCP 80）；失败自动回退内置 CA/自签，不影响安装"
    else
      log "LE 预检未通过（${LE_REASON:-未知原因}），沿用内置 CA/自签兜底；可稍后在面板「系统设置 → 网络与证书」手动签发"
    fi
  fi
  ok "证书签发将在面板启动时完成（SAN 含公网 IP/localhost）"
else
  log "保留现有证书配置；旧自签证书将在面板启动时自动迁移并备份"
fi

# ---- 4.5 系统轻量化（幂等；仅小内存机生效；失败不阻断安装）----
# journald 日志上限（REL-01 说明：这是影响整机日志策略的全局副作用，不限低内存分支；
# 功能不变，删除本文件并重启 journald 即恢复默认）
if [ ! -f /etc/systemd/journald.conf.d/90-clupanel.conf ]; then
  mkdir -p /etc/systemd/journald.conf.d 2>/dev/null || true
  printf "[Journal]\nSystemMaxUse=30M\nRuntimeMaxUse=15M\n" > /etc/systemd/journald.conf.d/90-clupanel.conf 2>/dev/null \
    && systemctl restart systemd-journald 2>/dev/null || true
fi
# swap：≤4GB 内存且尚无 swap 时创建 2G（OOM 兜底，防面板/数据库把小机挤崩）
# REL-01：只创建/清理本脚本本次创建的 /swapfile——进入创建分支前先确认该路径不存在，
# 已存在的同名文件（用户数据/他人 swap）绝不覆盖、绝不删除；失败清理仅限本次资源。
MEM_TOTAL_KB=$(awk '/^MemTotal:/{print $2}' /proc/meminfo 2>/dev/null || echo 0)
if [ "${MEM_TOTAL_KB:-0}" -gt 0 ] && [ "${MEM_TOTAL_KB}" -le 4194304 ] && ! swapon --show 2>/dev/null | grep -q .; then
  if [[ -e /swapfile ]]; then
    log "/swapfile 已存在（非本次创建），跳过自动配置；如需启用请自行验证该文件后手动处理"
  else
    if fallocate -l 2G /swapfile 2>/dev/null && chmod 600 /swapfile && mkswap -q /swapfile 2>/dev/null && swapon /swapfile 2>/dev/null; then
      grep -q "^/swapfile" /etc/fstab 2>/dev/null || echo "/swapfile none swap sw 0 0" >> /etc/fstab
      sysctl -qw vm.swappiness=10 2>/dev/null || true
      grep -q "^vm.swappiness" /etc/sysctl.conf 2>/dev/null || echo "vm.swappiness=10" >> /etc/sysctl.conf
      ok "已创建 2G swap（小内存机 OOM 兜底）"
    else
      # 此处 /swapfile 只能是本次 fallocate 留下的半成品（进入分支前已确认路径不存在），可安全清理
      rm -f /swapfile 2>/dev/null || true
      log "swap 创建失败（不影响安装，可稍后手动配置）"
    fi
  fi
fi

# ---- 5. systemd 服务 ----
cat > "/etc/systemd/system/${SERVICE}.service" <<EOF
[Unit]
Description=云枢面板 (CluPanel) Linux Web Panel
After=network.target

[Service]
Type=simple
WorkingDirectory=$INSTALL_DIR
ExecStart=$INSTALL_DIR/clupanel -c $INSTALL_DIR/config.yaml
Restart=on-failure
Environment=GOGC=50
Environment=GOMEMLIMIT=64MiB
RestartSec=3
LimitNOFILE=65536
User=root

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable "$SERVICE" >/dev/null 2>&1 || true
systemctl restart "$SERVICE"

# ---- 6. 轮询等待启动（最多 30 秒，比固定 sleep 更稳） ----
log "等待面板启动..."
UP=0
for i in $(seq 1 30); do
  systemctl is-active --quiet "$SERVICE" && UP=1 && break
  sleep 1
done
if [[ "$UP" != "1" ]]; then
  journalctl -u "$SERVICE" --no-pager -n 20
  die "服务启动失败，见上方日志"
fi
ok "面板服务运行中"

# ---- 7. 防火墙自动放行面板端口（--no-firewall 跳过） ----
PORT=$(grep -E '^\s*listen:' "$INSTALL_DIR/config.yaml" 2>/dev/null | awk '{print $2}' | tr -d ':')
PORT=${PORT:-27958}
if [[ "$NO_FIREWALL" == "0" ]]; then
  if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
    ufw allow "$PORT/tcp" >/dev/null 2>&1 && ok "ufw 已放行 $PORT/tcp" || log "ufw 放行失败，请手动放行 $PORT/tcp"
  elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state 2>/dev/null | grep -q running; then
    firewall-cmd --permanent --add-port="$PORT/tcp" >/dev/null 2>&1 || true
    firewall-cmd --reload >/dev/null 2>&1 || true
    ok "firewalld 已放行 $PORT/tcp"
  else
    log "未检测到启用中的防火墙（如无法访问请检查云安全组放行 $PORT/tcp）"
  fi
fi

# ---- 8. 输出访问信息 ----
ENTRANCE=$(grep -E '^\s*entrance:' "$INSTALL_DIR/config.yaml" 2>/dev/null | awk '{print $2}')
IP=$(curl -fss --max-time 5 ifconfig.me 2>/dev/null || hostname -I | awk '{print $1}')
SCHEME=https
grep -qE 'enabled:\s*false' "$INSTALL_DIR/config.yaml" 2>/dev/null && SCHEME=http
URL="$SCHEME://$IP:${PORT}/s/${ENTRANCE:-<见 config.yaml>}"

echo ""
echo "=============================================="
echo " 云枢面板${UPGRADE:+升级}完成"
echo " 访问地址: $URL"
if [[ "$SCHEME" == "https" ]]; then
  case "$CERT_MODE" in
    panel)
      if grep -q 'acme_first_boot: true' "$INSTALL_DIR/config.yaml" 2>/dev/null; then
        echo " 证书说明: 首启自动签发 Let's Encrypt IP 证书（公共 CA，浏览器直接信任；自动续期免重启）"
        echo "           失败自动回退内置 CA/自签；结果确认: journalctl -u $SERVICE -n 50"
      else
        echo " 证书说明: 面板首启自动签发（内置 ML-DSA-65 CA；系统 OpenSSL<3.5 时自动降级本地自签）"
        echo " 根证书: $INSTALL_DIR/certs/ca/rootcag.crt（签发私钥公开分发，仅用于传输加密与客户端指纹比对；"
        echo "         请勿导入系统/浏览器受信任根——正式身份认证请用 Let's Encrypt 或私钥不出本机的自有 CA）"
        echo " 签发结果确认: journalctl -u $SERVICE -n 20"
      fi
      ;;
    custom) echo " 证书说明: 自定义中间 CA 签发（有效期跟随 CA）" ;;
    *) echo " 证书说明: 保留现有证书；旧自签证书由面板自动迁移并备份" ;;
  esac
fi
if [[ "$UPGRADE" == "1" ]]; then
  echo " 升级模式: 配置与数据未变动；异常回滚: cp $INSTALL_DIR/clupanel.bak-* $INSTALL_DIR/clupanel"
else
  echo " 初始账号: cat $INSTALL_DIR/data/initial_admin.txt（改密后自动删除）"
fi
echo " 移动 APP: 登录面板 → 系统设置 → 移动 APP 扫码绑定"
echo " 服务管理: systemctl {status|restart|stop} $SERVICE"
echo " 配置文件: $INSTALL_DIR/config.yaml"
echo "=============================================="
