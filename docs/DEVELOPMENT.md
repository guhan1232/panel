# 寒语馨面板 · 脚本仓库开发文档

> 本仓库 `jiaoben` 分支是寒语馨面板「软件商店」的**官方脚本仓库**：独立、干净、只包含
> 开发文档 + 应用清单 + 安装脚本。面板从这里拉取清单，实现脚本更新与补充安装应用；
> **push 即生效**，无需合并回 main。

## 1. 仓库定位与拉取机制

### 1.1 整体链路

```
本仓库 jiaoben 分支（唯一真源）
  │  catalog.json 登记应用 + scripts/*.sh 安装脚本
  │  git push origin jiaoben
  ▼
面板「软件商店」应用源（默认内置源，URL 见下）
  │  拉取清单 → 校验 → 缓存进面板设置（sources.cache）
  │  获取途径：商店「应用源刷新」按钮 / 面板重启自动刷新 / 每 6 小时定时自动刷新
  ▼
商店「可安装软件」出现脚本应用 → 用户填参数 → 一键安装
  │  安装时按 script 字段 URL 下载脚本（非清单缓存），渲染 {{参数}} 后落盘执行
  ▼
执行输出留痕 data/appstore/scripts/<实例>.sh.log，面板可查看
```

### 1.2 默认应用源地址（面板内置）

```
https://cnb.cool/hanyuxin/panel/-/git/raw/jiaoben/catalog.json
```

面板「软件商店 → 应用源」处可添加自建源、停用/刷新内置源（内置源不可删除）。

### 1.3 CNB raw 直链规则（重要）

- 通用形式：`https://cnb.cool/<所有者>/<仓库>/-/git/raw/<分支>/<文件路径>`
- **非默认分支同样可用**（2026-11-21 实测 `raw/jiaoben/...` 返回 200；早期文档
  「raw 仅默认分支生效」的结论有误，已纠正）。
- 因此本分支就是生效分支：**push 后面板刷新源即可拉到最新清单，新安装直接拉到最新脚本**。
- raw 必须用直链形式。面板对脚本下载做了 HTML 检测——如果 URL 返回的是网页（如用了
  网页版 blob 地址）会被拒绝，报「该地址返回的是网页而非脚本文件」。
- 注意区分：CNB **Releases JSON API** 需要 `Accept: application/json` 请求头，否则返回
  HTML——那是 Releases 接口的特性，与本仓库 raw 直链无关。

## 2. 目录结构

```
jiaoben 分支（根目录即仓库根）
├── README.md                 # 仓库简介与快速开始
├── catalog.json              # 应用清单（面板拉取的入口）
├── docs/
│   ├── DEVELOPMENT.md        # 本文档：规范 + 操作手册 + 排错
│   └── catalog.example.json  # 三种应用形态的完整清单示例
└── scripts/
    ├── disk-mount.sh         # 硬盘挂载与持久化
    ├── bind-dns-panel.sh     # BIND DNS 运维面板
    ├── java-env.sh           # Java 运行环境（OpenJDK 多版本安装）
    ├── java-env-manage.sh    # Java 环境管理（列出/切换默认/卸载）
    ├── pmail.sh              # PMail 轻量邮件服务器（镜像下载 + SHA256 校验 + Web 引导）
    └── iredmail.sh           # iRedMail 邮件套件（强制环境检测 + 官方安装器非交互部署）
```

> 实际可安装应用以 catalog.json 为准——除上述脚本外，DDNS-GO 以 `kind: "native"` 条目
> 直接定义在清单中（二进制 + systemd 托管，无需脚本）。

命名约束：脚本文件名建议与清单 `key` 一致，小写字母数字连字符，`<name>.sh`。

## 3. 清单规范（catalog.json）

### 3.1 顶层格式

两种格式均支持，推荐对象包装式：

```json
{ "apps": [ { ... }, { ... } ] }
```

裸数组 `[ { ... }, { ... } ]` 也可（面板自动兼容）。

### 3.2 公共字段

| 字段 | 必填 | 说明 |
|---|---|---|
| `key` | ✓ | 全局唯一标识。规则：`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$`，即 3-40 位小写字母/数字/短横线，字母或数字开头结尾。**发布后不要改 key**——面板按 key 关联已安装实例 |
| `name` | ✓ | 显示名 |
| `desc` | ✓ | 一句话说明（商店列表展示，建议说明功能 + 是否幂等 + 是否有系统残留） |
| `kind` | ✓ | `script`（本文档主角）/ `compose`（Docker 编排）/ `native`（原生二进制），见 3.4-3.6 |
| `version` | 建议 | 语义化版本，纯展示与管理预期用，面板不做强制 |
| `category` | 可选 | 分类（前端聚合筛选），如 `运维工具` / `网络` |
| `icon` | 可选 | 图标（emoji 或单字） |
| `params` | 可选 | 参数声明数组，安装时渲染表单，见 3.3 |

面板侧硬限制：单清单 ≤ 1MB；应用数 ≤ 200；`key` 不得重复。

### 3.3 参数声明（params）

| 字段 | 必填 | 说明 |
|---|---|---|
| `key` | ✓ | 参数标识，建议 `^[a-z][a-z0-9_]{0,32}$`（小写字母开头的 snake_case）。必须与脚本内的 `{{占位符}}` 完全一致 |
| `label` | ✓ | 表单标签 |
| `def` | 建议 | 默认值（字符串；空串表示必填型参数） |
| `required` | 可选 | 是否必填（前端表单校验；**脚本内也应自检**，见 4.3） |
| `options` | 可选 | 下拉选项数组（每项为字符串，等价 label=value；或对象 `{"label":"显示名","value":"值"}`）。声明后安装表单渲染为下拉框；安装时面板校验提交值必须命中其一，未命中返回 400（空值仍交由 required/脚本自检）。单参数上限 200 项 |

### 3.4 kind=script（安装脚本，本文档重点）

```json
{
  "key": "my-app",
  "name": "我的应用",
  "desc": "一句话说明（幂等）",
  "kind": "script",
  "version": "1.0.0",
  "script": "https://cnb.cool/hanyuxin/panel/-/git/raw/jiaoben/scripts/my-app.sh",
  "params": [
    { "key": "port", "label": "监听端口", "def": "8080", "required": true }
  ]
}
```

- `script` 字段二选一：
  - **URL**（推荐）：指向本分支 `scripts/` 的 raw 直链。脚本更新无需改清单（URL 不变）；
    清单里只需在逻辑变化时递增 `version`。
  - **内嵌完整 bash 内容**：JSON 字符串里写整个脚本。改一次脚本要重发清单，不推荐，
    仅适合极短的一次性脚本。

动态版本（可选，仅 kind=script）：

| 字段 | 必填 | 说明 |
|---|---|---|
| `versions_url` | 可选 | 镜像站目录页 URL（http(s)）。面板解析页面中数字子目录（`href="21/"` 形态）作为版本清单，安装抽屉展示实时版本下拉；示例：清华 Adoptium `https://mirrors.tuna.tsinghua.edu.cn/Adoptium/` |
| `versions_param` | 可选 | 与 `versions_url` 配套：用户选中版本注入的参数 key（须已在 `params` 声明），如 `java_major`。该参数自身的静态 `options` 仅作镜像拉取失败时的兜底——拉取成功时安装表单隐藏该参数、展示版本下拉；未选版本/拉取失败时按参数默认值安装 |

### 3.5 kind=compose（Docker 编排）

```json
{
  "key": "my-nginx",
  "name": "Nginx 容器",
  "desc": "单容器 Nginx",
  "kind": "compose",
  "version": "1.0",
  "params": [
    { "key": "port", "label": "宿主机端口", "def": "8088", "required": true }
  ],
  "compose": "services:\n  nginx:\n    image: nginx:stable\n    ports:\n      - \"{{port}}:80\"\n    restart: always\n"
}
```

`compose` 字段为 docker-compose YAML 文本，`{{参数}}` 替换后落盘生成 compose 文件，
由面板以 systemd 单元 `hanyuxin-app-<实例名>` 托管（依赖宿主机已装 Docker）。

### 3.6 kind=native（原生二进制）

```json
{
  "key": "my-exporter",
  "name": "MyExporter",
  "desc": "原生二进制应用示例",
  "kind": "native",
  "version": "1.0.0",
  "params": [
    { "key": "port", "label": "监听端口", "def": "9101", "required": true }
  ],
  "native": {
    "urls": {
      "amd64": "https://github.com/prometheus/node_exporter/releases/download/v1.8.2/node_exporter-1.8.2.linux-amd64.tar.gz",
      "arm64": "https://github.com/prometheus/node_exporter/releases/download/v1.8.2/node_exporter-1.8.2.linux-arm64.tar.gz"
    },
    "archive": true,
    "in_archive": "node_exporter-{ver}.linux-{arch}/node_exporter",
    "binary": "node_exporter",
    "args": ["--web.listen-address", ":{{port}}"]
  }
}
```

`native` 对象字段：

| 字段 | 必填 | 说明 |
|---|---|---|
| `urls` | ✓ | `amd64` / `arm64` → 下载地址（tar.gz 或裸二进制），按运行架构取用 |
| `binary` | ✓ | 安装后的二进制文件名 |
| `archive` | 可选 | true = 下载物是 tar.gz 包 |
| `in_archive` | archive=true 时 | 包内二进制相对路径。占位符：`{arch}`（goarch）、`{vendor_arch}`（厂商命名，配合 arch_alias）、`{ver}`（安装时填的版本号） |
| `args` | 可选 | systemd ExecStart 参数数组，支持 `{{参数}}` |
| `env` | 可选 | 环境变量 map，值支持 `{{参数}}` |
| `files` | 可选 | 附加配置文件 map（相对安装目录），内容支持 `{{参数}}` |
| `dirs` | 可选 | 需预创建的子目录（相对安装目录） |
| `tool` | 可选 | true = 工具类（解压后软链到 /usr/local/bin，不建 systemd 服务）；默认 false = 服务类（systemd 托管） |
| `arch_alias` | 可选 | goarch → 厂商架构名映射（如 `{"amd64": "x64"}`），供 `{vendor_arch}` 使用 |
| `mirror_paths` / `version_mirror_paths` | 可选 | 大镜像站收录路径（软件源 ID → 架构 → 路径；version 版支持 `{{ver}}`）。供面板「软件源」镜像加速选择，自建源一般不用填 |

### 3.7 完整示例

见 [catalog.example.json](catalog.example.json)，含三种 kind 的可运行示例。

## 4. 脚本编写规范（kind=script）

### 4.1 硬性要求

1. **bash + `set -e`**：任何一步非 0 退出 = 安装失败。出错前先 echo 上下文，方便排障。
2. **参数占位符 `{{key}}`**：安装时被面板替换为用户填写值。替换只发生在清单 `params`
   声明过的参数上；**未声明的占位符原样保留**（脚本应自检，见 4.3）。
3. **实例名环境变量**：执行时注入 `PANEL_APP_NAME=<实例名>`（3-40 位小写字母数字短横线）。
4. **幂等**：重复执行不破坏系统（先检查再操作）。重装/升级会原样重跑脚本。
5. **时长**：执行限时 30 分钟，超时判失败并杀进程。
6. **输出留痕**：关键步骤 `echo "==> xxx"`。stdout+stderr 全量写入
   `data/appstore/scripts/<实例>.sh.log`；失败时面板错误消息回显最后 300 字符。
7. **兼容性**：目标系统为常见 Linux（Debian/Ubuntu 系、RHEL 系）。装包前判断
   `command -v apt-get` / `dnf`；用 systemd 就先判 `command -v systemctl`。

### 4.2 安全要求

- 密码/Token 类参数（`-p`、`--password`、`TOKEN=` 等）在面板命令审计中自动掩码；
  脚本自身不要把凭据 echo 到日志或写入公共可读文件。
- 脚本不要 `curl | bash` 执行不可信第三方脚本；确需下载文件时校验来源与完整性。
- 修改系统级配置（sysctl、limits、repo 等）写到独立文件（如
  `/etc/sysctl.d/99-<key>.conf`），不要覆盖发行版原有文件，便于卸载排查。

### 4.3 推荐脚本模板

```bash
#!/bin/bash
# <应用名>：<一句话说明>（幂等）
# 用法：面板软件商店安装，参数见 catalog.json
set -e

# ---- 参数自检：必填参数为空 / 占位符未被替换（清单漏声明）时立即失败 ----
MY_VALUE="{{my_value}}"
case "$MY_VALUE" in
  ''|'{{'*) echo "错误: 请填写参数 my_value（或清单 params 漏声明）"; exit 1 ;;
esac

echo "==> 实例: ${PANEL_APP_NAME:-unknown}"
echo "==> 步骤 1：xxx"
if [ ! -f /var/lib/my-app.installed ]; then
  # ... 首次安装动作 ...
  echo "$(date '+%F %T') installed" > /var/lib/my-app.installed
else
  echo "  已安装过，跳过"
fi

echo "==> 完成"
```

自检必须用 `case` 的 `''|'{{'*` 模式，**不要**写 `[ "$X" = "{{x}}" ]`：面板替换占位符是
全文替换（含比较表达式内），`"$X" = "{{x}}"` 会跟着被替换成 `"$X" = "<实际值>"`，
值非空时恒为真——报错式自检变成任何值都必失败，兜底式自检会把用户填的自定义值
重置回默认值（2026-12-02 修复 java-env/disk-mount/bind-dns-panel/java-env-manage
四个脚本的此类缺陷）。`case` 模式串 `'{{'*` 不构成完整占位符、不会被替换，可同时拦住：
值没填（替换为空，`''` 命中）与清单 params 漏声明（占位符原样保留，`'{{'*` 命中）。

### 4.4 卸载语义

- 面板「卸载」脚本应用 = **删除实例记录 + 落盘脚本与日志**，不会反向执行清理。
- 脚本产生的系统残留（服务、文件、cron 等）需脚本自行负责：建议用标记文件
  （如 `/var/lib/<key>.installed`）记录安装痕迹，并在 `desc` 里如实说明残留与清理方式。
- 重装同名实例会重新执行脚本——脚本幂等才能安全重装。

## 5. 操作手册

### 5.1 新增一个脚本应用

```bash
# 1. 本仓库单独 clone/检出 jiaoben 分支（或在本仓库工作区切到 jiaoben）
git clone https://cnb.cool/hanyuxin/panel.git panel-scripts
cd panel-scripts && git switch jiaoben

# 2. 写脚本（文件名建议 = key）
vim scripts/my-app.sh

# 3. 清单登记（catalog.json 的 apps 数组追加一条，script 指向 raw 直链）
vim catalog.json

# 4. 本地自测
bash -n scripts/my-app.sh           # 语法检查
bash scripts/my-app.sh              # 手动跑一遍（占位符未替换时应自检报错）

# 5. 提交推送
git add catalog.json scripts/my-app.sh
git commit -m "feat(script): 新增 my-app —— 一句话说明"
git push origin jiaoben
```

推送后面板端任一途径生效：软件商店「应用源刷新」按钮 / 面板重启 / 每 6 小时自动刷新。

### 5.2 更新已有脚本

1. 修改 `scripts/<key>.sh`（URL 不变，清单无需动）。
2. 逻辑/参数有变化时递增清单 `version`，并在 `desc` 必要时补充说明。
3. push。面板刷新源后，**新安装**即用新脚本。
4. 注意：已安装实例不受清单更新影响（脚本在安装时已快照落盘）。要升级实例 =
   卸载后重装（脚本幂等可安全重跑）。

### 5.3 发布检查清单（checklist）

- [ ] `key` 符合规范且不与现有应用重复
- [ ] `bash -n` 语法通过；手动执行验证主流程 + 重复执行（幂等）
- [ ] 必填参数在脚本内有 4.3 的双重自检
- [ ] 清单 `params` 的 key 与脚本 `{{占位符}}` 逐一对应（多一个少一个都算错）
- [ ] `script` URL 用 raw 直链且与清单同一分支；curl 能拿到 bash 内容
- [ ] `desc` 说明功能、幂等性与系统残留
- [ ] 凭据类参数不在日志中明文输出

## 6. 面板侧行为参考（安装引擎）

```
商店点「安装」（script 类）
  1. 从源缓存取应用定义（key 匹配）
  2. script 字段是 URL → 下载（≤4MB，HTML 检测拒绝）；否则视为内嵌内容
  3. 声明 options 的参数先校验提交值命中其一（未命中返回 400）
  4. {{参数}} 替换（params 未声明的不替换）
  5. 落盘 data/appstore/scripts/<实例>.sh（0700）
  6. bash 执行：cwd = 脚本所在目录，env 追加 PANEL_APP_NAME=<实例名>，限时 30 分钟
  7. 成功：登记实例（appstore 数据库）；失败：保留脚本与 .sh.log，错误回显尾部 300 字符
```

- 同名实例会被拒绝；卸载后可重装。
- 多源合并规则：按源顺序遍历启用源，`key` 先到先得（内置源优先级最高，因为排第一）。
- 自定义脚本包（商店「自定义脚本」上传，`custom:<name>`）与本仓库脚本走同一执行引擎。
- 审计：所有安装/卸载操作记录命令审计；凭据参数自动掩码。

## 7. 排错 FAQ

**Q1：面板刷新源报 `HTTP 404`**
清单 URL 分支/路径写错。先验证：
`curl -I https://cnb.cool/hanyuxin/panel/-/git/raw/jiaoben/catalog.json` 应返回 200。
自建源注意 raw 直链形式（CNB 是 `/-/git/raw/<分支>/<路径>`）。

**Q2：报 `清单 JSON 解析失败`**
catalog.json 语法错误（常见：尾逗号、中文引号、注释混入）。本地
`python -m json.tool catalog.json` 或编辑器校验。

**Q3：报 `清单为空` / `应用 key 非法/重复` / `应用 xxx 缺少 compose 内容|urls|binary|script` / `kind 非法`**
面板清单校验（validateRemoteDefs）的对应规则未满足，按报错逐条修清单。

**Q4：安装报 `脚本下载失败: HTTP 404`**
清单 `script` URL 与脚本实际所在分支/路径不一致。push 脚本后用 curl 确认 raw 直链 200。

**Q5：安装报「该地址返回的是网页而非脚本文件」**
`script` 用了网页版地址（如 cnb 网页 blob 路径、github blob 路径）。改用 raw 直链。

**Q6：安装失败，错误只显示了最后一截**
完整日志在服务器 `data/appstore/scripts/<实例>.sh.log`；面板「脚本应用」里也可查看日志。

**Q7：参数替换不生效 / 脚本里留了 `{{xxx}}` 字面量**
清单 `params` 没声明该 key（面板只替换声明过的参数）。补声明，或脚本按 4.3 自检报错。

**Q8：本分支清单更新了，面板商店里没出现**
刷新源（按钮/重启/等 6 小时定时刷新）；确认 push 成功（`git ls-remote origin jiaoben`
比对远端最新 commit）。

## 8. 自建仓库源（用户侧）

面板支持在「软件商店 → 应用源」添加任意 http(s) 清单源。填仓库地址（非 .json 直链）时，
面板按以下顺序自动发现 `catalog.json`：

1. `<地址>/-/git/raw/main/catalog.json`（CNB 约定）
2. `<地址>/-/git/raw/main/jiaoben/catalog.json`（CNB 子目录约定，旧）
3. `<地址>/-/git/raw/jiaoben/catalog.json`（CNB jiaoben 分支约定）
4. `<地址>/-/raw/main|master/catalog.json`（GitLab / Gitea）
5. `<地址>/raw/main|master/catalog.json`（GitHub blob 形态）
6. `github.com/<o>/<r>` 形态自动转 `raw.githubusercontent.com/<o>/<r>/main|master/catalog.json`

自建源同样遵守第 3、4 章规范即可接入。
