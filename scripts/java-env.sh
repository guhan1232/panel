#!/bin/bash
# Each source must pass download, checksum, safe extraction and runtime validation.
set -euo pipefail
umask 077

# BEGIN SHARED JAVA SAFETY (kept identical in java-env.sh)
java_fail() { printf '错误: %s\n' "$*" >&2; return 1; }
java_major_ok() { [[ $1 =~ ^[1-9][0-9]{0,2}$ && $1 -ge 8 ]]; }
java_arch() {
  case $(uname -m) in
    x86_64|amd64) printf x64 ;;
    aarch64|arm64) printf aarch64 ;;
    *) java_fail '不支持的架构'; return 1 ;;
  esac
}
java_init() {
  [[ $(id -u) == 0 ]] || { java_fail '需要 root'; return 1; }
  for tool in python3 flock mktemp readlink; do
    command -v "$tool" >/dev/null || { java_fail "缺少 $tool"; return 1; }
  done
  ROOT=/opt/java
  BIN=/usr/local/bin
  PROFILE=/etc/profile.d/hanyuxin-java.sh
  MARK_ROOT=/var/lib
  VENDOR=$(java_arch)
  mkdir -p -- "$ROOT"
  [[ ! -L $ROOT ]] || { java_fail '安装根目录不得为软链接'; return 1; }
  exec 9>/run/lock/hanyuxin-java.lock
  flock -n 9 || { java_fail '其他 Java 安装/管理任务正在执行'; return 1; }
  WORK=$(mktemp -d "$ROOT/.work.XXXXXX")
  trap 'rm -rf -- "$WORK"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
}
java_owned() {
  local dir=$1 major=${1##*/jdk-}
  java_major_ok "$major" && [[ $dir == "$ROOT/jdk-$major" && -d $dir && ! -L $dir ]] &&
    [[ -f $dir/.panel-managed || -f $MARK_ROOT/hanyuxin-java-$major.installed ]]
}
java_validate() {
  local dir=$1 major=$2 output compiler
  [[ -x $dir/bin/java && -x $dir/bin/javac ]] || return 1
  # Capture the real exit code before formatting anything. Never resolve Java via PATH.
  output=$("$dir/bin/java" -XshowSettings:properties -version 2>&1) || return 1
  compiler=$("$dir/bin/javac" -version 2>&1) || return 1
  JAVA_CHECK_OUTPUT="$output" JAVA_CHECK_COMPILER="$compiler" python3 - "$major" "$VENDOR" <<'PY'
import os, re, sys
try:
    text = os.environ['JAVA_CHECK_OUTPUT']
    version = re.search(r'^\s*java.version\s*=\s*(\S+)', text, re.M)[1]
    arch = re.search(r'^\s*os.arch\s*=\s*(\S+)', text, re.M)[1]
    major = lambda v: v.split('.')[1] if v.startswith('1.') else re.match(r'\d+', v)[0]
    assert major(version) == sys.argv[1]
    assert arch in ({'amd64', 'x86_64'} if sys.argv[2] == 'x64' else {'aarch64', 'arm64'})
    assert major(re.search(r'javac\s+(\S+)', os.environ['JAVA_CHECK_COMPILER'])[1]) == sys.argv[1]
except Exception:
    sys.exit(1)
PY
}
java_list() {
  local d major
  for d in "$ROOT"/jdk-*; do
    major=${d##*/jdk-}
    java_major_ok "$major" || continue
    java_owned "$d" && printf '%s\n' "$major"
  done
  return 0
}
java_current() {
  local link
  if [[ -L $BIN/java ]]; then
    link=$(readlink -- "$BIN/java") || return 1
    if [[ $link =~ ^$ROOT/jdk-([0-9]+)/bin/java$ ]]; then
      printf '%s' "${BASH_REMATCH[1]}"
    fi
  fi
}
# Only exact, absolute managed targets and our exact profile format may change.
# Python transaction restores old links/profile if any filesystem update fails.
java_switch() {
  local major=$1 target=''
  if [[ -n $major ]]; then
    target="$ROOT/jdk-$major"
    java_owned "$target" && java_validate "$target" "$major" || { java_fail '新默认 JDK 验证失败'; return 1; }
  fi
  python3 - "$ROOT" "$BIN" "$PROFILE" "$target" "$MARK_ROOT" <<'PY'
import os, re, sys
from pathlib import Path
root, bindir, profile, target, marks = sys.argv[1:]
commands = ('java', 'javac', 'jar', 'keytool', 'jshell')
p = Path(profile)
header = '# Managed by hanyuxin-java; do not edit\n'
def profile_text(home):
    return 'export JAVA_HOME="%s"\nexport PATH="$JAVA_HOME/bin:$PATH"\n' % home
def owned_link(path, cmd):
    if not path.is_symlink(): return False
    m = re.fullmatch(re.escape(root) + r'/jdk-([0-9]+)/bin/' + cmd, os.readlink(path))
    return bool(m and (Path(root, 'jdk-' + m[1], '.panel-managed').is_file() or
                      Path(marks, 'hanyuxin-java-' + m[1] + '.installed').is_file()))
old = {}
old_profile = p.read_bytes() if p.is_file() and not p.is_symlink() else None
try:
    if os.path.lexists(p):
        assert not p.is_symlink() and old_profile is not None
        text = old_profile.decode()
        if text.startswith(header): text = text[len(header):]
        match = re.fullmatch(r'export JAVA_HOME="(' + re.escape(root) + r'/jdk-[0-9]+)"\nexport PATH="\$JAVA_HOME/bin:\$PATH"\n', text)
        assert match and owned_link(Path(bindir, 'java'), 'java')
    for cmd in commands:
        path = Path(bindir, cmd)
        if os.path.lexists(path):
            # Refuse an external command rather than create a mixed default environment.
            assert owned_link(path, cmd), '外部命令不属于面板: ' + str(path)
        old[cmd] = os.readlink(path) if path.is_symlink() else None
except Exception as e:
    sys.exit('默认环境归属校验失败: ' + str(e))
def atomic_link(path, dest):
    tmp = path.with_name('.' + path.name + '.panel-' + str(os.getpid()))
    try:
        os.symlink(dest, tmp)
        os.replace(tmp, path)
    finally:
        if os.path.lexists(tmp): tmp.unlink()
try:
    for cmd in commands:
        path = Path(bindir, cmd)
        dest = Path(target, 'bin', cmd) if target else None
        if dest and os.access(dest, os.X_OK): atomic_link(path, str(dest))
        elif path.is_symlink(): path.unlink()
    if target:
        tmp = p.with_name(p.name + '.panel-' + str(os.getpid()))
        try:
            tmp.write_text(header + profile_text(target))
            tmp.chmod(0o644)
            os.replace(tmp, p)
        finally:
            if tmp.exists(): tmp.unlink()
    elif p.exists(): p.unlink()
except Exception:
    for cmd, dest in old.items():
        path = Path(bindir, cmd)
        if dest: atomic_link(path, dest)
        elif path.is_symlink(): path.unlink()
    if old_profile is not None: p.write_bytes(old_profile)
    elif p.exists(): p.unlink()
    raise
PY
}
# END SHARED JAVA SAFETY

java_download() {
  curl --proto '=https' --proto-redir '=https' -fsSL --retry 2 --connect-timeout 20 --max-time 600 --max-filesize 536870912 -o "$2" "$1"
}

# Adoptium 官方资产元数据：一次调用同时返回文件名、下载链接与 SHA256。
# tuna 镜像不托管校验文件（.sha256.txt 实测 404），必须取上游校验值。
java_adoptium_meta() {
  python3 - "$WORK" "$1" "$2" <<'PY'
import json, sys, urllib.request
work, major, arch = sys.argv[1:]
url = f'https://api.adoptium.net/v3/assets/latest/{major}/ga?architecture={arch}&image_type=jdk&os=linux'
req = urllib.request.Request(url, headers={'User-Agent': 'hanyuxin-panel'})
with urllib.request.urlopen(req, timeout=30) as r:
    data = json.load(r)
for item in data:
    pkg = item.get('binary', {}).get('package', {})
    name = pkg.get('name', '')
    if name.endswith('.tar.gz') and f'jdk_{arch}_linux' in name and pkg.get('checksum'):
        with open(work + '/pkg-name', 'w') as f:
            f.write(name + '\n')
        with open(work + '/pkg-link', 'w') as f:
            f.write(pkg['link'] + '\n')
        with open(work + '/checksum', 'w') as f:
            f.write(pkg['checksum'] + '\n')
        sys.exit(0)
sys.exit(1)
PY
}
java_source() {
  local source=$1 url file ver
  case $source in
    tuna)
      java_adoptium_meta "$MAJOR" "$VENDOR" || return 1
      url="https://mirrors.tuna.tsinghua.edu.cn/Adoptium/$MAJOR/jdk/$VENDOR/linux/$(cat "$WORK/pkg-name")"
      ;;
    huawei)
      url=https://mirrors.huaweicloud.com/openjdk/
      java_download "$url" "$WORK/index" || return 1
      ver=$(python3 - "$WORK/index" "$MAJOR" <<'PY'
import re, sys
# A boundary is required: Java 8 must not match 80, Java 21 must not match 210.
names = re.findall(r'href="(' + sys.argv[2] + r'(?:[u.+_-][0-9a-zA-Z.+_-]+)?)/"', open(sys.argv[1]).read())
if not names: sys.exit(1)
print(sorted(set(names))[-1])
PY
      ) || return 1
      url+="$ver/"
      java_download "$url" "$WORK/index" || return 1
      file=$(python3 - "$WORK/index" "$VENDOR" <<'PY'
import re, sys
names = re.findall(r'openjdk-[0-9a-zA-Z._-]+_linux-' + sys.argv[2] + r'_bin\.tar\.gz', open(sys.argv[1]).read())
if not names: sys.exit(1)
print(sorted(set(names))[-1])
PY
      ) || return 1
      url+="$file"
      java_download "$url.sha256" "$WORK/checksum" || return 1
      ;;
    adoptium)
      java_adoptium_meta "$MAJOR" "$VENDOR" || return 1
      url=$(cat "$WORK/pkg-link")
      ;;
    *) return 1 ;;
  esac
  java_download "$url" "$WORK/jdk.tar.gz" || return 1
  python3 - "$WORK/jdk.tar.gz" "$WORK/checksum" <<'PY'
import hashlib, re, sys
try:
    text = open(sys.argv[2]).read().strip()
    digest = re.fullmatch(r'([a-fA-F0-9]{64})(?:\s+\*?[^\r\n]+)?', text)[1]
    with open(sys.argv[1], 'rb') as f:
        assert hashlib.file_digest(f, 'sha256').hexdigest() == digest.lower()
except Exception:
    sys.exit('来源摘要缺失或不匹配')
PY
}

java_extract() {
  python3 - "$WORK/jdk.tar.gz" "$WORK/unpack" <<'PY'
import os, shutil, sys, tarfile
from pathlib import Path, PurePosixPath
try:
    archive, dest = sys.argv[1:]
    root = Path(dest)
    root.mkdir()
    with tarfile.open(archive, 'r:gz') as tf:
        members = tf.getmembers()
        assert 0 < len(members) < 100000 and sum(m.size for m in members) < 4 * 1024**3
        paths, links, tops = set(), set(), set()
        for m in members:
            p = PurePosixPath(m.name)
            assert not p.is_absolute() and '..' not in p.parts and '\\' not in m.name
            assert p.parts and ':' not in m.name and str(p) not in paths
            paths.add(str(p)); tops.add(p.parts[0])
            assert m.isdir() or m.isfile() or m.issym()
            if m.issym(): links.add(str(p))
        assert len(tops) == 1
        top = next(iter(tops))
        for m in members:
            p = PurePosixPath(m.name)
            assert all(str(parent) not in links for parent in p.parents)
            if m.issym():
                link = PurePosixPath(m.linkname)
                assert not link.is_absolute() and '\\' not in m.linkname and ':' not in m.linkname
                resolved = os.path.normpath(str(p.parent / link)).replace('\\', '/')
                assert resolved.startswith(top + '/') and '/..' not in resolved
        # Manual extraction never follows archive-created symlinks for file writes.
        for m in members:
            out = root / m.name
            out.parent.mkdir(parents=True, exist_ok=True)
            if m.isdir(): out.mkdir(exist_ok=True)
            elif m.isfile():
                with tf.extractfile(m) as src, open(out, 'xb') as dst: shutil.copyfileobj(src, dst)
                out.chmod(m.mode & 0o755)
        for m in members:
            if m.issym(): os.symlink(m.linkname, root / m.name)
        home = root / top
        assert (home / 'bin/java').is_file() and (home / 'bin/javac').is_file()
        print(home.as_posix())
except Exception as e:
    sys.exit('归档不安全或布局无效: ' + str(e))
PY
}

java_try_source() {
  local source=$1 home
  rm -rf -- "$WORK/unpack"
  rm -f -- "$WORK/jdk.tar.gz" "$WORK/checksum"
  java_source "$source" || return 1
  home=$(java_extract) || return 1
  java_validate "$home" "$MAJOR" || return 1
  VERIFIED_HOME=$home
  SOURCE_USED=$source
}

java_install_main() {
  MAJOR=${PANEL_PARAM_JAVA_MAJOR:-}
  local set_default=${PANEL_PARAM_SET_DEFAULT:-1} source target previous=''
  java_major_ok "$MAJOR" || { java_fail 'Java 大版本无效'; return 1; }
  [[ $set_default == 0 || $set_default == 1 ]] || { java_fail 'set_default 仅支持 0/1'; return 1; }
  java_init
  command -v curl >/dev/null || { java_fail '缺少 curl'; return 1; }
  target="$ROOT/jdk-$MAJOR"
  if [[ -e $target || -L $target ]]; then
    java_owned "$target" || { java_fail '目标目录不属于面板，拒绝替换'; return 1; }
  fi
  if java_owned "$target" && java_validate "$target" "$MAJOR"; then
    SOURCE_USED=existing
  else
    VERIFIED_HOME=''
    for source in tuna huawei adoptium; do
      if java_try_source "$source"; then break; fi
      printf '来源 %s 的下载/校验/解包/运行验证失败，尝试下一来源\n' "$source" >&2
    done
    [[ -n $VERIFIED_HOME ]] || { java_fail '所有来源失败，旧目录保持不变'; return 1; }
    # Default=0 never touches links, profile or distro alternatives. If this exact
    # version is already the default, replacing it would change the default too.
    if [[ $set_default == 0 && $(java_current) == "$MAJOR" ]]; then
      java_fail '目标是现有默认版本；set_default=0 下拒绝替换'; return 1
    fi
    if [[ -d $target ]]; then
      previous="$WORK/previous"
      mv -- "$target" "$previous"
    fi
    if ! mv -- "$VERIFIED_HOME" "$target"; then
      [[ -z $previous ]] || mv -- "$previous" "$target"
      return 1
    fi
    if ! java_validate "$target" "$MAJOR"; then
      rm -rf -- "$target"
      [[ -z $previous ]] || mv -- "$previous" "$target"
      java_fail '正式路径运行验证失败，已恢复旧目录'; return 1
    fi
    printf 'protocol=1\n' > "$target/.panel-managed"
  fi
  if [[ $set_default == 1 ]]; then
    if ! java_switch "$MAJOR"; then
      if [[ -n $previous ]]; then rm -rf -- "$target"; mv -- "$previous" "$target"; fi
      return 1
    fi
  fi
  # Mark success only after the actual newly installed runtime and default transaction.
  printf 'major=%s source=%s\n' "$MAJOR" "$SOURCE_USED" > "$MARK_ROOT/hanyuxin-java-$MAJOR.installed"
  printf '完成: Java %s，来源 %s，目录 %s，设默认=%s\n' "$MAJOR" "$SOURCE_USED" "$target" "$set_default"
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then java_install_main "$@"; fi
