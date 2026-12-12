#!/bin/bash
# 云枢面板卸载脚本
# 用法: sudo bash uninstall.sh [--keep-data|--purge-data]
#   默认:    停止并移除面板服务，保留全部数据（应用数据、数据库、证书、配置）
#   --keep-data: 同默认（兼容旧用法）
#   --purge-data: 连同 $INSTALL_DIR 下全部数据（含 data/apps 应用数据）一并删除
# N17：旧脚本默认 rm -rf 整个安装目录，应用数据（data/apps/）一并被删——
# 改为默认保留数据，彻底清除需显式携带 --purge-data。
set -e

INSTALL_DIR=/opt/clupanel
PURGE=0
for arg in "$@"; do
  case "$arg" in
    --keep-data)  ;;          # 兼容旧用法：等价默认行为
    --purge-data) PURGE=1 ;;
    *) echo "未知参数: $arg（可用: --keep-data, --purge-data）" >&2; exit 1 ;;
  esac
done

[ "$(id -u)" -ne 0 ] && { echo "请使用 root 运行"; exit 1; }

systemctl disable --now clupanel 2>/dev/null || true
rm -f /etc/systemd/system/clupanel.service
# 更名迁移兼容：旧品牌服务/单元/journald 配置一并清理
systemctl disable --now hanyuxin 2>/dev/null || true
rm -f /etc/systemd/system/hanyuxin.service
rm -f /etc/systemd/journald.conf.d/90-clupanel.conf /etc/systemd/journald.conf.d/90-hanyuxin.conf
systemctl daemon-reload

remove_owned_runtime_link() {
  local link="$1" target name root
  [ -L "$link" ] || return 0
  target=$(realpath -m -- "$link") || return 0
  root=$(realpath -m -- "$INSTALL_DIR") || return 0
  name=${link##*/}
  case "$name:$target" in
    node:"$root/data/runtimes/nodejs/"*/bin/node|node:"$root/data/apps/"*/node|\
    npm:"$root/data/runtimes/nodejs/"*/bin/npm|npm:"$root/data/runtimes/nodejs/"*/lib/node_modules/npm/bin/npm-cli.js|\
    java:"$root/data/runtimes/openjdk/"*/bin/java|java:"$root/data/apps/"*/java)
      rm -f -- "$link" ;;
  esac
}

for runtime in node npm java; do
  remove_owned_runtime_link "/usr/local/bin/$runtime"
done
for u in /etc/systemd/system/clupanel-app-*.service /etc/systemd/system/hanyuxin-app-*.service; do
  [ -e "$u" ] || continue
  unit=$(basename "$u")
  systemctl disable --now "$unit" 2>/dev/null || true
  rm -f "$u"
done
systemctl daemon-reload 2>/dev/null || true

if [ "$PURGE" -eq 1 ]; then
  rm -rf "$INSTALL_DIR"
  rm -rf /opt/hanyuxin /opt/hanyuxin.migrated-* 2>/dev/null || true
  echo "已完全卸载（含 $INSTALL_DIR 下全部应用数据与配置）"
  echo "注意: 容器与 named volume 未删除，可用 docker ps / docker volume ls 检查清理"
else
  echo "面板服务已移除，数据保留在 $INSTALL_DIR（应用数据: $INSTALL_DIR/data/apps/）"
  echo "彻底删除请执行: sudo bash uninstall.sh --purge-data"
  ls -d /opt/hanyuxin.migrated-* 2>/dev/null && echo "提示: 检测到旧品牌迁移残留目录，确认无需回滚后可手动删除"
fi
