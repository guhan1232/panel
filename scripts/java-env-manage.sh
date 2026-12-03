#!/bin/bash
# Managed Java operations. No package-manager/alternatives changes.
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

java_manage_main() {
  local action=${PANEL_PARAM_ACTION:-list} major=${PANEL_PARAM_JAVA_MAJOR:-} d candidate='' invalid=0
  case $action in list|set-default|remove) ;; *) java_fail 'action 仅支持 list/set-default/remove'; return 1 ;; esac
  if [[ $action != list ]]; then java_major_ok "$major" || { java_fail 'Java 大版本无效'; return 1; }; fi
  java_init
  if [[ $action == list ]]; then
    while IFS= read -r d; do
      if java_validate "$ROOT/jdk-$d" "$d"; then
        printf 'JDK %s 可运行\n' "$d"
      else
        printf 'JDK %s 损坏或主版本/架构不匹配\n' "$d" >&2
        invalid=1
      fi
    done < <(java_list)
    return "$invalid"
  fi
  java_owned "$ROOT/jdk-$major" || { java_fail '目标不是受管 JDK'; return 1; }
  if [[ $action == set-default ]]; then
    java_switch "$major"
  else
    if [[ $(java_current) == "$major" ]]; then
      # Verify all candidates before touching the old default. Broken candidates
      # never cause the only working default to be deleted.
      while IFS= read -r d; do
        [[ $d != "$major" ]] || continue
        if java_validate "$ROOT/jdk-$d" "$d"; then
          if [[ -z $candidate || $d -gt $candidate ]]; then candidate=$d; fi
        else invalid=1
        fi
      done < <(java_list)
      if [[ -z $candidate && $invalid == 1 ]]; then java_fail '替代 JDK 全部损坏，保留当前默认'; return 1; fi
      java_switch "$candidate"
    fi
    # Refuse any remaining exact references (including a mixed/default profile).
    python3 - "$ROOT/jdk-$major" "$BIN" "$PROFILE" <<'PY'
import os, sys
from pathlib import Path
home, bindir, profile = sys.argv[1:]
for c in ('java', 'javac', 'jar', 'keytool', 'jshell'):
    p = Path(bindir, c)
    if p.is_symlink() and os.readlink(p) == home + '/bin/' + c:
        sys.exit('仍有受管链接引用目标，拒绝删除')
p = Path(profile)
if p.is_file() and ('export JAVA_HOME="' + home + '"') in p.read_text():
    sys.exit('profile 仍引用目标，拒绝删除')
PY
    rm -rf -- "$ROOT/jdk-$major"
    rm -f -- "$MARK_ROOT/hanyuxin-java-$major.installed"
  fi
  printf '完成: %s Java %s\n' "$action" "$major"
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then java_manage_main "$@"; fi
