#!/bin/bash
# Java 环境管理：列出/切换系统默认/卸载本机多个 JDK（配合「Java 运行环境」应用；幂等）
# 用法：面板软件商店安装，参数见 catalog.json
set -e

# ---- 参数自检：必填参数为空 / 占位符未被替换（清单漏声明）时立即失败 ----
ACTION="{{action}}"
if [ -z "$ACTION" ] || [ "$ACTION" = "{{action}}" ]; then
  echo "错误: 请填写参数 action（或清单 params 漏声明）"; exit 1
fi
case "$ACTION" in
  list|set-default|remove) ;;
  *) echo "错误: action 仅支持 list/set-default/remove"; exit 1 ;;
esac

JAVA_MAJOR="{{java_major}}"
case "$ACTION" in
  set-default|remove)
    if [ -z "$JAVA_MAJOR" ] || [ "$JAVA_MAJOR" = "{{java_major}}" ]; then
      echo "错误: 切换默认/卸载需填写目标 Java 大版本（可先执行 list 查看已安装版本）"; exit 1
    fi
    case "$JAVA_MAJOR" in
      *[!0-9]*) echo "错误: java_major 需为数字大版本，如 21"; exit 1 ;;
    esac
    ;;
esac

if [ "$(id -u)" != "0" ]; then
  echo "错误: 需以 root 执行（面板默认以 root 运行脚本，请勿手工降权执行）"
  exit 1
fi

echo "==> 实例: ${PANEL_APP_NAME:-unknown}（动作=$ACTION）"

INSTALL_ROOT="/opt/java"
PROFILE="/etc/profile.d/hanyuxin-java.sh"
MARK_PREFIX="/var/lib/hanyuxin-java-"
LINKS="java javac jar keytool jshell"

# 当前默认 JAVA_HOME（优先读 profile 文件；无 profile 时从 java 软链实际指向推导）
current_home() {
  if [ -f "$PROFILE" ] && grep -q '^export JAVA_HOME=' "$PROFILE"; then
    sed -n 's/^export JAVA_HOME="\(.*\)"$/\1/p' "$PROFILE" | head -n 1
  elif command -v java >/dev/null 2>&1; then
    dirname "$(dirname "$(readlink -f "$(command -v java)")")"
  else
    echo ""
  fi
}

# 列出 /opt/java 下托管的 JDK 目录名（jdk-<数字>，按版本升序）
list_installed() {
  local d
  for d in "$INSTALL_ROOT"/jdk-*; do
    [ -d "$d" ] || continue
    case "$(basename "$d")" in
      jdk-[0-9]*) echo "$(basename "$d")" ;;
    esac
  done | sort -V
}

# ---- 动作一：列出已安装版本 ----
if [ "$ACTION" = "list" ]; then
  CUR=$(current_home)
  echo "==> $INSTALL_ROOT 下已安装的 JDK："
  found=0
  for d in $(list_installed); do
    found=1
    dir="$INSTALL_ROOT/$d"
    if ! ver=$("$dir/bin/java" -version 2>&1 | head -n 1 | sed 's/^[[:space:]]*//'); then
      ver="（损坏或未完成安装）"
    fi
    if [ "$dir" = "$CUR" ]; then
      echo "  $d  $ver  ←系统默认"
    else
      echo "  $d  $ver"
    fi
  done
  if [ "$found" = "0" ]; then
    echo "  （无托管 JDK。发行版仓库安装的 java: $(command -v java 2>/dev/null || echo '未安装')）"
  fi
  if [ -n "$CUR" ]; then
    echo "==> 当前默认 JAVA_HOME: $CUR"
  else
    echo "==> 当前未配置系统默认 java"
  fi
  exit 0
fi

TARGET_DIR="$INSTALL_ROOT/jdk-$JAVA_MAJOR"

# ---- 动作二：切换系统默认到指定大版本 ----
if [ "$ACTION" = "set-default" ]; then
  if [ ! -x "$TARGET_DIR/bin/java" ]; then
    echo "错误: 未找到 $TARGET_DIR/bin/java（请先用「Java 运行环境」安装该版本；执行 list 可查看已安装版本）"
    exit 1
  fi
  echo "==> 切换系统默认到 Java $JAVA_MAJOR（$TARGET_DIR）"
  for b in $LINKS; do
    if [ -e "$TARGET_DIR/bin/$b" ]; then
      ln -sfn "$TARGET_DIR/bin/$b" "/usr/local/bin/$b"
    fi
  done
  cat > "$PROFILE" <<EOF
export JAVA_HOME="$TARGET_DIR"
export PATH="\$JAVA_HOME/bin:\$PATH"
EOF
  chmod 644 "$PROFILE"
  "$TARGET_DIR/bin/java" -version 2>&1 | head -n 1 | sed 's/^/    /'
  echo "==> 完成：JAVA_HOME=$TARGET_DIR（重新登录 shell 或 source $PROFILE 后生效）"
  exit 0
fi

# ---- 动作三：卸载指定大版本 ----
if [ "$ACTION" = "remove" ]; then
  if [ ! -d "$TARGET_DIR" ]; then
    echo "错误: 未找到 $TARGET_DIR，无需卸载（执行 list 可查看已安装版本）"
    exit 1
  fi
  CUR=$(current_home)
  IS_DEFAULT=0
  if [ "$CUR" = "$TARGET_DIR" ]; then
    IS_DEFAULT=1
  fi
  echo "==> 卸载 $TARGET_DIR"
  rm -rf "$TARGET_DIR"
  rm -f "${MARK_PREFIX}$JAVA_MAJOR.installed"
  if [ "$IS_DEFAULT" = "1" ]; then
    # 被卸载的是系统默认：自动回退到剩余的最新版本；无剩余则清理软链与 profile
    REST=""
    for d in $(list_installed); do
      if [ -x "$INSTALL_ROOT/$d/bin/java" ]; then
        REST="$d"
      fi
    done
    if [ -n "$REST" ]; then
      NEW_DIR="$INSTALL_ROOT/$REST"
      echo "==> 默认 java 已卸载，自动回退到 $REST"
      for b in $LINKS; do
        if [ -e "$NEW_DIR/bin/$b" ]; then
          ln -sfn "$NEW_DIR/bin/$b" "/usr/local/bin/$b"
        fi
      done
      cat > "$PROFILE" <<EOF
export JAVA_HOME="$NEW_DIR"
export PATH="\$JAVA_HOME/bin:\$PATH"
EOF
      chmod 644 "$PROFILE"
      echo "    JAVA_HOME=$NEW_DIR"
    else
      echo "==> 无剩余托管 JDK，清理软链与 profile"
      for b in $LINKS; do
        if [ -L "/usr/local/bin/$b" ] && readlink "/usr/local/bin/$b" | grep -q "jdk-$JAVA_MAJOR"; then
          rm -f "/usr/local/bin/$b"
        fi
      done
      rm -f "$PROFILE"
      echo "    已移除指向 jdk-$JAVA_MAJOR 的软链与 $PROFILE"
      if command -v java >/dev/null 2>&1; then
        echo "    系统仍有发行版仓库安装的 java: $(readlink -f "$(command -v java)")"
      fi
    fi
  fi
  echo "==> 完成：Java $JAVA_MAJOR 已卸载"
  exit 0
fi
