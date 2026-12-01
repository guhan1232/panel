#!/bin/bash
# Java 运行环境（OpenJDK/JDK）：清华 Temurin 镜像优先 → 华为云通用构建回退 → 发行版仓库兜底（幂等）
# 用法：面板软件商店安装，参数见 catalog.json
set -e

# ---- 参数自检：必填参数为空 / 占位符未被替换（清单漏声明）时立即失败 ----
JAVA_MAJOR="{{java_major}}"
if [ -z "$JAVA_MAJOR" ] || [ "$JAVA_MAJOR" = "{{java_major}}" ]; then
  echo "错误: 请填写参数 java_major（或清单 params 漏声明）"; exit 1
fi
case "$JAVA_MAJOR" in
  *[!0-9]*) echo "错误: java_major 需为数字大版本，如 8/11/17/21/25"; exit 1 ;;
esac
if [ "$JAVA_MAJOR" -lt 8 ]; then
  echo "错误: 暂不支持 Java $JAVA_MAJOR（请选择 8/11/17/21/22/23/24/25）"; exit 1
fi

SET_DEFAULT="{{set_default}}"
if [ -z "$SET_DEFAULT" ] || [ "$SET_DEFAULT" = "{{set_default}}" ]; then
  SET_DEFAULT="1"
fi
case "$SET_DEFAULT" in
  1|true|yes)  SET_DEFAULT="1" ;;
  0|false|no)  SET_DEFAULT="0" ;;
  *) echo "错误: set_default 仅支持 1（设默认）或 0（不设默认）"; exit 1 ;;
esac

echo "==> 实例: ${PANEL_APP_NAME:-unknown}（Java $JAVA_MAJOR，安装于 $(uname -m)）"

if [ "$(id -u)" != "0" ]; then
  echo "错误: 需以 root 执行（面板默认以 root 运行脚本，请勿手工降权执行）"
  exit 1
fi

# ---- 架构识别（厂商命名与面板运行时管理一致）----
ARCH=$(uname -m)
case "$ARCH" in
  x86_64|amd64)  VENDOR="x64" ;;
  aarch64|arm64) VENDOR="aarch64" ;;
  *) echo "错误: 不支持的 CPU 架构: $ARCH"; exit 1 ;;
esac

INSTALL_ROOT="/opt/java"
TARGET_DIR="$INSTALL_ROOT/jdk-$JAVA_MAJOR"
MARK="/var/lib/hanyuxin-java-$JAVA_MAJOR.installed"

# ---- 来源一：清华 Adoptium（Temurin）镜像 ----
try_tuna() {
  local out="$1" html file
  html=$(curl -fsSL --retry 2 --connect-timeout 20 "https://mirrors.tuna.tsinghua.edu.cn/Adoptium/${JAVA_MAJOR}/jdk/${VENDOR}/linux/" 2>/dev/null) || return 1
  file=$(echo "$html" | grep -oE "OpenJDK${JAVA_MAJOR}U-jdk_${VENDOR}_linux_hotspot_[0-9a-zA-Z._]+\.tar\.gz" | sort -Vu | tail -n 1)
  [ -n "$file" ] || return 1
  echo "==> 来源1 清华 Temurin 镜像: $file"
  curl -fSL --retry 3 --connect-timeout 30 -o "$out" "https://mirrors.tuna.tsinghua.edu.cn/Adoptium/${JAVA_MAJOR}/jdk/${VENDOR}/linux/${file}"
}

# ---- 来源二：华为云 OpenJDK 通用构建 ----
# 在目录列表中定位 linux-<VENDOR> 通用构建包；Java 8 目录嵌套一层（如 8u402/b06），下钻一层再找
find_huawei_file() {
  local url="$1" html f sub subf
  html=$(curl -fsSL --retry 2 --connect-timeout 20 "$url" 2>/dev/null) || return 1
  f=$(echo "$html" | grep -oE "openjdk-[0-9a-zA-Z._-]+_linux-${VENDOR}_bin\.tar\.gz" | sort -Vu | tail -n 1)
  if [ -n "$f" ]; then echo "$f"; return 0; fi
  sub=$(echo "$html" | grep -oE 'href="[^"]*"' | sed -E 's|href="([^"]*)"|\1|' | grep -E '^b?[0-9][0-9a-zA-Z._-]*/$' | tail -n 1 | sed 's|/$||')
  [ -n "$sub" ] || return 1
  subf=$(curl -fsSL --retry 2 --connect-timeout 20 "${url%/}/${sub}" 2>/dev/null | grep -oE "openjdk-[0-9a-zA-Z._-]+_linux-${VENDOR}_bin\.tar\.gz" | sort -Vu | tail -n 1)
  [ -n "$subf" ] || return 1
  echo "${sub}/${subf}"
}

try_huawei() {
  local out="$1" ver file
  ver=$(curl -fsSL --retry 2 --connect-timeout 20 "https://mirrors.huaweicloud.com/openjdk/" 2>/dev/null | grep -oE "href=\"${JAVA_MAJOR}[0-9a-zA-Z.]*/\"" | sed -E 's|href="([^"]*)"|\1|' | sort -Vu | tail -n 1)
  [ -n "$ver" ] || return 1
  ver="${ver%/}"
  file=$(find_huawei_file "https://mirrors.huaweicloud.com/openjdk/${ver}/") || return 1
  echo "==> 来源2 华为云 OpenJDK 镜像: openjdk/$ver/$file"
  curl -fSL --retry 3 --connect-timeout 30 -o "$out" "https://mirrors.huaweicloud.com/openjdk/${ver}/${file}"
}

# ---- 来源三：发行版仓库（apt/dnf/yum，版本可用性随发行版而异，作为兜底）----
try_distro() {
  local pkg
  if command -v apt-get >/dev/null 2>&1; then
    pkg="openjdk-${JAVA_MAJOR}-jdk-headless"
    echo "==> 来源3 发行版仓库（apt）: $pkg"
    export DEBIAN_FRONTEND=noninteractive
    apt-get update -y >/dev/null 2>&1 || true
    apt-get install -y "$pkg"
  elif command -v dnf >/dev/null 2>&1; then
    pkg="java-${JAVA_MAJOR}-openjdk-devel"
    if [ "$JAVA_MAJOR" = "8" ]; then pkg="java-1.8.0-openjdk-devel"; fi
    echo "==> 来源3 发行版仓库（dnf）: $pkg"
    dnf install -y "$pkg"
  elif command -v yum >/dev/null 2>&1; then
    pkg="java-${JAVA_MAJOR}-openjdk-devel"
    if [ "$JAVA_MAJOR" = "8" ]; then pkg="java-1.8.0-openjdk-devel"; fi
    echo "==> 来源3 发行版仓库（yum）: $pkg"
    yum install -y "$pkg"
  else
    echo "错误: 未发现 apt-get/dnf/yum，无法从发行版仓库安装"
    return 1
  fi
}

# ---- 安装主流程（幂等：同大版本已装直接跳过下载）----
SRC_USED=""
INSTALLED_DIR=""
DISTRO_MODE="0"
if [ -x "$TARGET_DIR/bin/java" ]; then
  echo "==> 已存在 $TARGET_DIR，跳过下载（幂等）"
  "$TARGET_DIR/bin/java" -version 2>&1 | head -n 1 | sed 's/^/    /'
  INSTALLED_DIR="$TARGET_DIR"
  SRC_USED="已安装"
else
  mkdir -p "$INSTALL_ROOT" /var/lib
  TMP_TAR=$(mktemp /tmp/hanyuxin-jdk.XXXXXX.tar.gz)
  if try_tuna "$TMP_TAR"; then
    SRC_USED="清华 Temurin 镜像"
  elif try_huawei "$TMP_TAR"; then
    SRC_USED="华为云 OpenJDK 镜像"
  elif try_distro; then
    SRC_USED="发行版仓库"
    DISTRO_MODE="1"
  else
    rm -f "$TMP_TAR"
    echo "错误: 清华/华为云镜像与发行版仓库均安装失败，请检查网络或更换大版本后重试"
    exit 1
  fi
  if [ "$DISTRO_MODE" = "1" ]; then
    rm -f "$TMP_TAR"
  else
    echo "==> 解压到 $INSTALL_ROOT"
    tar -xzf "$TMP_TAR" -C "$INSTALL_ROOT"
    TOP_DIR=$(tar -tzf "$TMP_TAR" | head -n 1 | cut -d/ -f1)
    rm -f "$TMP_TAR"
    if [ -z "$TOP_DIR" ] || [ ! -d "$INSTALL_ROOT/$TOP_DIR" ]; then
      echo "错误: 压缩包解压异常（顶层目录: $TOP_DIR）"
      exit 1
    fi
    rm -rf "$TARGET_DIR"
    mv "$INSTALL_ROOT/$TOP_DIR" "$TARGET_DIR"
    INSTALLED_DIR="$TARGET_DIR"
  fi
fi

# ---- 默认化：软链常用命令 + 写 JAVA_HOME（仅 set_default=1 时）----
JAVA_HOME_FINAL=""
if [ "$SET_DEFAULT" = "1" ]; then
  if [ -n "$INSTALLED_DIR" ]; then
    echo "==> 软链系统默认命令（/usr/local/bin）"
    for b in java javac jar keytool jshell; do
      if [ -e "$INSTALLED_DIR/bin/$b" ]; then
        ln -sfn "$INSTALLED_DIR/bin/$b" "/usr/local/bin/$b"
      fi
    done
    JAVA_HOME_FINAL="$INSTALLED_DIR"
  elif command -v java >/dev/null 2>&1; then
    # 发行版仓库安装：从 java 实际路径推导 JAVA_HOME
    JAVA_HOME_FINAL=$(dirname "$(dirname "$(readlink -f "$(command -v java)")")")
  fi
  if [ -n "$JAVA_HOME_FINAL" ]; then
    echo "==> 写入 /etc/profile.d/hanyuxin-java.sh（JAVA_HOME=$JAVA_HOME_FINAL）"
    cat > /etc/profile.d/hanyuxin-java.sh <<EOF
export JAVA_HOME="$JAVA_HOME_FINAL"
export PATH="\$JAVA_HOME/bin:\$PATH"
EOF
    chmod 644 /etc/profile.d/hanyuxin-java.sh
  fi
else
  if [ -n "$INSTALLED_DIR" ]; then
    echo "==> 未设为默认：请直接使用 $INSTALLED_DIR/bin/java 或自行配置 JAVA_HOME"
  fi
fi

# ---- 留痕与验证 ----
echo "$(date '+%F %T') installed java $JAVA_MAJOR (src=$SRC_USED)" > "$MARK"

echo "==> 验证 java -version"
if [ -n "$INSTALLED_DIR" ]; then
  "$INSTALLED_DIR/bin/java" -version
else
  java -version
fi

echo "==> 完成：来源=$SRC_USED"
if [ -n "$INSTALLED_DIR" ]; then
  echo "    安装目录: $INSTALLED_DIR"
fi
if [ "$SET_DEFAULT" = "1" ] && [ -n "$JAVA_HOME_FINAL" ]; then
  echo "    JAVA_HOME: $JAVA_HOME_FINAL（重新登录 shell 或 source /etc/profile.d/hanyuxin-java.sh 后生效）"
fi
echo "    提示: 卸载本应用不会自动删除安装文件/软链/profile；发行版方式安装的请用包管理器卸载"
