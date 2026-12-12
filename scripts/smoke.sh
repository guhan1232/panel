#!/bin/bash
# PANEL_SMOKE_ALLOW_WRITES=1 仅用于隔离环境的扫码登录与配置写入测试。
set -u
: "${PANEL_BASE:?请指定测试面板地址}"
: "${PANEL_ENTRANCE:?请指定入口码}"
: "${PANEL_USER:?请指定测试账号}"
: "${PANEL_PASS:?请指定测试密码}"
command -v jq >/dev/null || { printf '需要 jq 解析和生成 JSON\n' >&2; exit 1; }
export PANEL_USER PANEL_PASS PANEL_TOTP="${PANEL_TOTP:-}"
umask 077
WORK=$(mktemp -d) || exit 1
BASE=${PANEL_BASE%/}/api
PASS=0
FAIL=0
FAILED=""
APP_TOKEN=""
EX_COOKIE=""
WEB_COOKIE=""
CURL=(curl --silent --show-error --connect-timeout 10 --max-time 60)
[ "${PANEL_INSECURE:-0}" != 1 ] || CURL+=(-k)
ENTRANCE="wm_entrance=$PANEL_ENTRANCE"
cleanup() {
  local status=$?
  trap - EXIT
  [ -z "$EX_COOKIE" ] || "${CURL[@]}" -X POST "$BASE/auth/logout" -b "$ENTRANCE; wm_session=$EX_COOKIE" >/dev/null 2>&1 || true
  [ -z "$APP_TOKEN" ] || "${CURL[@]}" -X POST "$BASE/auth/logout" -H "Authorization: Bearer $APP_TOKEN" >/dev/null 2>&1 || true
  [ -z "$WEB_COOKIE" ] || "${CURL[@]}" -X POST "$BASE/auth/logout" -b "$ENTRANCE; wm_session=$WEB_COOKIE" >/dev/null 2>&1 || true
  rm -rf -- "$WORK"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

mark() {
  if [ "$2" -eq 0 ]; then
    PASS=$((PASS+1)); printf 'PASS  %s\n' "$1"
  else
    FAIL=$((FAIL+1)); FAILED="$FAILED\n  FAIL $1"
    printf 'FAIL  %s\n' "$1"
  fi
}
request() {
  local method="$1" url="$2"
  shift 2
  : > "$WORK/response.json"
  HTTP=""
  HTTP=$("${CURL[@]}" -o "$WORK/response.json" -w '%{http_code}' -X "$method" "$url" "$@") || return 1
  [ "$HTTP" = 200 ] && jq -e '.code == 0' "$WORK/response.json" >/dev/null 2>&1
}
t() {
  local name="$1" method="$2"
  shift 2
  request "$method" "$@" -b "$ENTRANCE; wm_session=$WEB_COOKIE"
  mark "$name" "$?"
}

# web 登录已强制图形验证码（SVG 无法脚本识别），冒烟改走 client=app（免验码且同样下发会话 Cookie）
jq -n '{username:env.PANEL_USER,password:env.PANEL_PASS,client:"app"} + (if env.PANEL_TOTP != "" then {code:env.PANEL_TOTP} else {} end)' > "$WORK/login.json" || exit 1
if ! request POST "$BASE/auth/login" -b "$ENTRANCE" -c "$WORK/web.cookies" -H 'Content-Type: application/json' --data-binary "@$WORK/login.json"; then
  printf '登录失败，未执行冒烟测试\n' >&2
  exit 1
fi
while IFS=$'\t' read -r domain flag path secure expires name value; do
  [ "$name" != wm_session ] || WEB_COOKIE="$value"
done < "$WORK/web.cookies"
[ -n "$WEB_COOKIE" ] || { printf '登录未返回会话\n' >&2; exit 1; }

printf '===== 只读 API 冒烟 =====\n'
while IFS='|' read -r name path; do
  t "$name" GET "$BASE/$path"
done <<'ENDPOINTS'
面板信息|setting/info
TLS状态|setting/tls/status
应用源状态|apps/source
nginx状态|sites/nginx/status
站点列表|sites
面板反代|sites/panel-proxy
备份列表|sites/backups
DB状态|dbmgr/status
MySQL库列表|dbmgr/mysql/databases
证书列表|certs
DNS服务商|certs/dns-providers
防火墙状态|firewall/status
防火墙规则|firewall/rules
进程列表|proc/list
计划任务列表|tasks
运行时列表|runtimes
文件列表|files/list?path=/tmp
模板列表|apps/templates
已安装应用|apps
Docker状态|apps/docker/status
Docker总览|apps/docker/overview
Docker网络|apps/docker/networks
Docker存储卷|apps/docker/volumes
Docker镜像|apps/docker/images
脚本列表|apps/scripts
节点列表|nodes
告警规则|alerts/rules
通知配置|notify/config
对象存储配置|s3/config
审计日志|audit/list?page=1&size=5
会话列表|auth/sessions
用户列表|users
仪表盘|dashboard/summary
升级检查|setting/upgrade/check
ENDPOINTS

if [ "${PANEL_SMOKE_ALLOW_WRITES:-0}" = 1 ]; then
  printf '===== 隔离环境写入测试 =====\n'
  request POST "$BASE/auth/qr/create" -b "$ENTRANCE" -H 'Content-Type: application/json' -d '{"ua":"smoke-web"}'
  mark '二维码创建' "$?"
  QR_KEY=$(jq -er '.data.key // empty' "$WORK/response.json") || QR_KEY=""
  QR_TEXT=$(jq -er '.data.qr_text // empty' "$WORK/response.json") || QR_TEXT=""
  [[ "$QR_KEY" =~ ^[a-f0-9]{32}$ ]]; mark '二维码 key 格式' "$?"
  [[ "$QR_TEXT" == clupanel://login* && "$QR_TEXT" == *"entrance=$PANEL_ENTRANCE"* && "$QR_TEXT" == *"key=$QR_KEY"* ]]; mark '二维码参数完整' "$?"
  if [ -n "$QR_KEY" ]; then
    request GET "$BASE/auth/qr/state?key=$QR_KEY" -b "$ENTRANCE" && jq -e '.data.state == "pending"' "$WORK/response.json" >/dev/null
    mark '扫码初始 pending' "$?"
    jq -n --arg key "$QR_KEY" '{key:$key}' > "$WORK/qr.json"
    request POST "$BASE/auth/qr/confirm" -b "$ENTRANCE" -H 'Content-Type: application/json' --data-binary "@$WORK/qr.json" || true
    [ "$HTTP" = 401 ]; mark '未登录 confirm 被拒绝' "$?"

    jq '. + {client:"app",device_name:"smoke-test"}' "$WORK/login.json" > "$WORK/app-login.json"
    request POST "$BASE/auth/login" -b "$ENTRANCE" -H 'Content-Type: application/json' --data-binary "@$WORK/app-login.json"
    mark 'APP 登录' "$?"
    APP_TOKEN=$(jq -er '.data.token // empty' "$WORK/response.json") || APP_TOKEN=""
    [[ "$APP_TOKEN" =~ ^[a-f0-9]{64}$ ]]; mark 'APP token 格式' "$?"
    if [ -n "$APP_TOKEN" ]; then
      AH="Authorization: Bearer $APP_TOKEN"
      request GET "$BASE/auth/me" -H "$AH"; mark 'Bearer 免入口访问 me' "$?"
      request GET "$BASE/auth/sessions" -H "$AH" && jq -e '[.. | objects | select(.client? == "app")] | length > 0' "$WORK/response.json" >/dev/null
      mark '会话列表含 APP 客户端' "$?"
      request POST "$BASE/auth/qr/confirm" -H "$AH" -H 'Content-Type: application/json' --data-binary "@$WORK/qr.json"; mark 'APP 确认扫码' "$?"
      request GET "$BASE/auth/qr/state?key=$QR_KEY" -b "$ENTRANCE" && jq -e '.data.state == "scanned"' "$WORK/response.json" >/dev/null
      mark '扫码后状态 scanned' "$?"
      request POST "$BASE/auth/qr/approve" -H "$AH" -H 'Content-Type: application/json' --data-binary "@$WORK/qr.json"; mark 'APP 批准登录' "$?"
      request GET "$BASE/auth/qr/state?key=$QR_KEY" -b "$ENTRANCE"
      QR_TICKET=$(jq -er '.data.ticket // empty' "$WORK/response.json") || QR_TICKET=""
      [[ "$QR_TICKET" =~ ^[a-f0-9]{64}$ ]]; mark '一次性票据格式' "$?"
      if [ -n "$QR_TICKET" ]; then
        jq -n --arg key "$QR_KEY" --arg ticket "$QR_TICKET" '{key:$key,ticket:$ticket}' > "$WORK/exchange.json"
        request POST "$BASE/auth/qr/exchange" -b "$ENTRANCE" -c "$WORK/exchange.cookies" -H 'Content-Type: application/json' --data-binary "@$WORK/exchange.json"
        mark '兑换 Web 会话' "$?"
        while IFS=$'\t' read -r domain flag path secure expires name value; do
          [ "$name" != wm_session ] || EX_COOKIE="$value"
        done < "$WORK/exchange.cookies"
        [[ "$EX_COOKIE" =~ ^[a-f0-9]{64}$ ]]; mark '兑换会话格式' "$?"
        if [ -n "$EX_COOKIE" ]; then
          request GET "$BASE/auth/me" -b "$ENTRANCE; wm_session=$EX_COOKIE"; mark '兑换会话可访问 me' "$?"
        fi
        request POST "$BASE/auth/qr/exchange" -b "$ENTRANCE" -H 'Content-Type: application/json' --data-binary "@$WORK/exchange.json" || true
        jq -e '.code == 400' "$WORK/response.json" >/dev/null 2>&1; mark '票据不可二次兑换' "$?"
      fi
      request GET "$BASE/app/check-update?platform=android&v=1.0.0" -b "$ENTRANCE"; mark 'APP 更新检查' "$?"
      request GET "$BASE/setting/app-config" -H "$AH"; mark 'APP 配置读取' "$?"
      request POST "$BASE/setting/app-config" -H "$AH" -H 'Content-Type: application/json' -d '{}'; mark 'APP 配置写入' "$?"
    fi
  fi
else
  printf '跳过写入测试；仅隔离环境可设置 PANEL_SMOKE_ALLOW_WRITES=1\n'
fi

printf '\n================ 冒烟结果: PASS=%s FAIL=%s ================\n' "$PASS" "$FAIL"
[ -z "$FAILED" ] || printf '%b\n' "$FAILED"
if [ "$FAIL" -eq 0 ]; then exit 0; else exit 1; fi
