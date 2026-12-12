# 云枢面板 · CluPanel

> 单二进制的 Linux 服务器管理面板。Go + React 19，一条命令安装，默认 HTTPS，常驻内存约 44 MB。
> 覆盖建站、域名解析、CDN、数据库、软件商店、Docker、Minecraft 开服、终端、证书、防火墙、漏洞扫描与多节点运维，并提供 Android APP 与 Windows 桌面客户端。
> 品牌更名：CluPanel（云枢面板，原寒语馨面板 / Hanyuxin Panel）。已安装旧品牌版本的服务器执行一键安装/升级脚本会**自动迁移**到 `/opt/clupanel`（服务 `clupanel`），数据与站点配置无损；旧目录保留为 `/opt/hanyuxin.migrated-*` 备用回滚。

![Version](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fcnb.cool%2Fhanyuxin%2Fpanel%2F-%2Fgit%2Fraw%2Fmain%2Frelease%2Fupgrade-manifest.json&query=%24.version&label=version&color=blue)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8)
![React](https://img.shields.io/badge/React-19-61DAFB)
![License](https://img.shields.io/badge/license-GPL--v3-blue)

- **主仓库**：<https://cnb.cool/hanyuxin/panel>
- **软件发布**：<https://cnb.cool/hanyuxin/panel/-/releases>
- **升级清单**：<https://cnb.cool/hanyuxin/panel/-/git/raw/main/release/upgrade-manifest.json>

## 核心特性

- **单二进制部署**：前端经 `go:embed` 嵌入，一个文件就是完整面板，由 systemd 托管。
- **默认 HTTPS**：安装即启用 TLS，面板证书自动包含公网 IP、回环地址与 localhost。
- **全程校验**：安装、命令行升级与面板内在线升级都按架构从升级清单取二进制并校验 SHA256，覆盖 Linux amd64 / arm64。
- **开箱即用**：安全入口、登录防爆破、TOTP、审计日志、凭据加密与防自锁防火墙默认启用。
- **小内存友好**：安装脚本为 4 GB 及以下内存的机器自动创建 swap 并限制系统日志占用；服务以 `GOMEMLIMIT=64MiB` 运行，面板本体常驻约 44 MB。
- **多端同管**：Web、Android APP、Windows 桌面客户端共用同一套面板数据。

## 一键安装

```bash
curl -fsSL https://cnb.cool/hanyuxin/panel/-/git/raw/main/scripts/install.sh | bash
```

安装脚本会依次：

1. 读取升级清单，按架构下载最新二进制并强制校验 SHA256；
2. 生成配置（随机安全入口，默认监听 `:27958`）；
3. 用内置中间 CA 签发面板证书并启用 HTTPS；
4. 注册并启动 systemd 服务 `clupanel`；
5. 在 ufw / firewalld 中放行面板端口。

```bash
# 命令行升级：自动备份旧二进制，配置与数据不变
curl -fsSL https://cnb.cool/hanyuxin/panel/-/git/raw/main/scripts/install.sh | bash -s -- --upgrade
# 卸载：默认保留数据；连同 /opt/clupanel 下全部数据一起删除则加 --purge-data
curl -fsSL https://cnb.cool/hanyuxin/panel/-/git/raw/main/scripts/uninstall.sh | bash
```

安装完成后的访问地址为 `https://<IP>:27958/s/<安全入口>`。

| 位置 | 说明 |
|---|---|
| `/opt/clupanel/clupanel` | 面板二进制；升级前的旧版本备份为 `clupanel.bak-<时间戳>` |
| `/opt/clupanel/config.yaml` | 配置：监听地址、安全入口、TLS |
| `/opt/clupanel/data/` | 数据库、应用数据、密钥与备份；初始管理员凭据在 `initial_admin.txt`，改密后自动删除 |
| `/opt/clupanel/certs/` | 面板证书与 CA |
| `/opt/clupanel/logs/` | 运行日志 |

服务管理：`systemctl {status|restart|stop} clupanel`。回滚升级：`cp /opt/clupanel/clupanel.bak-<时间戳> /opt/clupanel/clupanel && systemctl restart clupanel`。

### 系统要求

- Linux x86_64 / arm64，依赖 systemd；Debian 10+ / Ubuntu 20.04+ / RHEL 系
- root 权限，以及 `curl`、`python3`、`openssl`、`sha256sum`
- 默认的内置 CA 使用 ML-DSA-65，签发面板证书需要 **OpenSSL 3.5+**；用 `--ca-cert` / `--ca-key` 指定经典算法的自有 CA 时无此要求

### 安装参数

| 参数 | 说明 |
|---|---|
| `--upgrade` | 升级已安装的面板，保留全部配置与数据 |
| `--force` | 忽略「已安装」检查，强制重装 |
| `--listen :端口` | 首次安装时指定监听地址，默认 `:27958` |
| `--ca-cert ca.crt --ca-key ca.key` | 使用自有中间 CA 签发面板证书，有效期跟随该 CA |
| `--bin /path/clupanel` | 使用本地二进制安装 |
| `--no-firewall` | 不自动放行防火墙端口 |

通过管道执行时参数写在 `bash -s --` 之后，例如 `curl -fsSL <install.sh 地址> | bash -s -- --listen :8080`。已安装的面板也可以在「系统设置 → 面板版本」中在线升级。

## 内置证书链

```text
面板叶子证书 → mianbanzjg（中间 CA，ML-DSA-65）→ rootcag（根证书，ML-DSA-65）
FRP 服务端 / 客户端证书 → frp-classic-ca（独立 CA，ECDSA P-384）
```

| 用途 | 文件 | 有效期至 | SHA256 | 下载 |
|---|---|---|---|---|
| 面板根证书 | `rootcag.crt` | 2036-12-01 | `84c1fe4a8a7ca64e35d84d5c9df029691d832c5df08bf1d4d8abaa77564acc03` | [下载](https://cnb.cool/hanyuxin/panel/-/git/raw/main/internal/selfcert/pki/rootcag.crt) |
| 面板中间 CA | `mianbanzjg.crt` | 2031-12-03 | `3be47dee6199c49dce5ee7a6de0898517419c232b880e17d6cb15136a1798e17` | [下载](https://cnb.cool/hanyuxin/panel/-/git/raw/main/internal/selfcert/pki/mianbanzjg.crt) |
| FRP CA | `frp-classic-ca.crt` | 2036-12-01 | `63920f850c1cb0b672bf8bfc620f63e9e76a742bb0786211522d90cd2232179f` | [下载](https://cnb.cool/hanyuxin/panel/-/git/raw/main/internal/selfcert/pki/frp-classic-ca.crt) |

SHA256 对应仓库下发的原始文件（LF 换行）。在 Windows 上经 `core.autocrlf` 检出的副本会被转成 CRLF，哈希随之改变，请直接对下载到的文件执行 `sha256sum <文件>`。

旧版本的自签证书会在面板启动时自动替换并备份；已配置的自有 CA 证书保持不变。系统 OpenSSL 低于 3.5（ML-DSA 签发不可用）时迁移会保留现有证书继续运行，面板功能不受影响。

面板证书始终由面板中间 CA（mianbanzjg 链）签发，FRP 证书始终由 frp-classic-ca 签发，两条 CA 链互不混用。ML-DSA 签发不可用（OpenSSL<3.5 或无 openssl 环境）时，面板证书降级为纯 Go 生成的本地自签证书（不属于任何内置 CA），环境恢复支持后会自动迁移回内置 CA 链。

### 信任模型

内置 CA 的作用是免去自签证书的浏览器告警。它的**签发私钥随仓库和面板二进制一起公开分发**，每台面板都用同一把私钥在本地签出叶子证书。由此：

- **不要把 `rootcag.crt` 导入操作系统或浏览器的受信任根证书存储。** 任何人都能用这把私钥签出任意域名的证书，导入根证书后，信任该证书库的浏览器和程序都会信任这些证书。
- 内置 CA 证书只能防止被动窃听，不能向浏览器证明对面就是你的面板。按 IP 访问时浏览器提示证书不受信任属于预期现象；通过公网访问或对安全有要求时，请在「系统设置 → 传输安全」中用 Let's Encrypt 为域名签发证书，或提供私钥不出本机的自有 CA。
- Android APP 采用指纹锁定（TOFU）：首次连接记录面板证书指纹，之后指纹变化即拒绝连接。
- FRP CA 的私钥同样随仓库分发。在 FRP 客户端中把 `frp-classic-ca.crt` 配置为 `transport.tls.trustedCaFile` 可以消除证书校验报错，但它提供的保证与上面相同。

> **兼容性说明**：面板根证书与中间 CA 采用 ML-DSA-65，服务端签发需要 OpenSSL 3.5+；不支持 ML-DSA 的旧客户端可能无法验证面板证书。需要广泛兼容时，请使用 Let's Encrypt 等公共 CA 证书，或配置自有经典 CA。

## 功能总览

### 概览

| 模块 | 说明 |
|---|---|
| 仪表盘 | CPU、内存、磁盘、负载与网络收发的实时监控与历史趋势 |

### 站点与服务

| 模块 | 说明 |
|---|---|
| 网站 | Nginx 静态站 / PHP 站 / 反向代理；域名绑定、SSL 托管、强制 HTTPS、访问日志与站点流量统计；配置写入前 `nginx -t` 校验，失败自动回滚；站点备份、恢复与导入 |
| 域名解析 | 阿里云、腾讯云 DNSPod、华为云、百度云、火山引擎、京东云、Azure、AWS Route 53、Cloudflare 共 9 家；解析记录增删改查，建站后自动添加解析；凭据 AES-GCM 加密落库 |
| CDN | 恒枢云 SCDN：建站时一键开通加速，自动完成 CNAME 与证书上传；证书续期后自动同步到边缘节点 |
| 数据库 | MySQL / PostgreSQL 的建库、建用户、授权与删除；MySQL / MariaDB 一键安装与卸载；备份、下载与恢复 |
| 软件商店 | 多应用源（内置脚本仓库 + 自建源）；Docker Compose 与原生二进制（systemd 托管）两种部署形态；脚本应用与自定义脚本包；安装、升级、卸载与日志；系统软件源（apt / dnf）更换与恢复；镜像加速 |
| MC 开服 | Minecraft Java 版 / 基岩版一键开服：多下载源获取服务端核心、自动准备 Java 环境、生成配置、进程守护与自动重启、Web 控制台；联动防火墙放行、定时备份、反向代理与异常通知 |
| Docker 容器管理 | 容器（详情、日志、资源监控、一键反代）、镜像、Compose、网络、存储卷；仓库凭据与镜像加速；Compose 版本化备份与恢复；Docker 安装与卸载 |
| 终端 | 本机 Shell、多标签 SSH、容器终端；SSH 主机收藏（凭据加密、主机指纹校验）；命令留痕 |

### 系统运维

| 模块 | 说明 |
|---|---|
| 任务告警 | 计划任务：Shell、目录备份、数据库备份、URL 探测、日志轮转、系统更新、Docker 清理，可在远程节点执行，带执行历史与连续失败告警。告警策略：CPU / 内存 / 磁盘 / 负载阈值 + 持续时间 + 冷却时间，联动邮件、钉钉、企业微信、飞书、Webhook、Server 酱、Bark、Telegram |
| 文件管理 | 浏览、分片上传、下载、在线编辑、复制 / 移动 / 重命名、压缩解压、权限修改、全盘文件名搜索、回收站 |
| 进程管理 | 进程与 systemd 服务的实时状态与控制 |
| 隧道穿透 | ReTunnel 服务端 / 客户端一键安装、注册码接入、配对包；自动识别并接管已有的 FRP、NPS、ddns-go、tailscale 实例 |
| 节点管理 | Agent 经 WebSocket 反连注册；远程指标、终端、命令与文件操作；SSH 一键接入 |
| 安全中心 | 防火墙：ufw / firewalld 一键安装、端口规则、防扫描、导入导出与同步。漏洞扫描：全量盘点系统组件，OSV 匹配加 AI 分析补全，系统包一键升级 |
| SSL 证书 | 手动上传；ACME 自动签发与到期自动续期（Let's Encrypt、ZeroSSL、Google Trust Services、SSL.com、LiteSSL；HTTP-01 / TLS-ALPN-01 / DNS-01；20 家 DNS 服务商）；XinSSL 付费证书；续期后自动重载 Nginx 并同步 CDN |

### 面板

| 模块 | 说明 |
|---|---|
| 审计日志 | 写操作留痕，敏感字段掩码，筛选与 CSV 导出；按天存储，保留 7 天 |
| 通知与存储 | SMTP 邮件与 IM Webhook 渠道的配置与测试发送；S3 兼容对象存储作为备份远端目标 |
| 用户管理 | 管理员 / 操作员 / 只读三角色 |
| 系统设置 | 账号与密码、开放 API Token、HTTPS 证书、面板备份与恢复、在线升级、移动 APP 绑定、品牌名 / 背景图 / 侧边栏自定义 |

## 多端

### Web

React 19 + HeroUI + Tailwind CSS 4 构建，自带 MiSans 与 JetBrains Mono 字体，不依赖外部字体服务。支持中英切换、亮暗主题、响应式布局与移动端抽屉导航，可自定义品牌名、背景图与侧边栏功能开关。前端产物嵌入二进制，无需单独部署。

### Windows 桌面客户端

Go + WebView2 的单文件原生工具，约 9 MB。

- 服务器卡片管理，内置 WebView2 登录面板统管多台机器
- 原生 SSH 终端与 SFTP / FTP 文件管理
- 扫码或粘贴地址添加服务器，凭据以 Windows DPAPI 加密保存
- 本地服务只绑定 `127.0.0.1` 随机端口

构建：`make desktop`，产物为 `bin/clupanel-desktop.exe`。桌面客户端不随 Release 分发，需在 Windows 上自行构建。

### Android APP

原生 Kotlin + Jetpack Compose，无 GMS 依赖，支持 Android 8.0 及以上。

- 扫 Web 登录页二维码，一次完成「添加服务器 + APP 登录 + Web 免密登录」
- 多服务器管理，银行卡包风格的首页、设备总控中心与全局功能搜索
- 网站、数据库、软件商店、Docker、文件、计划任务、节点、终端、防火墙与证书等常用运维页面
- 生物识别锁、令牌加密存储、面板证书指纹锁定
- 应用内免登录更新，更新包经 SHA256 校验

下载：[Releases](https://cnb.cool/hanyuxin/panel/-/releases) 中 `app-release` 标签下的 `clupanel-panel-<版本>.apk`。源码位于 `azapp` 分支，构建要求见该分支的 README。

## 安全设计

- **安全入口**：所有页面与接口经过入口 Cookie 校验，未携带时不暴露面板结构。
- **安全响应头**：TLS 下下发 HSTS；全站启用 CSP、`X-Frame-Options: DENY`、`X-Content-Type-Options: nosniff` 与 `Referrer-Policy`。
- **登录防护**：防爆破锁定、TOTP（拒绝验证码重放）、会话超时与在线会话管理。
- **凭据加密**：SSH、DNS、CDN 等凭据 AES-GCM 加密落库，密钥独立于数据库。
- **统一命令执行层**：固定二进制与参数白名单、超时与输出上限，日志中的口令自动掩码。
- **开放 API**：Token 可按模块授权并设为只读，权限与审计和会话操作一致。
- **SSH 主机指纹**：首次连接记录指纹，之后不一致即拒绝连接。
- **防自锁**：防火墙安装与启用时自动放行 SSH 与面板端口。
- **全量审计**：写操作留痕，终端命令中的敏感参数自动掩码。

## 从源码构建

需要 Go 1.26.11+、Node.js 22（CI 固定 22.23.5）与 npm。前端产物经 `go:embed` 嵌入二进制，需要先构建前端再编译 Go。

```bash
make build-web       # 前端：npm install + vite build → web/dist
make build           # 本机构建 bin/clupanel(.exe)
make linux           # Linux amd64
make linux-arm64     # Linux arm64
make agent           # 多节点 Agent（amd64）
make agent-arm64     # 多节点 Agent（arm64）
make desktop         # Windows 桌面客户端
make release         # 全平台构建并打包到 bin/
make vet             # go vet 全量检查
```

- 版本号通过 `-ldflags "-X cnb.cool/hanyuxin/panel/internal/core.Version=<版本>"` 注入，不带 `v` 前缀。
- `web/dist` 入库并随二进制发布：修改前端后必须执行 `make build-web` 并把 `web/dist` 一同提交，否则 CI 的嵌入一致性比对会报告不一致。
- 前端本地开发：`cd web && npm install && npm run dev`，用 `WM_PANEL_URL=https://<面板地址>` 指定代理目标，`/api` 与 WebSocket 会转发到该面板。

前端与 Go 的本地检查：

```bash
cd web && npm run typecheck && npm run lint && npm run test   # React 边界检查 + tsc、ESLint、Vitest
go vet ./... && go test ./...
```

## 测试与质量门禁

推送到 `main` 或推送 `panel-v*` 标签时，CI 执行 `node scripts/ci-gate.mjs all`：

1. 发布协议单测（`node --test scripts/panel-release.test.mjs`）；
2. `go vet ./...` 与 `go test ./...`；
3. 前端干净重建：在临时目录执行 `npm ci`、`typecheck`、`test`、`build`，并与入库的 `web/dist` 逐文件比对 SHA256，不一致时以重建产物用于本次构建；
4. `go build ./...`。

冒烟测试针对已运行的面板执行（需要 `jq`）：

```bash
PANEL_BASE=https://<IP>:27958 PANEL_ENTRANCE=<入口码> PANEL_USER=<账号> PANEL_PASS=<密码> bash scripts/smoke.sh
```

## 发布流程

| 触发 | 动作 |
|---|---|
| push `main` | 质量门禁 |
| push `panel-vX.Y.Z` 标签 | 质量门禁 → 构建 Linux amd64 / arm64 → 创建 CNB Release 并上传 → 匿名下载校验 SHA256 → 回写升级清单 → 清理旧面板 Release |
| push `azapp` 分支 | Android APP 云端正式签名构建，发布到 `app-release` Release |

```bash
git tag panel-vX.Y.Z
git push origin panel-vX.Y.Z
```

发布协议（`scripts/panel-release.mjs`）：

- 只接受 `panel-v主版本.次版本.修订号` 形式的标签；版本号不得低于升级清单和已有 Release，不允许回退重发，同版本重跑只能补齐完全相同的附件。
- 以 Git ref（`refs/heads/ci-panel-release-lock`）的 CAS 操作作为发布锁，不设超时、不做抢占；一旦开始改动远端就不再自动解锁，出错时锁会保留，需人工核查后处理。
- Release 附件一经发布即不可变，同一标签重跑时只校验并跳过已存在的附件。
- 升级清单 `release/upgrade-manifest.json` 与发布锁在同一个原子 push 中写回 `main`，提交 `release: panel vX.Y.Z (CNB Release build)` 是发布完成的标志。
- 仓库只保留最新 1 个面板 Release；APP 的 `app-release` 不受影响。

## 仓库结构

| 路径 | 说明 |
|---|---|
| `cmd/server` | 面板主程序（`clupanel -c config.yaml`） |
| `cmd/agent` | 多节点 Agent |
| `cmd/desktop`、`internal/desktop` | Windows 桌面客户端 |
| `internal/modules` | 业务模块：网站、DNS、CDN、数据库、软件商店、MC 开服、证书、防火墙、漏洞扫描等 |
| `internal/selfcert` | 内置 CA、证书签发与旧自签证书迁移 |
| `internal/auth`、`internal/audit`、`internal/execx` | 认证与安全入口、审计日志、统一命令执行层 |
| `web/` | React 19 + HeroUI 前端，`web/dist` 入库并嵌入二进制 |
| `embed.go` | 前端产物嵌入与静态资源服务 |
| `scripts/` | 安装、卸载、冒烟测试、CI 质量门与发布协议 |
| `release/` | 在线升级清单，由 CI 维护 |
| `deploy/` | systemd 单元示例 |
| `docs/` | 设计与迁移文档 |

| 分支 | 说明 |
|---|---|
| `main` | 面板（Go 后端 + Web 前端）与 Windows 桌面客户端 |
| `azapp` | Android APP 源码 |
| `jiaoben` | 脚本应用仓库：`catalog.json` 应用清单加 `scripts/` 安装脚本，是软件商店的内置默认源 |

## License

[GPL-3.0](LICENSE)
