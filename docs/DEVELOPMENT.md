# 软件商店脚本开发文档（jiaoben 分支）

> 适用对象：`cnb.cool/hanyuxin/panel` 仓库 **jiaoben 分支**（软件商店官方脚本仓库）的脚本应用开发者。
> 本文档与面板当前执行引擎（`internal/modules/appstore/scripts.go`）行为一致，取代旧版
> 「`{{占位符}}` 替换」时代文档——该传参机制已废弃，参数一律走 `PANEL_PARAM_*` 环境变量。
> 整理日期：2026-12-09，基线 commit `afd3605a`。

---

## 0. TL;DR：三步新增一个脚本应用

```bash
git switch jiaoben                                    # 检出脚本分支
$EDITOR scripts/my-app.sh                             # 1. 写脚本（文件名 = key）
$EDITOR catalog.json                                  # 2. apps 数组登记（script 填 raw 直链）
bash -n scripts/my-app.sh && git push origin jiaoben  # 3. 语法检查 + 推送，push 即生效
```

推送后面板任一途径生效：商店「应用源刷新」按钮 / 面板重启 / 每 6 小时定时刷新。

---

## 1. 仓库定位与生效机制

### 1.1 完整链路

```
jiaoben 分支（唯一真源：catalog.json + scripts/*.sh）
  │  git push origin jiaoben
  ▼
面板「软件商店」应用源（内置默认源，URL 见下）
  │  拉取清单 → 校验（key/params/kind）→ 缓存（sources.cache）
  │  同时后台物化脚本包：data/appstore/scripts/<key>/{install.sh, meta.json}
  ▼
商店出现脚本应用 → 用户填参数 → 安装
  │  执行的是「已验证快照字节」，不从 URL 现拉（见 4.4）
  ▼
bash 执行（参数走 PANEL_PARAM_* 环境变量）→ 日志 data/appstore/scripts/<实例>.sh.log
```

### 1.2 默认应用源地址

```
https://cnb.cool/hanyuxin/panel/-/git/raw/jiaoben/catalog.json
```

### 1.3 CNB raw 直链规则（重要）

- 通用形式：`https://cnb.cool/<所有者>/<仓库>/-/git/raw/<分支>/<文件路径>`
- 非默认分支同样可用（2026-11-21 实测），jiaoben 分支无需合并回 main。
- **必须用 raw 直链，禁止网页 blob 地址**——面板对脚本下载做 HTML 检测，返回网页会被
  拒绝并报「该地址返回的是网页而非脚本文件」。

---

## 2. 三种应用形态选型

| kind | 适用场景 | 载体 | 参数注入方式 |
|---|---|---|---|
| `script` | 任意 bash 能完成的安装/配置/运维动作（本文重点） | `scripts/<key>.sh` | `PANEL_PARAM_*` 环境变量 |
| `compose` | 单/多容器 Docker 应用（宿主机需已装 Docker） | 清单内嵌 compose YAML | `{{参数}}` 文本替换 |
| `native` | 官方二进制 + systemd 托管（如 DDNS-GO） | 清单内嵌 urls/binary/args | args/env 内 `{{参数}}` 替换 |

> ⚠️ `{{参数}}` 文本替换**只存在于 compose 与 native 形态**。script 形态不做任何替换，
> 脚本以原始字节执行，参数一律走环境变量（见第 4 章）。

---

## 3. 清单规范（catalog.json）

### 3.1 顶层格式与硬限制

```json
{ "apps": [ { ... }, { ... } ] }
```

裸数组 `[ {...} ]` 也可。面板硬限制（`catalog.go:27-32`）：

- 单清单 ≤ 1MB；应用数 ≤ 200；单参数下拉选项 ≤ 200；源总数 ≤ 20
- `key` 不得重复（多源合并时 key 先到先得，内置源排第一）

### 3.2 公共字段

| 字段 | 必填 | 说明 |
|---|---|---|
| `key` | ✓ | 全局唯一，规则 `^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$`（3-40 位小写字母/数字/短横线）。**发布后不可改**——面板按 key 关联已安装实例与脚本包目录 |
| `name` | ✓ | 显示名 |
| `desc` | ✓ | 一句话说明（商店列表展示；建议说明功能 + 是否幂等 + 系统残留与清理方式） |
| `kind` | ✓ | `script` / `compose` / `native` |
| `version` | 建议 | 语义化版本，逻辑变化时递增 |
| `category` | 可选 | 分类（前端聚合筛选），如 `运维工具` / `网络` / `运行环境` |
| `icon` | 可选 | emoji 或单字 |
| `params` | 可选 | 参数声明数组，安装时渲染表单 |

### 3.3 参数声明（params）

| 字段 | 必填 | 说明 |
|---|---|---|
| `key` | ✓ | 参数标识，规则 `^[a-z][a-z0-9_]{0,31}$`（snake_case）。**必须与脚本读取的 `PANEL_PARAM_<大写>` 一一对应** |
| `label` | ✓ | 表单标签 |
| `def` | 建议 | 默认值（字符串；空串 = 必填型参数，脚本内必须自检空值） |
| `required` | 可选 | 前端表单校验；**脚本内也应自检**（用户可绕过前端直接提交） |
| `options` | 可选 | 下拉选项数组：`["a","b"]`（label=value）或 `{"label":"显示名","value":"值"}`。安装时面板校验提交值必须命中其一，未命中返回 400 |

### 3.4 kind=script 专有字段

```json
{
  "key": "my-app",
  "name": "我的应用",
  "desc": "一句话说明（幂等；卸载应用不删服务，可用 xxx 命令清理）",
  "kind": "script",
  "version": "1.0.0",
  "script": "https://cnb.cool/hanyuxin/panel/-/git/raw/jiaoben/scripts/my-app.sh",
  "params": [
    { "key": "port", "label": "监听端口", "def": "8080", "required": true }
  ]
}
```

| 字段 | 说明 |
|---|---|
| `script` | **URL（推荐）**：指向本分支 `scripts/` 的 raw 直链，脚本更新无需改清单。**内嵌内容**：JSON 字符串里写完整 bash，改脚本要重发清单，仅适合极短一次性脚本 |
| `script_sha256` | 可选发布内容摘要（64 位 hex）。物化脚本包时校验，不匹配拒绝——**建议填写**，锁住脚本内容 |
| `versions_url` | 可选动态版本：镜像站目录页 URL，面板解析数字子目录（`href="21/"` 形态）为版本下拉 |
| `versions_param` | 与 `versions_url` 配套：用户选中版本注入的参数 key（须已在 params 声明）。该参数静态 options 仅作镜像拉取失败兜底 |

参考现网条目：`java-env`（动态版本）、`disk-mount`（显式授权参数）。

---

## 4. 脚本执行环境（写脚本前必读）

以下均为面板执行引擎（`internal/modules/appstore/scripts.go`）的**实际行为**。

### 4.1 参数注入：PANEL_PARAM_* 环境变量

安装时面板把每个参数注入为环境变量，变量名 = `PANEL_PARAM_` + 参数 key 大写：

| 清单参数 key | 脚本内读取 |
|---|---|
| `port` | `$PANEL_PARAM_PORT` |
| `mount_point` | `$PANEL_PARAM_MOUNT_POINT` |
| `admin_pass` | `$PANEL_PARAM_ADMIN_PASS` |

脚本内标准读取方式（带默认值 + 必填自检）：

```bash
PORT=${PANEL_PARAM_PORT:-8080}
ADMIN_PASS=${PANEL_PARAM_ADMIN_PASS:-}
[ -n "$ADMIN_PASS" ] || { echo '错误: 请填写参数 admin_pass'; exit 1; }
```

**参数是数据，不是代码**：走环境变量而非拼进脚本源码，值可含任意字符（引号/空格/换行），
不要把参数值放进 `eval`、`sh -c` 或单引号拼接。

### 4.2 注入的其他变量

| 变量 | 说明 |
|---|---|
| `PANEL_APP_NAME` | 实例名（3-40 位小写字母数字短横线） |
| `PANEL_INFO_FILE` | 凭据回显通道文件路径（见 4.6） |

### 4.3 环境剥离（安全机制）

执行前面板会从继承环境中**剥掉**：所有 `PANEL_*` 前缀变量、`BASH_ENV`、`ENV`、
`SHELLOPTS`、`BASHOPTS`（防陈旧环境注入面板参数或 Bash 启动钩子）。脚本不能依赖
继承的 `PANEL_*` 变量。

### 4.4 快照机制：执行的是已验证字节

- 清单刷新时面板把脚本下载并固化为**不可变快照**（按内容 SHA256 索引）；
  安装时执行快照字节，不从 URL 现拉、不做任何替换（`scripts.go:406`）。
- 清单声明了 `script_sha256` 时校验内容摘要，不匹配拒绝物化。
- 含义：**改脚本 = push 后等面板刷新源物化**，新安装即用新脚本；已安装实例不受影响
  （要升级实例 = 卸载后重装）。

### 4.5 执行约束

| 项 | 行为 |
|---|---|
| 解释器 | `bash <脚本>`，cwd = 面板创建的临时目录（脚本别依赖 cwd，用绝对路径） |
| 限时 | 30 分钟，超时判失败并杀进程 |
| 日志 | stdout+stderr 全量写 `data/appstore/scripts/<实例>.sh.log`（0600）；失败时错误消息回显日志尾部 300 字符 |
| 凭据掩码 | 日志中凭据值自动替换 `[REDACTED]`（含多行值与 JSON 转义形态）；`PANEL_INFO_*` 行整体过滤 |
| 权限 | 脚本以面板进程用户（通常 root）执行 |

### 4.6 凭据回显：PANEL_INFO_FILE 通道

装完需要让用户拿到登录地址/账号/密码（如管理后台）时，**不要 echo 凭据**（会留日志），
写 JSON 到 `$PANEL_INFO_FILE`（≤64KiB），面板提取后进商店「登录信息」：

```bash
[ -n "${PANEL_INFO_FILE:-}" ] && printf '%s\n' "{\"URL\":\"http://127.0.0.1:${PORT}\",\"USER\":\"admin\",\"PASS\":\"${ADMIN_PASS}\",\"PORTS\":\"${PORT}\"}" > "$PANEL_INFO_FILE"
```

四键约定（`scripts.go:481`）：

| 键 | 含义 |
|---|---|
| `URL` | 访问地址（面板展示为可点链接） |
| `USER` / `PASS` | 登录账号/密码 |
| `PORTS` | 需防火墙放行的端口，逗号分隔（如 `80,443,8080`）；面板安装后自动放行 |

写法要求：文件只能新建不覆盖符号链接、0600 权限（参考 `bind-dns-panel.sh` 的
`bind_credentials()`，用 python3 做所有权/权限断言后再写）。

---

## 5. 脚本编写规范

### 5.1 硬性要求

1. **bash + `set -euo pipefail`**：任何一步非 0 = 安装失败。出错前先 `echo` 上下文。
2. **幂等**：重复执行不破坏系统（重装/升级会原样重跑）。已装即跳过（检测目标目录/
   服务/标记文件），参考 `java-env.sh` 的 `java_owned` + `java_validate`。
3. **显式边界校验**：端口 1-65535、路径白名单前缀、枚举值 case 白名单，非法立即失败。
   参考 `java-env.sh`：`java_major_ok`（正则 + 数值下限）、`set_default` 仅允许 0/1。
4. **危险操作必须显式授权参数**：格式化/删除/覆盖数据类操作，必须在清单里声明独立的
   授权参数（如 `disk-mount` 的 `format`），脚本默认拒绝，授权值 + 确认空闲双重把关。
5. **只依赖已装工具**：工具检查放最前（`command -v`）；**python3 等解释器依赖必须放
   工具检查之后使用**——否则目标机缺 python3 时先报 python 错误而非友好提示
   （iRedMail 上线教训）。
6. **关键步骤输出留痕**：`echo "==> 步骤说明"`，方便从日志排障。

### 5.2 推荐骨架（现网脚本风格提炼）

```bash
#!/bin/bash
# <应用名>：<一句话说明>（幂等）
set -euo pipefail
umask 077

fail() { printf '错误: %s\n' "$*" >&2; exit 1; }

# ---- 1. 参数读取与校验（最前） ----
PORT=${PANEL_PARAM_PORT:-}
ADMIN_PASS=${PANEL_PARAM_ADMIN_PASS:-}
[[ $PORT =~ ^[0-9]+$ ]] && [ "$PORT" -ge 1 ] && [ "$PORT" -le 65535 ] \
  || fail '参数 port 无效（1-65535）'
[ -n "$ADMIN_PASS" ] || fail '请填写参数 admin_pass'

# ---- 2. 工具/环境检查（python3 等依赖放这里之后） ----
for t in curl tar systemctl; do
  command -v "$t" >/dev/null || fail "缺少 $t"
done

# ---- 3. 并发防护 + 临时目录（多实例同时装不互踩） ----
exec 9>/run/lock/hanyuxin-my-app.lock
flock -n 9 || fail '其他安装/管理任务正在执行'
WORK=$(mktemp -d /tmp/my-app.XXXXXX)
trap 'rm -rf -- "$WORK"' EXIT

# ---- 4. 幂等短路 ----
if systemctl is-active --quiet my-app 2>/dev/null; then
  echo '==> 已安装且在运行，跳过'
  exit 0
fi

# ---- 5. 下载（镜像轮试 + SHA256 校验，见 5.3） ----
# fetch_verified "$WORK/pkg" "sha256hex"

# ---- 6. 安装动作（systemd 托管、独立配置文件） ----
# install -m 0755 "$WORK/pkg" /opt/my-app/my-app
# systemd 单元写 /etc/systemd/system/my-app.service（勿改发行版原有文件）

# ---- 7. 防火墙放行 + 凭据回显 ----
# open_firewall "$PORT"
# [ -n "${PANEL_INFO_FILE:-}" ] && printf '%s' "{...}" > "$PANEL_INFO_FILE"

echo '==> 完成'
```

### 5.3 下载策略：镜像轮试 + SHA256 强校验

国内直连 GitHub 不稳定，统一走「国内镜像/加速前缀轮试 → 官方直链兜底」，**每个来源
下载后都用预先固定的 SHA256 强校验**（摘要取自官方 Release API digest，写死在脚本里）：

```bash
MIRRORS=(
  "https://ghfast.top/https://github.com/foo/bar/releases/download/v1.0/pkg.tgz"
  "https://ghproxy.net/https://github.com/foo/bar/releases/download/v1.0/pkg.tgz"
  "https://mirror.ghproxy.com/https://github.com/foo/bar/releases/download/v1.0/pkg.tgz"
  "https://gh.llkk.cc/https://github.com/foo/bar/releases/download/v1.0/pkg.tgz"
  "https://github.com/foo/bar/releases/download/v1.0/pkg.tgz"
)
SHA256="<官方 digest，写死>"
fetch_verified() {
  local out=$1
  for url in "${MIRRORS[@]}"; do
    echo "==> 尝试 $url"
    curl -fsSL --connect-timeout 8 -o "$out" "$url" || continue
    echo "$SHA256  $out" | sha256sum -c --status 2>/dev/null && { echo "  校验通过"; return 0; }
    echo "  SHA256 不匹配，换下一来源"; rm -f -- "$out"
  done
  fail '所有下载来源均失败'
}
```

现网参考：`java-env.sh`（清华 Temurin → 华为云 → adoptium 官方兜底，逐来源 SHA256）。

### 5.4 系统配置与防火墙

- 系统级配置写**独立文件**（`/etc/profile.d/hanyuxin-java.sh`、`/etc/sysctl.d/99-<key>.conf`），
  不要覆盖发行版原有文件，便于排查与卸载。
- 防火墙幂等放行（ufw / firewalld 二选一探测），同时 echo 提醒云服务器安全组需自行放行：

```bash
if command -v ufw >/dev/null && ufw status active >/dev/null 2>&1; then
  ufw allow "$PORT/tcp" >/dev/null || true
elif command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
  firewall-cmd --permanent --add-port="$PORT/tcp" >/dev/null || true
  firewall-cmd --reload >/dev/null || true
fi
```

### 5.5 卸载语义（务必写进 desc）

- 面板「卸载」脚本应用 = 删除实例记录 + 脚本包与日志，**不会反向执行清理**。
- 脚本产生的服务、文件、cron 等残留由用户自行负责：用标记文件（如
  `/var/lib/hanyuxin-<key>.installed`）记录安装痕迹，`desc` 如实说明残留与清理方式。
- 重装同名实例会重新执行脚本——幂等才能安全重跑。

### 5.6 其他红线

- 不要 `curl | bash` 执行不可信第三方脚本；下载物必须校验完整性（见 5.3）。
- 不要把凭据 echo 到日志、写进公共可读文件（凭据只走 `PANEL_INFO_FILE`，见 4.6）。
- 脚本内容 ≤ 1MB（自定义脚本包上限，仓库脚本同样遵守）。
- 文件名建议与清单 `key` 一致：小写字母数字短横线 + `.sh`。

---

## 6. 操作手册

### 6.1 新增脚本应用

1. `git switch jiaoben`（或单独检出该分支工作区）。
2. 写 `scripts/<key>.sh`，按第 5 章规范。
3. `catalog.json` 的 `apps` 数组追加登记（`script` 填 raw 直链，建议带 `script_sha256`；
   `params` 与脚本读取的 `PANEL_PARAM_*` 一一对应）。
4. 本地自测（见 6.3）。
5. `git push origin jiaoben` → 面板「应用源刷新」→ 商店验证 → 真机安装。

### 6.2 更新已有脚本

1. 改 `scripts/<key>.sh`（URL 不变，清单无需动）；逻辑/参数变化时递增 `version`，
   有 `script_sha256` 则同步更新为新的摘要。
2. push。面板刷新源后**新安装**即用新脚本。
3. 已安装实例不受清单更新影响（快照已固化）；升级实例 = 卸载后重装。

### 6.3 本地自测

```bash
bash -n scripts/my-app.sh                          # 语法检查
shellcheck scripts/my-app.sh                       # 如装有 shellcheck
PANEL_PARAM_PORT=8080 PANEL_PARAM_ADMIN_PASS=x bash scripts/my-app.sh   # 模拟面板传参
PANEL_PARAM_PORT=8080 PANEL_PARAM_ADMIN_PASS=x bash scripts/my-app.sh   # 再跑一遍验证幂等
PANEL_PARAM_PORT=8080 bash scripts/my-app.sh       # 缺必填参数应友好报错
```

同时核对清单：`params` 的 key 与脚本内 `PANEL_PARAM_` 引用一一对应（多一个少一个都算错）；
`python3 -m json.tool catalog.json` 校验 JSON。

---

## 7. 发布 checklist

- [ ] `key` 合规、不与现有应用重复；**发布后不再改 key**
- [ ] `bash -n` 通过；模拟传参跑通主流程 + 二跑幂等 + 缺参友好报错
- [ ] 必填参数脚本内显式自检；枚举参数白名单校验
- [ ] 工具检查在最前，python3 等解释器依赖在工具检查之后
- [ ] 下载走镜像轮试 + 官方兜底 + 写死 SHA256 逐来源校验
- [ ] 危险操作有独立显式授权参数，默认拒绝
- [ ] 凭据只写 `PANEL_INFO_FILE`，日志无明文凭据
- [ ] 系统配置写独立文件，防火墙幂等放行 + 云安全组提示
- [ ] 清单 `params` 与脚本 `PANEL_PARAM_*` 一一对应；`desc` 说明功能/幂等/残留
- [ ] `script` 为 raw 直链，curl 能拿到 bash 内容；建议带 `script_sha256`
- [ ] `python -m json.tool catalog.json` 通过

---

## 8. 排错 FAQ

**Q1：面板刷新源报 `HTTP 404`**
清单 URL 分支/路径写错。`curl -I https://cnb.cool/hanyuxin/panel/-/git/raw/jiaoben/catalog.json`
应返回 200。

**Q2：报 `清单 JSON 解析失败`**
catalog.json 语法错误（尾逗号、中文引号、注释混入）。`python -m json.tool` 校验。

**Q3：报 `应用 key 重复` / `kind 非法` / `参数 key 非法或重复`**
按面板校验规则（3.1/3.2/3.3）逐条修清单。参数 key 必须 `^[a-z][a-z0-9_]{0,31}$`。

**Q4：报 `脚本下载失败: HTTP 404`**
清单 `script` URL 与脚本实际分支/路径不一致。push 后 curl 确认 raw 直链 200。

**Q5：报「该地址返回的是网页而非脚本文件」**
`script` 用了网页 blob 地址，改 raw 直链（1.3）。

**Q6：报「脚本未绑定已验证快照，请刷新商店后重新选择」**
清单刷新后脚本包尚未物化完成（刷新是后台异步物化）。稍等重试，或重新点「应用源刷新」。

**Q7：脚本里参数是空的**
参数没走到 `PANEL_PARAM_` 环境变量：检查清单 `params` 是否声明、脚本内变量名大写
转换是否正确（`mount_point` → `PANEL_PARAM_MOUNT_POINT`）。必填参数脚本内自检空值。

**Q8：安装失败，错误只显示最后一截**
完整日志在服务器 `data/appstore/scripts/<实例>.sh.log`，商店「脚本应用」可查看。

**Q9：清单更新了商店里没出现**
点「应用源刷新」/重启面板/等 6 小时定时刷新；`git ls-remote origin jiaoben` 比对
远端最新 commit 确认 push 成功。

**Q10：脚本执行超时**
单次安装限时 30 分钟。大文件下载多来源轮试时注意 `--connect-timeout` 不要过长，
失败快速切换下一来源。

---

## 附：现网脚本参考索引

| 脚本 | 可借鉴的模式 |
|---|---|
| `scripts/java-env.sh` | 多来源轮试 + SHA256 强校验；flock 并发防护；幂等（`java_owned`/`java_validate`）；trap 清理临时目录 |
| `scripts/disk-mount.sh` | 危险操作显式授权（format）；边界校验（设备存在性/挂载点）；fstab 备份写入 |
| `scripts/bind-dns-panel.sh` | `PANEL_INFO_FILE` 凭据通道标准写法（python3 所有权/权限断言） |
| `scripts/java-env-manage.sh` | 枚举动作参数（action 下拉）+ 动作分发；卸载默认时自动回退 || `scripts/pmail.sh` | 加速前缀轮试（`PMAIL_DL_MIRRORS`，含官方直链兜底空前缀）+ 官方 digest 固定 SHA256（分架构摘要）；systemd 托管 + 端口放行 + 服务验证 |
| `scripts/iredmail.sh` | 安装前强制环境检测（发行版/内存/磁盘/FQDN/冲突组件/端口，不带病安装）；官方安装器 `AUTO_*` 非交互部署；不重写防火墙规则防面板端口失联 |