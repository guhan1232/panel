#!/bin/bash
# Requires util-linux, psmisc and Python 3; never installs packages or guesses an empty disk.
set -euo pipefail
umask 077

fail() { printf '错误: %s\n' "$*" >&2; return 1; }

# Every command must succeed, including empty-result probes. JSON is parsed, not grepped.
disk_probe() {
  lsblk --json --paths --output NAME,TYPE,FSTYPE,MOUNTPOINTS,MAJ:MIN -- "$DISK" > "$WORK/lsblk.json" || return 1
  wipefs --no-act --json --output TYPE,OFFSET -- "$DISK" > "$WORK/signatures.json" || return 1
  findmnt --json --output SOURCE,TARGET,FSTYPE > "$WORK/mounts.json" || return 1
  # swapon 没有 --json 选项（util-linux v2.39 亦无）；直接解析 /proc/swaps。
  python3 - > "$WORK/swap.json" <<'PY'
import json
with open('/proc/swaps') as f:
    rows = [line.split() for line in f if line.strip()][1:]
print(json.dumps({'swapdevices': [{'name': r[0]} for r in rows if r]}))
PY
  python3 - "$DISK" "$WORK" "$SYS_BLOCK_ROOT" <<'PY'
import json, os, sys
from pathlib import Path
try:
    disk, work, sysroot = sys.argv[1:]
    load = lambda n: json.loads(Path(work, n + '.json').read_text())
    devs = load('lsblk')['blockdevices']
    assert len(devs) == 1
    d = devs[0]
    assert os.path.realpath(d['name']) == disk
    assert d['type'] in ('disk', 'part') and not d.get('children')
    assert 'mountpoints' in d and not any(d['mountpoints'] or [])
    holders = Path(sysroot, d['maj:min'], 'holders')
    assert holders.is_dir() and not list(holders.iterdir())
    def walk(rows):
        for row in rows:
            yield row
            yield from walk(row.get('children', []))
    for m in walk(load('mounts')['filesystems']):
        assert os.path.realpath(m['source'].split('[')[0]) != disk
    for s in load('swap')['swapdevices']:
        assert os.path.realpath(s['name']) != disk
    sigs = load('signatures')['signatures']
    fs = d['fstype'] or ''
    assert fs in ('', 'ext4', 'xfs')
    if fs:
        assert len(sigs) == 1 and sigs[0]['type'] == fs
    else:
        assert not sigs
    print(fs)
except Exception:
    sys.exit('设备探测不确定、签名不明或设备正在使用；拒绝操作')
PY
}

disk_is_target() {
  findmnt --json --mountpoint "$MOUNT_POINT" --output SOURCE,TARGET,FSTYPE > "$WORK/actual.json" || return 1
  python3 - "$WORK/actual.json" "$DISK" "$MOUNT_POINT" "$FS_TYPE" <<'PY'
import json, os, sys
try:
    rows = json.load(open(sys.argv[1]))['filesystems']
    assert len(rows) == 1
    r = rows[0]
    assert os.path.realpath(r['source']) == sys.argv[2]
    assert r['target'] == sys.argv[3] and r['fstype'] == sys.argv[4]
except Exception:
    sys.exit(1)
PY
}

disk_stage_fstab() {
  # Resolve aliases before comparing the associated source/target/type/options tuple.
  findmnt --fstab --evaluate --json --tab-file "$FSTAB" --output SOURCE,TARGET,FSTYPE,OPTIONS > "$WORK/fstab.json" || return 1
  python3 - "$FSTAB" "$WORK/fstab.new" "$WORK/fstab.json" "$DISK" "$UUID" "$MOUNT_POINT" "$FS_TYPE" "$MOUNT_OPTS" <<'PY'
import json, os, sys
from pathlib import Path
src, dst, records, disk, uuid, target, fs, opts = sys.argv[1:]
try:
    rows = json.load(open(records))['filesystems']
    matches = 0
    for r in rows:
        same_disk = os.path.realpath(r['source']) == disk or r['source'] == 'UUID=' + uuid
        if same_disk or r['target'] == target:
            assert same_disk and r['target'] == target and r['fstype'] == fs
            assert set(r['options'].split(',')) == set(opts.split(','))
            matches += 1
    assert matches <= 1
    text = Path(src).read_text()
    if not matches:
        text = text.rstrip('\n') + '\nUUID=%s %s %s %s 0 0\n' % (uuid, target, fs, opts)
    Path(dst).write_text(text)
except Exception:
    sys.exit('fstab 关联条目冲突或无法解析；未修改配置')
PY
  findmnt --verify --tab-file "$WORK/fstab.new" || return 1
}

disk_cleanup() {
  local rc=$?
  trap - EXIT
  if [[ ${COMMITTED:-0} == 1 && ${SUCCESS:-0} != 1 ]]; then
    # Only undo a mount that we created and can still identify precisely.
    if [[ ${MOUNTED:-0} == 1 ]] && disk_is_target; then
      umount -- "$MOUNT_POINT" || printf '警告: 目标卸载失败，请人工检查\n' >&2
    fi
    cp -p -- "$WORK/fstab.backup" "$WORK/fstab.restore" && mv -f -- "$WORK/fstab.restore" "$FSTAB" || {
      printf '严重错误: fstab 恢复失败，备份保留在 %s\n' "$WORK" >&2
      exit 1
    }
  fi
  [[ -z ${WORK:-} ]] || rm -rf -- "$WORK"
  exit "$rc"
}

disk_main() {
  DISK=${PANEL_PARAM_DISK:-}
  MOUNT_POINT=${PANEL_PARAM_MOUNT_POINT:-}
  FS_TYPE=${PANEL_PARAM_FS_TYPE:-ext4}
  MOUNT_OPTS=${PANEL_PARAM_OPTIONS:-defaults,nofail}
  FORMAT=${PANEL_PARAM_FORMAT:-0}
  [[ $(id -u) == 0 ]] || { fail '需要 root'; return 1; }
  [[ $DISK =~ ^/dev/[a-zA-Z0-9/_-]+$ && -b $DISK ]] || { fail '无效块设备'; return 1; }
  [[ $MOUNT_POINT =~ ^/[a-zA-Z0-9/_-]+$ && $MOUNT_POINT != / && $MOUNT_POINT != */ ]] || { fail '挂载点必须为无空白的绝对路径，不能为根目录'; return 1; }
  [[ $FS_TYPE == ext4 || $FS_TYPE == xfs ]] || { fail '仅支持 ext4/xfs'; return 1; }
  [[ $FORMAT == 0 || $FORMAT == 1 ]] || { fail 'format 仅支持 0/1'; return 1; }
  [[ $MOUNT_OPTS =~ ^[a-zA-Z0-9_=.,-]+$ && ,$MOUNT_OPTS, != *,bind,* && ,$MOUNT_OPTS, != *,rbind,* && ,$MOUNT_OPTS, != *,move,* && ,$MOUNT_OPTS, != *,remount,* ]] || { fail '不安全的挂载选项'; return 1; }
  for cmd in python3 lsblk wipefs findmnt swapon blkid fuser flock mount umount readlink; do
    command -v "$cmd" >/dev/null || { fail "缺少工具 $cmd（请预先安装）"; return 1; }
  done
  DISK=$(readlink -f -- "$DISK")
  [[ $(readlink -m -- "$MOUNT_POINT") == "$MOUNT_POINT" ]] || { fail '挂载点不得包含软链接或路径别名'; return 1; }
  python3 - "$MOUNT_POINT" <<'PY'
import os, sys
p = sys.argv[1]
if os.path.lexists(p) and (not os.path.isdir(p) or os.listdir(p)):
    sys.exit('挂载点必须不存在或为空目录')
PY
  FSTAB=/etc/fstab
  SYS_BLOCK_ROOT=/sys/dev/block
  [[ -f $FSTAB && ! -L $FSTAB ]] || { fail 'fstab 不是普通文件'; return 1; }
  exec 9>/run/lock/hanyuxin-disk.lock
  flock -n 9 || { fail '其他磁盘任务正在执行'; return 1; }
  WORK=$(mktemp -d /etc/.hanyuxin-disk.XXXXXX)
  trap disk_cleanup EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  local existing rc
  existing=$(disk_probe) || { fail '设备探测失败，未格式化'; return 1; }
  if fuser -- "$DISK" > "$WORK/fuser" 2>&1; then
    fail '设备被进程占用'; return 1
  else
    rc=$?
    [[ $rc == 1 && ! -s $WORK/fuser ]] || { fail '无法确认设备未被占用'; return 1; }
  fi
  if [[ -z $existing ]]; then
    [[ $FORMAT == 1 ]] || { fail '没有已知文件系统不代表没有数据；格式化必须显式授权 format=1'; return 1; }
    command -v "mkfs.$FS_TYPE" >/dev/null || { fail '缺少格式化工具'; return 1; }
    printf '警告: 已收到不可逆格式化授权，仅操作 %s\n' "$DISK"
    "mkfs.$FS_TYPE" "$DISK"
  else
    FS_TYPE=$existing
  fi
  UUID=$(blkid -p -s UUID -o value -- "$DISK") || { fail '无法读取 UUID'; return 1; }
  [[ $UUID =~ ^[a-zA-Z0-9-]+$ ]] || { fail 'UUID 无效'; return 1; }
  [[ $(blkid -p -s TYPE -o value -- "$DISK") == "$FS_TYPE" ]] || { fail '文件系统校验失败'; return 1; }
  cp -p -- "$FSTAB" "$WORK/fstab.backup"
  disk_stage_fstab
  chmod --reference="$FSTAB" "$WORK/fstab.new"
  chown --reference="$FSTAB" "$WORK/fstab.new"
  mkdir -p -- "$MOUNT_POINT"
  # Keep a dated private backup after success as well as the rollback copy.
  BACKUP=$(mktemp /etc/fstab.hanyuxin.XXXXXX)
  cp -- "$WORK/fstab.backup" "$BACKUP"
  COMMITTED=1
  mv -f -- "$WORK/fstab.new" "$FSTAB"
  MOUNTED=1
  mount --source "$DISK" --target "$MOUNT_POINT" --types "$FS_TYPE" --options "$MOUNT_OPTS"
  disk_is_target || { fail '实际设备、挂载点或文件系统不匹配'; return 1; }
  SUCCESS=1
  printf '完成: %s 已核对挂载至 %s；fstab 备份 %s\n' "$DISK" "$MOUNT_POINT" "$BACKUP"
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then disk_main "$@"; fi
