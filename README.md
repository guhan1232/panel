# 寒语馨面板 · Hanyuxin Panel

> 单二进制的 Linux 服务器管理面板。Go + Vue3，一条命令装好，默认 HTTPS，常驻内存约 44MB。
> 从建站、域名、CDN、数据库到 Docker、终端、证书、防火墙、漏洞扫描与多节点运维，一套面板全部覆盖，并配套 Android APP 与 Windows 桌面客户端。

![Version](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fcnb.cool%2Fhanyuxin%2Fpanel%2F-%2Fgit%2Fraw%2Fmain%2Frelease%2Fupgrade-manifest.json&query=%24.version&label=version&color=blue) ![Go](https://img.shields.io/badge/Go-1.26-00ADD8) ![Vue](https://img.shields.io/badge/Vue-3-4FC08D) ![License](https://img.shields.io/badge/license-GPL--v3-blue)

**主仓库**：<https://cnb.cool/hanyuxin/panel>（构建与发布均在此）· [Releases](https://cnb.cool/hanyuxin/panel/-/releases)

| 快速导航 | | | |
|---|---|---|---|
| [一键安装](#一键安装) | [轻量化](#轻量化部署) | [功能总览](#功能总览) | [多端](#多端) |
| [安全设计](#安全设计) | [从源码构建](#从源码构建) | [发布链路](#发布链路) | [文档](#文档) |

---

## 一键安装

```bash
curl -fsSL https://cnb.cool/hanyuxin/panel/-/git/raw/main/scripts/install.sh | bash
```

> 直链务必使用 `/-/git/raw/` 形式：`/-/raw/` 形式返回的是 CNB 网页而不是脚本。

安装完成后会输出访问地址 `https://<IP>:<端口>/s/<安全入口>` 以及初始凭据的保存位置。

- **默认 HTTPS**：自签证书（10 年，含公网 IP SAN）；可用 `--ca-cert/--ca-key` 改为自有中间 CA 签发，有效期跟随 CA
- **完整性校验**：下载的二进制强制 SHA256 校验，清单无哈希则拒绝安装

| 命令 | 说明 |
|---|---|
| `bash install.sh --upgrade` | 命令行升级（自动备份旧二进制，配置与数据不动，可回滚） |
| `bash install.sh --force` | 跳过已安装检查，强制重装 |
| `bash install.sh --listen :端口` | 指定监听地址（默认 `:27958`，已有配置则尊重现状） |
| `bash install.sh --ca-cert ca.crt --ca-key ca.key` | 用自有中间 CA 签发面板证书 |
| `bash install.sh --bin /path/hanyuxin` | 用本地二进制安装 |
| `bash install.sh --no-firewall` | 不自动放行防火墙端口（自行管理防火墙时使用） |
| `sudo bash scripts/uninstall.sh` | 卸载（默认保留数据；`--purge-data` 连数据一并删除） |

已安装的面板推荐直接在「系统设置 → 面板在线升级」里一键升级（自动校验 SHA256，amd64 / arm64 自适应）。

**系统要求**：Linux x86_64 / arm64；Debian 10+ / Ubuntu 20.04+ / RHEL 系。

## 为什么选它

- **单二进制、零依赖**：前端产物经 `go:embed` 嵌入，一个文件就是整个面板；systemd 一键托管
- **开箱即安全**：默认 HTTPS、安全入口防扫描、登录锁定 + 两因素验证、全部写操作留痕
- **小内存友好**：≤4GB 服务器自动启用轻量化策略，面板本体常驻约 44MB
- **建站一条龙**：建站时顺带完成域名解析、CDN 开通、证书签发，不需要在多个控制台之间来回切换
- **三端同管**：Web、Android APP、Windows 桌面客户端共用一套面板数据

## 轻量化部署

针对小内存服务器（≤4GB）自动生效。原则：**核心功能优先、全部失败不阻断安装、独立配置文件、可随时回滚**。

| 项目 | 做法 |
|---|---|
| 面板进程 | systemd 注入 `GOGC=50` + `GOMEMLIMIT`，常驻内存约 44MB |
| journald | 日志上限 30M（磁盘）/ 15M（内存），功能不变 |
| Swap | 无 swap 的 ≤4GB 机器自动创建 2G（swappiness=10，OOM 兜底） |
| MySQL / MariaDB | 面板内安装后自适应：≤2GB → buffer_pool 32M + 关闭 performance_schema；2–4GB → 128M；>4GB 不套用 |
| PHP-FPM | 面板内安装后自动 `pm=ondemand`（worker 零常驻，空闲 10s 回收） |

实测 1.9GB VPS：整机内存占用从 55% 降至约 41%。所有轻量配置写入独立文件（如 `zz-hanyuxin-light.cnf`），删除并重启对应服务即可恢复发行版默认。

## 功能总览

### 站点与服务

| 模块 | 说明 |
|---|---|
| 🌐 网站 | Nginx 站点管理，按项目类型分类（HTML / PHP / 反向代理 / Java / Node / Go / Python / .Net / 其他）；域名绑定、SSL 托管、强制 HTTPS；`nginx -t` 写前校验，失败自动回滚；根目录锚定 `/www/wwwroot/<标识>` 并自动写入占位页（不覆盖已有文件）；访问日志秒开；可导入已有站点；删除站点可联动清理网站文件、DNS 解析与 CDN 站点 |
| 🧭 域名解析 | 9 家云服务商解析账户与记录管理（阿里云 / 腾讯云 DNSPod / 华为云 / 百度云 / 火山引擎 / 京东云 / Azure / AWS Route 53 / Cloudflare），官方 SDK，凭据加密存储；建站时「域名接入」三选一：直连（自动写 A 记录指向公网 IPv4）/ CDN / 暂不接入；连通性测试、解析日志 |
| ⚡ CDN 加速 | 对接恒枢云 SCDN 开放 API：建站时一键开通 CDN 站点；证书签发与续期后自动上传到边缘；回源地址严格取 IPv4；密钥加密存储，设置页 / 域名解析页 / 建站表单三处均可配置 |
| 🗄 数据库 | MySQL / PostgreSQL 建库、建用户、授权；MySQL / MariaDB 一键安装与卸载、root 认证自动修复；dump 备份 / 恢复 / 下载 |
| 🧩 运行时管理 | PHP / Python / Node 多版本独立安装、切换默认版本、卸载；PHP 走发行版仓库装 FPM 并自动 `pm=ondemand` 轻量调优 |
| 🛒 软件商店 | 三类交付：**容器编排模板**（19 个，WordPress、Halo、Flarum、Discuz!、Vaultwarden、Uptime Kuma、Grafana、Portainer 等，参数表单化一键部署）、**原生二进制**（Caddy、MinIO、node_exporter、FRP、ReTunnel，全版本可选）、**系统包**（Nginx、MySQL、MariaDB、Redis、PostgreSQL、Memcached，系统源 + 官方仓库多版本，经镜像站下载）。另有脚本应用仓库（官方仓库在 `jiaoben` 分支，默认接入、自动同步：启动 / 每 30 分钟条件刷新 / 打开商店即检查更新，清单更新后自动生成本地安装目录）；自定义脚本包可上传或从仓库直链拉取，支持登录信息回显与安装后放行端口；系统软件源一键换国内镜像（换前探测，可恢复） |
| 🐳 Docker | 应用 / 总览 / 容器 / 镜像 / Compose / 网络 / 存储卷 / 仓库 / 设置 9 个页签；Docker 一键安装；容器详情抽屉（实时监控、日志、数据卷、反向代理、Web 终端）；Compose 检查更新、资源限额、数据备份恢复、拓扑与更新历史 |
| 🖥 终端 | 多标签本机 Shell / SSH / 容器内终端；SSH 主机收藏（密码或私钥，凭据 AES-GCM 加密）；多款配色主题；空闲自动断开；操作全程审计 |

### 系统运维

| 模块 | 说明 |
|---|---|
| ⏰ 计划任务 | 内置调度引擎，七类任务：Shell 脚本、目录备份、数据库备份、URL 探测、日志轮转、系统更新、Docker 清理；完整执行历史 |
| 🔔 告警策略 | CPU / 内存 / 负载阈值规则（新建、编辑、启停、删除）与触发历史，联动通知渠道 |
| 📁 文件管理 | 浏览、上传下载、在线编辑、压缩解压、权限属主修改、回收站删除 |
| ⚙ 进程管理 | 进程与 systemd 服务实时状态与控制 |
| 🚇 隧道穿透 | ReTunnel 专属管理：服务端 / 客户端一键安装、签发注册码、导入配对包、配置编辑（校验失败自动回滚）、重启、卸载；自动扫描并接管 systemd / Docker / 裸进程形态的 FRP 等第三方穿透工具 |
| 🖧 节点管理 | Agent 反连接入（节点侧无需开放入站端口）、远程指标与命令执行、SSH 一键安装 Agent |
| 🧱 防火墙 | ufw / firewalld 一键安装（防自锁）；端口规则、防扫描、导入导出、同步重放 |
| 🔒 SSL 证书 | 上传 / ACME 免费证书签发与自动续期（Let's Encrypt / ZeroSSL / Google Trust Services / SSL.com / LiteSSL，支持 EAB）/ 20 家 DNS 服务商；支持 HTTP-01 与 DNS-01；签发后自动重载 Nginx 并同步到 CDN；一键部署到网站 |
| 🛡 安全中心 | 系统组件与容器镜像 CVE 扫描（Debian / RHEL 系 + OSV 数据源），支持定时扫描、AI 辅助研判、一键升级漏洞组件；报告会区分「发行版不回补低优先级 CVE」等真实情况，避免误报 |
| 📊 通知与存储 | SMTP / IM Webhook（钉钉、企微、飞书、Server酱、Bark、Telegram）测试发送；S3 兼容对象存储备份 |
| 🧾 审计日志 | 全部写操作与登录事件留痕（按天分文件，保留 7 天）；筛选 / 分页 / CSV 导出，敏感参数自动掩码 |
| 👥 用户管理 | 三角色 RBAC（管理员 / 操作员 / 只读）；禁用登录、密码重置，禁止改自身 |

### 面板

| 模块 | 说明 |
|---|---|
| 🔐 HTTPS 与域名访问 | 中间 CA 签发 / Let's Encrypt（自动续期）/ 自签 10 年兜底；一键 NGINX 域名反代挂证书 |
| 🏷 面板名称与背景 | 自定义品牌名（登录页 / 侧栏 / APP 全端联动）；全局背景图可上传或填外链，默认为岛屿插画 |
| 💾 备份与恢复 | 面板数据导出 / 导入（恢复前自动留存回滚点）；站点数据 tar.gz 备份 |
| ⬆️ 在线升级 | 面板内检查更新、一键升级（CNB Release 清单 + SHA256 校验） |
| 🔓 开放 API 与 MCP | API Token 与 MCP Server（让 AI 客户端管理面板）两套 Token 独立授权，按模块划分权限 |
| 📱 两因素验证 | TOTP（RFC 6238）；登录锁定防爆破 |
| 💻 会话管理 | 在线设备列表、单设备踢出、一键退出其他设备、超时自动踢出策略 |
| ⚙ 系统设置 | 账号与安全 / 接入与扩展 / 网络访问 / 运维 四个分区，集中管理面板名称、改密、Token、CDN、系统软件源、移动 APP 配置等 |
| 🌍 界面 | 中 / 英切换、亮暗主题、响应式布局（移动端抽屉导航） |

## 多端

### Web 界面

- **动物森林风视觉**：奶油暖色底、圆角卡片、圆体字（M PLUS Rounded 1c / Nunito，经 Google Fonts 加载，不可达时回退系统字体）；暗色主题为夜岛配色
- **背景自定义**：系统设置中上传图片或填写外链即可更换全局背景，侧栏为毛玻璃效果透出背景
- **可折叠侧边栏**：三大分组（站点与服务 / 系统运维 / 面板），折叠为图标条并记住状态

### Windows 桌面客户端

单 exe 原生工具（Go + WebView2，约 9MB），像内置了一个浏览器：登录面板即可管理全部机器。

- **单壳应用**：侧栏三视图——服务器管理 / 多标签终端 / 文件管理，不再页面间跳转
- 服务器列表卡片式增删改；粘贴 Web 端「绑定 APP」二维码内容一键导入（自动提取免密密钥）
- 内置 WebView2 打开 `https://面板/s/安全入口`，登录会话跨启动保留
- 绑定密钥免密自动登录：首次打开直达面板，无需输入账号密码
- 可选保存账密（Windows DPAPI 加密），登录表单自动填充（不自动提交，兼容 TOTP）
- **原生 SSH 终端**：xterm.js 多标签并发会话，直连服务器，自适应窗口尺寸
- **原生 SFTP / FTP 文件管理**：浏览、上传、下载、改名、递归删除，凭据 DPAPI 加密
- 自签 HTTPS 证书直接放行（仅客户端进程内生效）；「测试连接」校验入口正确性
- 需系统已安装 WebView2 运行时（Windows 10 / 11 一般自带）

构建：`make desktop` → `bin/hanyuxin-desktop.exe`。设计文档见 [docs/DESKTOP.md](docs/DESKTOP.md)。

### Android APP

原生 Kotlin + Compose（无 GMS 依赖），与 Web 端**功能全量对齐**，采用金融 APP 版式的「银行 APP 化」设计。

- **卡包首页**（登录前）：多个面板以卡片形式一屏管理
- **设备总控中心**：多机在线汇总、设备卡、批量执行；全局功能搜索直达
- 五大导航（概览 / 服务 / 运维 / 文件 / 我的）+ 全功能页：审计日志、通知与存储、用户管理、系统设置、告警规则、计划任务、防火墙、SSL、节点管理、Docker、终端（WS 行模式）等
- 登录方式：扫码绑定（Web 登录页二维码）/ `hanyuxin://` 深链 / 账号密码（含两因素验证）；30 天滑动续期；绑定密钥免密重连
- 安全：生物识别锁、自签证书 TOFU 指纹锁定、令牌加密存储、会话过期统一处理
- **在线更新**：应用内检查更新 → 下载（实时进度）→ SHA256 校验 → 唤起系统安装器；升级自动继承服务器列表 / 令牌 / 绑定关系

下载：[Releases](https://cnb.cool/hanyuxin/panel/-/releases)（tag `app-release`，正式签名 APK）。
构建：**azapp 分支**（仓库根布局，Kotlin 2.0 + AGP 8.7 + Compose，minSdk 26 / targetSdk 35），push 即触发 CNB 云端正式签名构建并发布到 Release。设计文档见 [docs/APP.md](docs/APP.md)。

## 安全设计

- **安全入口**：所有页面 / 接口需经入口 Cookie，未携带时 302 引导（防扫描爆破）
- **默认 HTTPS**：自签 / 中间 CA / Let's Encrypt 三级证书策略，TLS 下启用 HSTS；响应带内容安全策略（CSP）
- **登录锁定 + TOTP 两因素**
- **全量审计**：写操作留痕、终端命令敏感参数自动掩码
- **凭据加密**：SSH 主机、DNS 账户、CDN 密钥等凭据加密落库（密钥独立于数据库）
- **防自锁**：防火墙安装 / 站点启用自动放行 SSH 与面板端口

## 从源码构建

前端产物经 `go:embed` 嵌入二进制，所以要先构建前端再编译 Go：

```bash
make build-web       # 前端（npm install + vite build → web/dist）
make build           # 本机构建 bin/hanyuxin(.exe)
make linux           # Linux amd64（前端 + 交叉编译一步完成）
make linux-arm64     # Linux arm64
make agent           # 多节点 Agent（amd64）
make agent-arm64     # 多节点 Agent（arm64）
make desktop         # Windows 桌面客户端 bin/hanyuxin-desktop.exe
make release         # 全平台构建并打 tar.gz 到 bin/
make vet             # go vet 全量检查
```

- **版本号**：编译时注入 `-ldflags "-X cnb.cool/hanyuxin/panel/internal/core.Version=<版本>"`（不带 `v` 前缀），在线升级以清单版本号比对
- **前端改动**：`web/dist` 入库，改完前端必须 `make build-web` 并重新编译 Go 才生效；提交时连同 `web/dist` 一起提交

### 冒烟测试

```bash
PANEL_BASE=https://<IP>:<端口> PANEL_ENTRANCE=<安全入口> \
PANEL_USER=<用户> PANEL_PASS=<密码> bash scripts/smoke.sh
```

账号开启两因素验证时追加 `PANEL_TOTP=<当前动态码>`。51 项打点（核心 API + 扫码登录与 APP 会话全流程），判定标准：HTTP 200 且业务 `code==0`。

## 发布链路

| 触发 | 动作 |
|---|---|
| push `main` | CI 质量门：vet / test / build + 前端构建 |
| push `panel-v*` 标签 | 双架构构建（面板 amd64 / arm64 + Agent）→ 产物进 CNB Release → 回写升级清单 `release/upgrade-manifest.json` → 已安装面板即可一键升级；旧的面板 Release 自动清理，只保留最新一个 |
| push `azapp` 分支 | Android APP 云端正式签名构建并发布到 Release（tag `app-release`） |

```bash
git tag panel-v0.42.49 && git push origin panel-v0.42.49   # 发版示例
```

## 仓库结构

| 路径 | 说明 |
|---|---|
| cmd/server | 面板主程序 |
| cmd/agent | 多节点 Agent |
| cmd/desktop · internal/desktop | Windows 桌面客户端（装配层 + store 数据层 / remote SSH·SFTP·FTP / local 本地服务 / ui 壳页面） |
| internal/modules | 后端业务模块：website / dns / cdn / dbmgr / runtime / appstore / cert / cron / alert / filem / proc / node / firewall / vulnscan / term / setting / mcp / dashboard |
| internal/{auth,audit,ai,notify,objectstore,selfcert,sshfp,archive,execx,platform} | 鉴权、审计、AI 客户端、通知、S3 对象存储、自签证书、SSH 指纹、压缩解压等基础设施 |
| web/ | Vue3 + Ant Design Vue 前端（`web/dist` 入库，`go:embed` 嵌入） |
| scripts/ | install.sh（一键安装 + 轻量化）/ uninstall.sh / smoke.sh（冒烟）/ gencompose（编排模板校验工具） |
| release/ | 在线升级清单 upgrade-manifest.json（CI 维护） |
| deploy/ | systemd 单元示例 |
| docs/ | 开发文档（见下） |
| `azapp` 分支 | Android APP 源码（分支根布局，APP 主线，不在 main） |
| `jiaoben` 分支 | 脚本应用仓库（孤儿分支：应用清单 catalog.json + 安装脚本 + 开发文档，面板默认应用源） |

## 文档

| 文档 | 内容 |
|---|---|
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | 项目架构 |
| [docs/API.md](docs/API.md) | 开放 API |
| [docs/MCP.md](docs/MCP.md) | MCP Server（AI 客户端接入） |
| [docs/SCRIPT-REPO.md](docs/SCRIPT-REPO.md) | 脚本应用仓库 |
| [docs/APP.md](docs/APP.md) | Android APP 设计 |
| [docs/DESKTOP.md](docs/DESKTOP.md) | Windows 桌面客户端 |

## License

[GPL-3.0](LICENSE)
