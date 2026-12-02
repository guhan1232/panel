#!/bin/bash
# BIND DNS 运维面板（Node.js 版）一键安装：调用仓库官方 install-nodejs.sh 部署
#   程序目录 /opt/bind-panel，systemd 单元 bind-panel，默认端口 16723
#   管理员用户固定 hanyuxin，密码留空自动生成 24 位；凭据落盘
#   /opt/bind-panel/instance/bootstrap-admin.json（0600），本脚本回读后通过
#   PANEL_INFO_* 标记回显给面板（安装完成即显示登录地址/用户名/密码）
set -e

# 注意：面板会替换脚本内所有 {{key}}（含比较表达式），兜底判断不能用 [ "$X" = "{{x}}" ]；
# 改用 case 的 '{{' 前缀模式匹配（模式串不含完整占位符，不会被替换）
PORT="{{port}}"
ADMIN_PASS="{{admin_pass}}"
case "$PORT" in
  ''|'{{'*) PORT=16723 ;;
esac

# 密码留空 / 参数未声明 → 自动生成 24 位随机串
case "$ADMIN_PASS" in
  ''|'{{'*) ADMIN_PASS=$(head -c 32 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 24) ;;
esac

echo "==> 下载官方安装器（dns-hanyuxin-BIND nodejs 分支）"
curl -fsSL --retry 3 -o /tmp/bind-panel-installer.sh \
  https://cnb.cool/hanyuxin/dns-hanyuxin-BIND/-/git/raw/nodejs/install-nodejs.sh

echo "==> 开始安装：Node.js LTS + 依赖 + 前端构建 + systemd（约 5-15 分钟，请耐心等待）"
# npm 走国内镜像加速（环境变量注入，不改系统全局配置）
# NGINX_MAINLINE=0：机器已有 nginx 时不强制升到 mainline（无域名模式也不会启动/改动 nginx）
export npm_config_registry=https://registry.npmmirror.com
env PANEL_PORT="$PORT" \
  PANEL_ADMIN_USERNAME=hanyuxin \
  PANEL_ADMIN_PASSWORD="$ADMIN_PASS" \
  NGINX_MAINLINE=0 \
  bash /tmp/bind-panel-installer.sh
rm -f /tmp/bind-panel-installer.sh

# 回读安装器落盘的初始凭据（重装且保留旧数据时以实际为准）
ADMIN_USER="hanyuxin"
BF=/opt/bind-panel/instance/bootstrap-admin.json
if [ -f "$BF" ]; then
  F_USER=$(sed -n 's/.*"username": *"\([^"]*\)".*/\1/p' "$BF" | head -1)
  F_PASS=$(sed -n 's/.*"password": *"\([^"]*\)".*/\1/p' "$BF" | head -1)
  [ -n "$F_USER" ] && ADMIN_USER="$F_USER"
  [ -n "$F_PASS" ] && ADMIN_PASS="$F_PASS"
fi

IP=$(curl -fsS4 --max-time 8 https://ifconfig.me/ip 2>/dev/null || hostname -I 2>/dev/null | awk '{print $1}')

echo "==> 安装完成，服务 bind-panel 已由 systemd 托管"
echo "==> 防火墙需放行 ${PORT} 端口；服务器侧卸载可用仓库自带 uninstall.sh"
echo "PANEL_INFO_URL=http://${IP:-127.0.0.1}:${PORT}"
echo "PANEL_INFO_USER=${ADMIN_USER}"
echo "PANEL_INFO_PASS=${ADMIN_PASS}"
