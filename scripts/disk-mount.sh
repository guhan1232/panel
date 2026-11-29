#!/bin/bash
# 硬盘挂载与持久化：识别发行版自动安装 mkfs 工具，空盘格式化后挂载并写入 fstab 实现开机持久化（幂等）
# 用法：面板软件商店安装，参数见 catalog.json
set -e

# ---- 参数 ----
DISK="{{disk}}"
MOUNT_POINT="{{mount_point}}"
FS_TYPE="{{fs_type}}"
MOUNT_OPTS="{{options}}"

# ---- 参数自检：必填参数为空 / 占位符未被替换（清单漏声明）时立即失败 ----
if [ -z "$DISK" ] || [ "$DISK" = "{{disk}}" ]; then
  echo "错误: 请填写参数 disk（目标设备，如 /dev/vdb 或 /dev/vdb1，或清单 params 漏声明）"; exit 1
fi
if [ -z "$MOUNT_POINT" ] || [ "$MOUNT_POINT" = "{{mount_point}}" ]; then
  echo "错误: 请填写参数 mount_point（挂载点，如 /data，或清单 params 漏声明）"; exit 1
fi
if [ -z "$FS_TYPE" ] || [ "$FS_TYPE" = "{{fs_type}}" ]; then
  FS_TYPE="ext4"
fi
if [ -z "$MOUNT_OPTS" ] || [ "$MOUNT_OPTS" = "{{options}}" ]; then
  MOUNT_OPTS="defaults,nofail"
fi
case "$FS_TYPE" in
  ext4|xfs) ;;
  *) echo "错误: fs_type 仅支持 ext4 / xfs，当前值: $FS_TYPE"; exit 1 ;;
esac

echo "==> 实例: ${PANEL_APP_NAME:-unknown}"

echo "==> 步骤 1：识别发行版与包管理器"
OS_ID="unknown"; OS_LIKE=""
if [ -r /etc/os-release ]; then
  . /etc/os-release
  OS_ID="${ID:-unknown}"
  OS_LIKE="${ID_LIKE:-}"
fi
if command -v apt-get >/dev/null 2>&1; then
  PKG_MGR="apt"
elif command -v dnf >/dev/null 2>&1; then
  PKG_MGR="dnf"
elif command -v yum >/dev/null 2>&1; then
  PKG_MGR="yum"
elif command -v zypper >/dev/null 2>&1; then
  PKG_MGR="zypper"
elif command -v pacman >/dev/null 2>&1; then
  PKG_MGR="pacman"
else
  PKG_MGR=""
fi
echo "  发行版: ${PRETTY_NAME:-$OS_ID}（ID: $OS_ID，ID_LIKE: $OS_LIKE）"
echo "  包管理器: ${PKG_MGR:-未识别}"

# install_pkg <包名> <提供命令>：按发行版选择包管理器安装（Debian/Ubuntu=apt，RHEL 系=dnf/yum，openSUSE=zypper，Arch=pacman）
install_pkg() {
  _pkg="$1"; _cmd="$2"
  if command -v "$_cmd" >/dev/null 2>&1; then
    return 0
  fi
  echo "  缺少 $_cmd，通过 $PKG_MGR 安装 $_pkg ..."
  case "$PKG_MGR" in
    apt)    export DEBIAN_FRONTEND=noninteractive; apt-get update -y && apt-get install -y "$_pkg" ;;
    dnf)    dnf install -y "$_pkg" ;;
    yum)    yum install -y "$_pkg" ;;
    zypper) zypper --non-interactive install "$_pkg" ;;
    pacman) pacman -Sy --noconfirm "$_pkg" ;;
    *)      echo "  警告: 未识别的包管理器，跳过安装，若命令缺失后续步骤将失败"; return 0 ;;
  esac
}

echo "==> 步骤 2：检查目标设备 $DISK"
if [ ! -b "$DISK" ]; then
  echo "错误: 块设备 $DISK 不存在，可用设备如下："
  lsblk || true
  exit 1
fi
lsblk -o NAME,SIZE,FSTYPE,TYPE,MOUNTPOINT "$DISK" || true

echo "==> 步骤 3：检查/创建文件系统"
DEV_TYPE="$(blkid -o value -s TYPE "$DISK" 2>/dev/null || true)"
if [ -n "$DEV_TYPE" ]; then
  echo "  $DISK 已有文件系统: $DEV_TYPE，跳过格式化（不改动现有数据）"
  FS_TYPE="$DEV_TYPE"
else
  PART_COUNT="$(lsblk -rno TYPE "$DISK" 2>/dev/null | grep -cw part || true)"
  if [ "$PART_COUNT" -gt 0 ]; then
    echo "错误: $DISK 是整盘且存在分区表，请把参数 disk 改为具体分区（如 ${DISK}1）"; exit 1
  fi
  echo "  $DISK 为空盘（无分区表、无文件系统），格式化为 $FS_TYPE（盘上数据将不可恢复）"
  case "$FS_TYPE" in
    ext4) install_pkg e2fsprogs mkfs.ext4; mkfs.ext4 -F "$DISK" ;;
    xfs)  install_pkg xfsprogs mkfs.xfs;   mkfs.xfs -f "$DISK" ;;
  esac
  if command -v udevadm >/dev/null 2>&1; then
    udevadm settle || true
  fi
fi

echo "==> 步骤 4：写入 /etc/fstab 实现开机持久化"
UUID="$(blkid -o value -s UUID "$DISK" 2>/dev/null || true)"
if [ -z "$UUID" ]; then
  echo "错误: 未获取到 $DISK 的 UUID，无法写入 fstab"; exit 1
fi
mkdir -p "$MOUNT_POINT"
if grep -Eq "UUID=$UUID[[:space:]]" /etc/fstab || awk '{print $2}' /etc/fstab | grep -Fxq "$MOUNT_POINT"; then
  echo "  fstab 已存在该 UUID 或挂载点的条目，跳过写入"
else
  BAK="/etc/fstab.bak.$(date +%Y%m%d%H%M%S)"
  cp -a /etc/fstab "$BAK"
  # nofail 保证磁盘故障时不阻塞开机；第 5/6 列 0 0（xfs 不走 fsck，数据盘统一不参与开机检测）
  echo "UUID=$UUID  $MOUNT_POINT  $FS_TYPE  $MOUNT_OPTS  0  0" >> /etc/fstab
  echo "  已追加 fstab 条目（原文件备份至 $BAK）"
fi

echo "==> 步骤 5：执行挂载并验证"
mount -a
# RHEL 系启用 SELinux 时恢复挂载目录的安全上下文
if command -v selinuxenabled >/dev/null 2>&1 && selinuxenabled; then
  restorecon -R "$MOUNT_POINT" 2>/dev/null || true
fi
df -h "$MOUNT_POINT"
echo "==> 完成：$DISK ($FS_TYPE) 已挂载至 $MOUNT_POINT，fstab 已持久化"
