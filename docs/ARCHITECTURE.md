# 寒语馨面板 · 项目架构与技术参考

> 本文档是对 `webmblx` 仓库（`cnb.cool/hanyuxin/panel`）的系统性代码走读结果，涵盖架构分层、全部后端模块实现要点、三端客户端技术选型，以及本仓库沉淀的工程手法。
>
> 与既有文档的分工：
> | 文档 | 覆盖范围 |
> |---|---|
> | **本文（ARCHITECTURE.md）** | 整体架构、模块实现原理、代码走查结论 |
> | [API.md](API.md) | 开放 API 的 Token 获取与对外调用规范 |
> | [MCP.md](MCP.md) | MCP Server 协议接入与工具清单 |
> | [APP.md](APP.md) | Android APP 功能与鉴权会话协议 |
> | [DESKTOP.md](DESKTOP.md) | Windows 桌面客户端设计 |
> | [SCRIPT-REPO.md](SCRIPT-REPO.md) | 脚本应用仓库协议 |
> | [REVIEW.md](REVIEW.md) / [OPTIMIZATION.md](OPTIMIZATION.md) | 历史安全审查与优化记录 |

---

## 一、项目概览

### 1.1 定位

单二进制 Go 服务 + Vue3 SPA 的 Linux 服务器管理面板，覆盖**站点、数据库、运行时、Docker、终端、证书、防火墙、漏洞扫描与多节点运维**，配套 **Android APP** 与 **Windows 桌面客户端**。核心约束是「小内存服务器开箱即轻量」与「默认安全」。

### 1.2 规模快照

| 维度 | 数据 |
|---|---|
| 后端 Go | 100 个文件 / ≈ 30,400 行 |
| Web 前端 | 45 个文件 / ≈ 11,100 行 |
| Android（Kotlin） | 24 个文件 / ≈ 6,100 行 |
| 后端已注册 HTTP 路由 | **312 条**（面板）+ 13 条（桌面本地服务）= 325 |
| Go 依赖 | 38 个直接依赖（含 9 家云厂商官方 SDK、lego、gin、gorm） |
| 构建产物 | Linux 单二进制 ≈ 10–12 MB（前端已 embed） |
| 协议 | HTTP + WebSocket + JSON-RPC 2.0（MCP） |
| 许可 | GPL-3.0 |

### 1.3 技术栈

| 层 | 选型 |
|---|---|
| Web 框架 | Gin 1.12 |
| ORM / 存储 | GORM 1.31 + `glebarez/sqlite`（纯 Go 驱动，`CGO_ENABLED=0` 可编译） |
| 终端 | `gorilla/websocket` + `creack/pty` + `golang.org/x/crypto/ssh` |
| 证书 | `go-acme/lego/v4`（5 家 CA + 19 家 DNS provider） |
| 云厂商 SDK | 阿里云 / 腾讯云 / 华为云 / 百度云 / 火山 / 京东云 / Azure / AWS Route53 / Cloudflare |
| 系统指标 | `shirou/gopsutil/v4` |
| 对象存储 | `minio-go/v7` |
| 调度 | `robfig/cron/v3`（支持秒级 + 描述符） |
| 前端 | Vue 3.5 + Ant Design Vue 4.2 + Pinia 2.3 + Vite 5.4 + ECharts 6 + xterm 5.5 |
| 移动端 | Kotlin 2.0.21 + Compose BOM 2024.10.01（Material 3），无 GMS 依赖 |
| 桌面端 | `jchv/go-webview2`（纯 Go 封装 WebView2），无 CGO |

---

## 二、整体架构

### 2.1 进程与产物组成

```
┌──────────────────────────────────────────────────────────┐
│  浏览器 (Vue3 SPA)          │  Android APP (Compose)      │
│  web/dist → go:embed        │  OkHttp + WS                │
└──────────────┬───────────────┴──────────────┬─────────────┘
               │  HTTPS /api/**  +  WS /api/ws/**        │
┌──────────────▼──────────────────────────────────────────┐
│  cmd/server  寒语馨面板主程序（Linux x86_64 / arm64）     │
│  ┌────────────┐ ┌──────────┐ ┌──────────────────────┐   │
│  │ Gin 路由栈 │ │ 鉴权链   │ │  业务模块（16 个）    │   │
│  └────────────┘ └──────────┘ └──────────────────────┘   │
│  数据：SQLite(WAL) / settings KV / 审计 JSONL / 文件系统  │
└──────────────┬──────────────────────────────────────────┘
               │  WS 反连（Agent → 面板，无需入站开放）
┌──────────────▼──────────────────────────────────────────┐
│  cmd/agent  多节点 Agent（Linux）                        │
│  上报指标 15s / 执行命令 / 文件操作 / 交互终端           │
└──────────────────────────────────────────────────────────┘

┌──────────────────────────────────────────────────────────┐
│  cmd/desktop  Windows 桌面客户端（单 exe ~9MB）           │
│  WebView2 浏览器 + 本地回环服务 + 原生 SSH/SFTP/FTP      │
└──────────────────────────────────────────────────────────┘
```

三个可执行文件互相独立：`cmd/server`（面板）、`cmd/agent`（节点）、`cmd/desktop`（桌面端）。面板前端产物经 `embed.go` 的 `//go:embed all:web/dist` 嵌入二进制，部署时无需额外静态资源。

### 2.2 后端分层

```
cmd/server/main.go          装配层：配置 → DB → 鉴权 → 模块注册 → HTTP 服务
   │
   ├── internal/config      配置装载（config.yaml，自动生成）
   ├── internal/core        基础设施：DB、响应约定、KV、bootstrap、logger
   ├── internal/auth        认证授权：登录、会话、TOTP、扫码、绑定、API Token、RBAC
   ├── internal/audit       审计中间件 + 日志文件存储 + 查询/导出
   ├── internal/execx       命令执行唯一出口（含审计留痕、上下文取消）
   ├── internal/modules/*   16 个业务模块
   ├── internal/notify      通知渠道（SMTP / 6 种 IM Webhook）
   ├── internal/objectstore S3 兼容对象存储
   ├── internal/selfcert    面板 HTTPS 自签证书与中间 CA 签发
   ├── internal/sshfp       SSH 主机密钥 TOFU 指纹库
   ├── internal/archive     tar.gz 打包/解包（纯 Go）
   ├── internal/ai          OpenAI 兼容协议客户端（漏洞扫描用）
   └── internal/platform    平台差异（unix / windows 构建标签）
```

**模块间不互相 import**（除少数显式依赖），依赖一律通过构造函数注入，避免环状依赖：

| 注入关系 | 位置 |
|---|---|
| `cron` ← `node.ExecOnNode` | `main.go:115` — 计划任务可在远程节点执行 |
| `setting` ← `cert.Module` | `main.go:143` — 设置页的 HTTPS 配置复用证书模块 |
| `alert` ← `dashboard.MetricsProvider` + 节点指标回调 | `main.go:185-194` |
| `appstore` → `website` | `manage.go:16` — 容器一键反代到站点 |
| `cron`/`appstore` → `objectstore` | 备份远端归档 |

### 2.3 请求生命周期

以 `POST /api/sites`（创建站点）为例：

```
HTTP 请求
  │
  ├─ securityHeaders()                    CSP / X-Frame-Options / HSTS
  ├─ SetTrustedProxies(cfg.TrustedProxies) 默认不信任任何代理头
  ├─ authSvc.EntranceRequired()           校验 wm_entrance Cookie，缺失 → 302
  ├─ audit.Middleware(auditMod)           非 GET 请求记录（脱敏 + 中文动作名）
  ├─ authSvc.Middleware()                 校验 wm_session，取出 user/role 注入 ctx
  ├─ authSvc.RequireRole(...)             角色门禁（admin/operator/viewer）
  │
  └─ website.create()
       ├─ gin 绑定 + 参数校验
       ├─ 落库 Site 记录
       ├─ 生成 Nginx 配置 → writeConfWithCheck()
       │     ├─ 写文件
       │     ├─ nginx -t 校验
       │     └─ 失败 → 恢复原文件（原文不存在则删除）+ 回滚数据库
       ├─ DNS 自动解析（异步，不阻断建站）
       ├─ 防火墙放行 80/443
       └─ core.OK(c, site)
```

`/api/ws/*`（终端）与 `/api/ws/agent`（Agent 反连）走独立分支：前者走完整鉴权链，后者用节点 Token 鉴权、不走会话。

### 2.4 统一约定

| 约定 | 说明 |
|---|---|
| 响应格式 | `{code, msg, data}`；业务错误一律 **HTTP 200 + `code != 0`**（`internal/core/resp.go`） |
| 数据表 | SQLite，`journal_mode(WAL)`、`busy_timeout(5000)`、**连接池限 1**（消除 `SQLITE_BUSY`） |
| 跨模块配置 | 统一存 `settings` 表（KV，JSON 值），键常量集中在 `internal/core/db.go:20-46` |
| 命令执行 | **禁止直接 `os/exec`**，统一走 `internal/execx`（自带审计留痕与上下文取消） |
| 审计范围 | 只记非 GET/HEAD；递归脱敏；审计日志存文件而非数据库 |
| 凭据存储 | 服务端 AES-GCM（密钥独立于数据库）；桌面端 Windows DPAPI；Android 端 EncryptedSharedPreferences |

---

## 三、目录结构

```
.
├── cmd/
│   ├── server/main.go          面板主程序与模块装配
│   ├── agent/main.go           多节点 Agent（反连）
│   └── desktop/                桌面客户端装配层
│       ├── main.go             WebView2 启动、本地回环服务
│       ├── bridge.go           JS ↔ Go 绑定桥（9 个绑定）
│       └── scripts.go          注入脚本（bind shim、免密登录、自动填充）
├── internal/
│   ├── config/                 config.yaml 装载与默认值
│   ├── core/                   DB、响应、KV、bootstrap、logger
│   ├── auth/                   登录、会话、TOTP、扫码、绑定、API Token、用户
│   ├── audit/                  审计中间件与文件日志
│   ├── execx/                  命令执行出口
│   ├── modules/                16 个业务模块
│   │   ├── website/             Nginx 站点（含 nginx.go / proxy.go / backup.go）
│   │   ├── dns/                 多云 DNS（12 文件，9 家服务商）
│   │   ├── dbmgr/               MySQL / PostgreSQL 管理
│   │   ├── runtime/             运行时版本管理（宝塔式）
│   │   ├── appstore/            应用商店 + Docker + 隧道（16 文件，最大模块）
│   │   ├── term/                Web 终端 / Docker exec / SSH
│   │   ├── node/                多节点管理（含 SSH 自动安装）
│   │   ├── cert/                ACME 证书签发与续期
│   │   ├── firewall/            ufw / firewalld 抽象
│   │   ├── filem/               文件管理（分片上传、回收站）
│   │   ├── cron/                内置计划任务调度
│   │   ├── vulnscan/            漏洞扫描（OSV + AI）
│   │   ├── mcp/                 MCP Server
│   │   ├── setting/             系统设置、自升级、HTTPS
│   │   ├── alert/               告警规则引擎
│   │   ├── dashboard/           仪表盘指标采集
│   │   └── proc/                进程与 systemd 服务
│   ├── notify/ objectstore/ selfcert/ sshfp/ archive/ ai/ platform/
│   └── desktop/                桌面端实现
│       ├── store/               数据层（servers.json + DPAPI）
│       ├── remote/              SSH / SFTP / FTP
│       ├── local/               本地回环 HTTP/WS 服务
│       └── ui/                  壳页面与内嵌 xterm.js
├── web/                        Vue3 前端（api/ components/ layouts/ router/ stores/ views/）
├── app-android/                Kotlin + Compose 客户端
├── scripts/                    install.sh / uninstall.sh / smoke.sh / gencompose
├── docs/                       开发文档
├── deploy/ release/            部署与发布产物
├── Makefile                    构建目标
└── .cnb.yml                    CNB CI/CD 流水线
```

---

## 四、核心基础设施

### 4.1 配置（`internal/config`）

- 首次启动自动生成 `config.yaml`，写入随机**安全入口**（8 位 hex）与**随机监听端口**（10000–30000 区间内探测空闲端口），并持久化避免重启漂移。
- `server.secret`（32 字节 hex）用于终端凭据等本地加密；缺省时各模块自行生成独立密钥文件（`.term.key` / `.dns.key`，权限 0600）。
- `server.trusted_proxies` **默认空 = 不信任任何代理头**，`ClientIP` 一律取 TCP 对端地址——防止伪造 `X-Forwarded-For` 绕过登录锁定与限频。
- 配置文件权限 0600。

### 4.2 数据库（`internal/core/db.go`）

```go
dsn := "file:" + dataDir + "/panel.db" +
    "?_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=journal_mode(WAL)"
sqlDB.SetMaxOpenConns(1)   // 面板 QPS 低，单连接消除写冲突
```

核心表：`users`（bcrypt 密码 + TOTP 密钥 + 角色）、`sessions`（Token 主键、客户端类型 web/app、过期时间、最后在线）、`settings`（KV）、`terminal_logs`（终端命令逐条留痕）。审计表 `audit_logs` 已被废弃并由 `OpenDB` 主动 `DROP TABLE`（改存文件）。

### 4.3 认证与授权（`internal/auth`，822 行）

**三种角色**：`admin`（全权限）/ `operator`（全部操作功能，无用户管理）/ `viewer`（只读）。角色门禁由 `RequireRole` / `RequireAdmin` 组合实现。

| 机制 | 实现要点 |
|---|---|
| 密码 | bcrypt（`golang.org/x/crypto/bcrypt`） |
| 会话 | `wm_session` Cookie（web 24h）/ `Authorization: Bearer`（app 30 天滑动续期，剩余 <15 天自动续期） |
| 防爆破 | 15 分钟内失败 5 次锁定，**按「IP」与「IP+用户名」双维度计数**，10 分钟定期清理 |
| TOTP | RFC 6238；**记录已用时间步拒绝重放**（`uid:step`，超过 2048 条按时间清理） |
| 安全入口 | `wm_entrance` Cookie；缺失时 302 引导到 `/s/<code>`（防扫描爆破） |
| 扫码登录 | Web 生成二维码 → APP 扫码 → 浏览器确认 → Web 兑换会话 |
| APP 绑定 | `POST /auth/bind/generate` 生成一次性密钥 → `hanyuxin://bind?...` 深链 → 换取 30 天令牌 |
| API Token | 明文仅生成时展示一次，库中**只存 SHA-256 哈希**；支持按模块授权（`permRec.Mode == "custom"` 时按 scope 过滤） |

### 4.4 审计（`internal/audit`）

审计日志**从数据库改为文件存储**：按天分文件 JSONL（`data/audit/audit-YYYY-MM-DD.log`），保留 7 天；终端命令日志仍存数据库，保留 180 天。

| 设计点 | 实现 |
|---|---|
| 递归脱敏 | `maskValue` 递归下探 map/array，命中 `pass(word|wd|phrase)\|pwd\|secret\|token\|api[_-]?key\|private[_-]?key\|auth\|credential` 的键值打码 `******` |
| 大请求体 | 非 JSON 或超 8KB 只记长度 + SHA-256 前 8 字节摘要，不落原文 |
| 中文动作名 | 80+ 条正则映射表，把 `POST /api/tasks` 映射为「创建计划任务」 |
| 写入时机 | `c.Next()` **之后**才写——此时鉴权中间件已注入 `user` / `role` |
| 排除 | GET/HEAD 不记录；multipart/form-data 不预读 body（避免破坏文件上传） |
| CSV 导出 | UTF-8 BOM（Excel 中文识别）+ 字段加引号 + 内引号双写 |

### 4.5 命令执行出口（`internal/execx`）

全仓禁止直接使用 `os/exec`，一律走 `internal/execx`。该包统一提供：

- 上下文超时与取消（`RunShellContext`）
- 命令留痕（传给终端记录器）
- Unix / Windows 文件属主属性差异（`attr_unix.go` / `attr_windows.go` 构建标签隔离）

---

## 五、业务模块详解

### 5.1 website — Nginx 站点管理

**模型**：`Site`（名称唯一索引、类型 static/php/proxy、根目录、PHP socket、上游、locations JSON、域名列表、SSL 证书路径、强制 HTTPS、DNS 账户 ID、启用状态、系统站点标记）。

**核心手法 —— 写前校验 + 自动回滚**：

```
创建站点 → 落库 → 生成配置 → 写文件 → nginx -t
                                              ├─ 通过 → 继续
                                              └─ 失败 → 恢复原文件（原不存在则删除）
                                                        + 删除数据库记录
```

`nginxConfigSave` 同款：先备份 `.bak-<ts>`，校验失败自动还原。配置路径防穿越（`isSafeConfName` 禁 `/`、`\`、`..`、前导 `.`，必须 `.conf` 且等于 `filepath.Base`；`isConfDirAllowed` 仅允许两个固定目录）。

**其它要点**：面板自管文件前缀 `hanyuxin_`，停用时改后缀 `.conf.off`；系统站点导入用手写 `server {}` 块深度计数解析；建站自动异步 DNS 解析并放行 80/443。

**路由**（21 条）：`GET/POST /sites`、`PUT/DELETE /sites/:id`、`/sites/:id/{toggle,log,backup}`、`/sites/import`、`/sites/apply-cert`、`/sites/backups*`、`/sites/panel-proxy/toggle`、`/sites/nginx/{status,reload,action,install,configs,config,config/save}`。

### 5.2 dns — 多云域名解析

**spec 驱动注册表**：`PROVIDERS []providerSpec` 同时驱动前端动态表单与后端客户端构造，新增服务商只需加一条 spec。

| 服务商 | SDK |
|---|---|
| 阿里云 | `alibabacloud-go/alidns-20150109/v4` + `darabonba-openapi/v2` + `tea` |
| 腾讯云 DNSPod | `tencentcloud-sdk-go/.../dnspod/v20210323` |
| 华为云 | `huaweicloud-sdk-go-v3/services/dns/v2` |
| 百度智能云 | `baidubce/bce-sdk-go/services/dns` |
| 火山引擎 | `volcengine-go-sdk/service/dns` |
| 京东云 | `jdcloud-api/jdcloud-sdk-go/services/clouddnsservice` |
| Azure | `azure-sdk-for-go/sdk/resourcemanager/dns/armdns` + `azidentity` |
| AWS Route 53 | `aws-sdk-go-v2/service/route53` + `config` + `credentials` |
| Cloudflare | `cloudflare-go/v4` |

**凭据加密**：`DnsAccount.Fields` 存 AES-GCM 密文 hex，`json:"-"` 不回传；出参用 `AccountView` 只返回非敏感字段。密钥优先取 `config.server.secret`，否则 `dataDir/.dns.key`（0600）。

**幂等 Upsert**：值相同 → `skip`；存在不同值 → `update`；不存在 → `create`。zone 匹配取**最长后缀**。记录名归一化：小写 + 去尾点 + 还原 AWS 通配符转义 `\052` → `*`。

**路由**（14 条）：`/dns/providers`、`/dns/accounts` CRUD、`/dns/accounts/:id/{test,zones,records}`、`/dns/resolve`、`/dns/logs`。

### 5.3 dbmgr — MySQL / PostgreSQL 管理

**SQL 注入防护（DDL 场景）**：DDL 无法参数化，采用「白名单正则 + 标识符包裹」双重保险：

```go
identRe = ^[A-Za-z0-9_][A-Za-z0-9_$-]{0,62}$   // 库名/用户名字符白名单
mysqlIdent()  // 反引号包裹 + 剔除反引号
pgIdent()     // 双引号包裹 + 剔除双引号
sqlStr()      // 单引号加倍转义
```

**MySQL root 认证自动修复**：Debian/Ubuntu 的 mysql-server 默认 `root@localhost` 走 `unix_socket`。面板保留 unix_socket 免密入口，另建 `root@127.0.0.1` 走 TCP 密码登录，生成 `randHex(8)+"Mx"+randHex(8)` 强密码，**TCP 验证通过后才写入面板配置**。

**轻量化自适应 + 自动回滚**（`applyMySQLLightweight`）：

| 机器内存 | MySQL 调整 | PHP-FPM 调整 |
|---|---|---|
| ≤ 2GB | buffer_pool 32M + performance_schema OFF + max_conn 30 | `pm = ondemand`（worker 零常驻，空闲 10s 回收） |
| 2–4GB | buffer_pool 128M + max_conn 80 | 同上 |
| > 4GB | 不套用（保持发行版默认） | 同上 |

写入独立文件 `zz-hanyuxin-light.cnf`（不碰发行版默认），**重启探活失败自动删除配置并重启回滚**。PHP-FPM 改 `www.conf` 前备份 `.hanyuxin-bak`，探活失败自动还原。

**其它**：Debian 无 mysql 包时手动配置 MySQL 官方 APT 仓库（先 purge mariadb 释放 3306）；备份文件名白名单 `^db-(mysql|pg)-[A-Za-z0-9_]+-\d{8}-\d{6}\.sql\.gz$` 防路径穿越；恢复需 `force=true`；连接失败降级为 `installed:false` 而非 500。

**路由**（27 条）：`/dbmgr/{config,status,test,install-*,uninstall,backup*}`、`/dbmgr/mysql/{databases,users,grant}`、`/dbmgr/pg/{databases,users,grant}`。

### 5.4 runtime — 运行时版本管理（宝塔式）

支持 **Node.js / Go / Python / OpenJDK / PHP** 五种语言的多版本独立安装、切换默认版本、卸载。

**策略模式注册表**：`langDef` 以**函数成员**（`List` / `Resolve` / `InstallOverride` / `UninstallOverride` / `NoDefault`）封装语言差异，`init()` 中注册五种语言。新增语言只需加一条 def。

**镜像源体系**：Node.js（阿里 / 腾讯 / 腾讯云内网 / nodejs.org / 清华 / 中科大）、Go（阿里 / go.dev / goproxy.cn / 腾讯 / 中科大）、Python（npmmirror 二进制 / GitHub python-build-standalone / ghfast / gh-proxy）、OpenJDK（清华 Adoptium / 华为云）、PHP（搜狐 / php.net）。下载统一走 `execDownload`，支持 `ghfast` / `ghproxy` 前缀加速。

**PHP 差异化安装**：Ubuntu → `ppa:ondrej/php`；Debian → `packages.sury.org`（按 codename）；RHEL 系 → `remi-release-<el>.rpm` + `dnf module enable php:remi-<ver>`。安装后 `systemctl is-active` 必须为 `active`，否则报错并拉 `journalctl` 30 行日志返回前端。

**版本排序**：`versionNums` 提取三段数值比较，避免字符串比较跨位数出错。

**路由**（15 条）：`/runtimes`、`/runtimes/:lang/{versions,install,set-default,registry,pypi,composer,pecl}` 等。

### 5.5 appstore — 应用商店 + Docker + 隧道（最大模块，16 文件 / ≈ 8,900 行）

**四种安装形态**（`Template.Kind`）：

| kind | 说明 |
|---|---|
| `compose` | 生成 Compose YAML → `docker compose up -d` |
| `native` | 原生二进制：下载 → 解压 → systemd 单元 → 软链 `/usr/local/bin` |
| `package` | 系统包：`apt-get` / `dnf` / `yum` |
| `script` | 一键安装脚本（URL 拉取或上传），执行留痕 |

**声明式远程清单**：用户自建仓库源只需提供一份 JSON 清单（`remoteApp` 为纯数据，无代码），后端 `remoteToTemplate()` 转成本地 `Template`。源上限 20 个、单清单 1MB、单清单 200 个应用。

**Compose YAML 文本级操作**（不解析 YAML，避免依赖与语义丢失）：

- `applyDockerMirror` 改写 `image:` 行——正则用 `[ \t]` 而非 `\s`，避免跨行吞掉换行破坏 YAML
- `applyResourceLimits` 注入 `mem_limit` / `cpus`
- 非标准缩进**原样返回不注入**，保持安全默认

**工程细节**：

- `aptInstallMu` 全局互斥锁——apt/dpkg 锁竞争必然失败
- 安装失败统一 `fail()` 闭包 `os.RemoveAll(dir)` 清理
- native 安装后验收：`enable --now` → sleep 2s → `is-active` 必须 active
- 工具类应用（`Tool=true`）只软链，**不创建 systemd 服务**
- 防火墙自动放行改为可选勾选；**数据库类应用永不自动放行**（mysql/maria/postgres/redis/mongo/memcached/rabbitmq）
- 容器名 / 镜像名 / registry 均有字符白名单（拒绝 `/\ "';$` 与 `;|&amp;\`$`）

**隧道模块（ReTunnel + FRP 兼容）**：配置接管流程 = 备份 → 写 → 语法校验 → 失败回滚 → 可选重启。校验按工具分：`frps/frpc verify -c` / TOML 解析 / YAML 解析 / INI 解析 / ReTunnel 语义校验（strict unmarshal 模拟 `config.LoadServer`）。卸载目录安全校验 `rtSafePurgeDir`：仅允许 `/opt` `/srv` `/root` `/home` `/var/lib` `/etc/retunnel` `/var/log/retunnel` 前缀 + **深度 ≥3**，且面板自身 `/opt/hanyuxin` 受保护。

**Docker 管理**（87 条路由，含模板 / 容器 / 镜像 / 编排 / 网络 / 卷 / 仓库 / 设置）：备份恢复带回滚点（恢复前打包当前数据为 `<name>-rollback-<ts>.tar.gz`）；named volume 导出用 `docker run --rm -v v:/source:ro -v dst:/backup alpine tar czf`。

**路由**（87 条）：`/api/apps/**` 与 `/api/apps/docker/**`、`/api/apps/tunnel/**`、`/api/apps/scripts/**`。

### 5.6 term — 终端（Web Shell / Docker exec / SSH）

**三个 WebSocket 端点**：`/api/ws/terminal`（本机 PTY）、`/api/ws/docker-exec`（容器 exec）、`/api/ws/ssh`（SSH 远程）。

**安全设计**：

| 项 | 实现 |
|---|---|
| 写串行化 | `wsWriter` 用 `sync.Mutex` 保证 gorilla/websocket 单写者（输出协程 / 空闲提醒 / 退出帧可能并发写） |
| Origin 校验 | `Origin.Host == r.Host` 同源；空 Origin 放行 |
| 帧大小 | 单帧读上限 64KB，防大帧攻击 |
| 命令留痕 | 按回车逐行落库，剥离 ANSI 转义，掩码 `--password` / `PWD=` / `TOKEN=` / `API_KEY=` 等敏感参数，单行截断 500 字符 |
| 凭据加密 | AES-GCM，密钥取 `config.server.secret` 或 `dataDir/.term.key`（0600） |
| 主机指纹 | `sshfp.Callback` TOFU——首次记录、不一致拒绝，并提供重置入口 |
| 空闲管理 | 10 分钟告警帧、15 分钟自动断开 |
| 角色门禁 | 终端为系统 shell，**viewer 角色禁用**（`RequireRole(admin, operator)`） |

`SSHHost` 出参用 `HostView`——凭据不回传，只给 `HasPassword` / `HasKey` 布尔标记。

### 5.7 node — 多节点管理

**反连模型**：Agent 主动连面板（`GET /api/ws/agent`），无需在节点侧开放入站端口。Token 走**握手后首条 `hello` 消息**，不进 URL——避开反代访问日志与进程参数（面板同时兼容旧版 query 方式）。

**Hub 并发模型**：`sync.Mutex` 保护 `conns` / `pending` / `pendingFile` / `terms` 四张表；`execSeq` / `termSeq` 用 `atomic.Uint64` 生成请求 ID；请求-响应通过 `chan execResult`（缓冲 1）+ `select` + 超时完成，`defer` 清理 pending 防泄漏。

**指标聚合**：`NodeMetric` 原始样本（15s/次）→ `NodeMetricHourly` 小时聚合（`MAX(hour)` 作水位线 + `HAVING COUNT(*) >= 2` + 唯一性检查去重）。原始指标保留 3 天，每小时 prune。

**SSH 自动安装 Agent**（`sshinstall.go`）：凭据即用即弃（不落库、不写日志，仅审计记 host/user/name）；TOFU 主机指纹防中间人；面板预取同一 URL 计算 SHA256 与远端 `sha256sum` 比对（面板侧预取失败则跳过并告警不阻断）；覆盖运行中的 agent 前先 `systemctl stop` + `pkill` 规避 ETXTBSY。

**路由**（8 条）：`/api/nodes`、`/api/nodes/token`、`/api/nodes/ssh-install`、`/api/nodes/:id/{metrics,metrics/hourly,exec}`。

### 5.8 cert — SSL 证书（ACME）

**支持的 CA**（5 家）：Let's Encrypt、ZeroSSL、Google Trust Services、SSL.com、LiteSSL（亚数 TrustAsia）。**19 家 DNS provider**（lego 内置）。

**关键实现 —— env 注入串行化**：lego 的 DNS provider 通过**环境变量**读凭据，而 `os.Setenv` 是进程级全局状态，并发签发会串凭据。因此用 `dnsEnvMu sync.Mutex` 串行化整个签发流程，`cleanup()` 闭包统一 `Unsetenv` + 解锁。

**其它要点**：

- 每 CA 独立账户文件（`account_<ca>.key/json`），Let's Encrypt 沿用旧名保证存量账户无缝续用
- 私钥与证书**公钥配对校验**（解析私钥 → `x509.MarshalPKIXPublicKey` 比对），不匹配直接拒绝。**注意：私钥解析分支有误，实测只有 EC SEC1 格式能通过，见 [REVIEW-FOLLOWUP.md](REVIEW-FOLLOWUP.md) N2**
- **自动续期**：后台 goroutine 首延迟 1 分钟、之后每 6 小时检查，ACME 证书剩余 <30 天自动重签（沿用 meta 中的 DNS 凭据与挑战类型）
- 到期告警去重：同域名 7 天只告警一次
- IP 证书：仅 Let's Encrypt + 强制 `shortlived` profile（~6 天有效期），不支持 DNS-01
- EAB：`caSpec.EAB == "required"` 时强制 kid+hmac；hmac 尝试 4 种 base64 变体解码
- 文件权限：证书 0644、私钥 0600、目录 0700、meta 0600

**路由**（6 条）：`GET /certs`、`POST /certs/{issue,upload}`、`DELETE /certs/:domain`、`GET /certs/{cas,dns-providers}`。

### 5.9 firewall — 防火墙（ufw / firewalld 抽象）

**DB 为权威源**：`FirewallRule` 表是面板托管规则的唯一真相，系统实际状态通过重放参数数组对齐。

**参数数组替代 Shell 拼接**：`Applied` 字段存 `[]string` 而非命令字符串——旧版 `Shell` / `RemoveShell` 字段已废弃且不再回放（存在拼接注入风险）。firewalld 富规则同样以参数数组生成。

**防自锁**：`ensureBase()` 在 sync/install 时先放行**实际 SSH 端口**（探测 `sshd_config` 与 `ss -tlnp`）与**面板端口**（从 `cfg.Server.Listen` 解析）。建站启站也会自动放行 80/443。

**来源地址严格校验**：含 `/` 必须为合法 CIDR，否则必须为合法 IP，拒绝一切其它形态。端口范围 1–65535 且 `lo < hi`。

**其它**：老版本 ufw 不支持 `comment` 子命令时自动去注释重试；firewalld 遇 `ALREADY_ENABLED` 视为成功；规则表为空时 `seedIfEmpty()` 导入系统现有放行规则（避免升级后列表空白）；防扫描端口集 `{21,23,135,137,138,139,445,3389}` + SSH `ufw limit` 限速。

**路由**（9 条）：`/firewall/{status,rules,rule,rule/:id,rules/import,rules/export,sync,anti-scan,install}`。

### 5.10 filem — 文件管理

**★ 面板自身数据保护**：`deniedPrefixes`（数据目录 + `config.yaml`）**任何角色（含 admin/operator）都不可经文件接口访问**——防止绕过备份权限直取 `panel.db`（含明文会话与 API Token）与 `config.yaml`（含加密密钥）。

**★ 分片上传原子替换**：`uploadFinish` 先校验全部分片存在 → 流式合并到同目录临时文件 → `os.Rename` 原子覆盖目标。修复了旧实现 `os.Create` 截断目标文件为 0 的缺陷。

**其它**：删除先 `os.Rename` 到 `dataDir/recycle`（跨磁盘失败回退 `os.RemoveAll` 并提示）；根路径禁止删除/改名；读大小限 2MB；分片总数上限 4096；上传会话 ID 白名单 `^[a-f0-9]{32}$`；启动 + 每 24h 清理超 24h 未完成分片。

### 5.11 cron — 计划任务

**不写系统 crontab**，完全内置调度引擎。`robfig/cron/v3` Parser 支持**秒级 + 描述符**（`SecondOptional | Minute | Hour | Dom | Month | Dow | Descriptor`）。

**任务类型**（7 种）：`shell` / `backup_dir` / `visit_url` / `backup_db` / `log_rotate` / `sys_update` / `docker_prune`。

**并发与可终止**：`m.running map[uint]*runHandle` 记录运行中实例；`!t.Concurrent` 时新触发写 `skipped` 日志直接返回；每任务持有 `context.CancelFunc`，`DELETE /tasks/:id/running` 触发取消，状态判为 `stopped`，超时判为 `timeout`。**运行中的任务不允许删除**。

**其它**：cron 表达式写入前先 `parser.Parse` 校验；`fail_streak` 用 gorm 原子表达式 `fail_streak + 1` 递增，达阈值时 `go notify.Send`（异步不阻塞）；日志保留 90 天，每日 3:00 由内置 cron 任务清理；shell 命令用 `shQuote()` 单引号包裹。

**路由**（9 条）：`/tasks` CRUD、`/tasks/:id/{toggle,run,logs}`、`/tasks/:id/running`、`/task-logs/:id`。

### 5.12 vulnscan — 安全中心（漏洞扫描）

**双数据源**：OSV.dev 确定性匹配（`POST https://api.osv.dev/v1/query`，免 Key）+ AI 辅助研判（OpenAI 兼容 `/chat/completions`）。

| 设计点 | 实现 |
|---|---|
| OSV 并发 | 16 worker；同 `name+ecosystem+version` 查询去重共享结果；**先做一次探测查询验证连通性**，避免几百次无效请求 |
| HTTP 连接池 | 自定义 `Transport` 调大 `MaxIdleConnsPerHost=32`（默认 2 会反复重建 TLS 握手） |
| AI 限流 | 每批 8 个组件，**并发上限 3**（免费通道并发/频率限制低，全量并行会 429）；429 按 15s/30s 指数退避重试最多 2 次，其他错误 3s 快速重试 |
| **防 AI 幻觉** | AI 返回的 finding **必须带 CVE 编号**（正则 `CVE-\d{4}-\d{4,}`），否则不入库；severity 越界归一为 medium |
| 发行版策略 | 报告 prompt 显式提示「Debian/RHEL 对低优先级 CVE 不回补丁，组件已是仓库最新版本时 OSV 仍会命中，属发行版策略而非未修复」——避免误报 |
| 无修复预检 | apt 系升级前用 `apt-cache policy` 比较 `Installed` 与 `Candidate`，相同则归类为 noFix |
| 升级防挂起 | `DEBIAN_FRONTEND=noninteractive apt-get install -y --only-upgrade -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold` |
| 修复互斥 | `fixMu` 保证同时仅一个修复任务；日志落 `data/vulnscan/fix-<ts>.log`（保留最近 10 个），面板重启后可回看 |
| 单次扫描互斥 | `m.scanning` 布尔 + mutex，重复触发返回 HTTP 409 |
| panic 恢复 | `execute()` 中 `defer recover()` 转 `failScan` |
| 上下文控制 | `notablePkgRe` 正则筛选网络面/核心组件（openssl/openssh/nginx/docker/php…），避免全量包清单撑爆 AI 上下文 |

**路由**（12 条）：`/vulnscan/{summary,status,findings,history,run}`、`/vulnscan/findings/:id/ignore`、`/vulnscan/{config,ai/test,osv/test,fix,fix/status}`。

### 5.13 setting — 系统设置 / 在线自升级

**★ 面板备份用 POST 而非 GET**：备份含 `panel.db`（明文会话与 API Token）、`config.yaml`（安全入口 + 加密密钥）与托管证书，非 admin 不可获取；用 POST 避免浏览器预加载/缓存与第三方页面直接引用触发下载。

**★ 自升级完整性链**：

```
下载（必须 HTTPS，防明文降级投递二进制）
  → 多地址依次回退
  → gzip magic 1f 8b 自动识别解压
  → 流式 SHA256 校验（SHA256 缺失直接拒绝）
  → 流式拷贝备份当前二进制（避免 100MB 读入内存顶爆 GOMEMLIMIT 64MiB）
  → os.Rename 原子替换
  → 响应先行，800ms 后异步重启
```

**★ 备份/恢复回滚点**：`panelRestore` 流程 = 上传 zip → 解包校验 → **先打包当前数据为回滚点** → 生成 `restore.sh` → `setsid nohup` 脱离执行（停服→替换→启动→清理）→ HTTP 立即返回。数据库快照用 `VACUUM INTO` 生成一致性快照。

**其它**：ACME 签发时临时停 nginx（`defer` 恢复，面板异常退出前 defer 也会尝试拉起 nginx，避免全部站点中断）；密码强度 ≥8 位且同时含字母与数字；改密后注销除当前会话外的所有会话并删除 `initial_admin.txt` 明文凭据文件；版本比较逐段数值，防误降级。

**路由**（18 条）：`/setting/{info,password,profile,name,app-config,tls/status,tls/apply,upgrade/check,upgrade/apply,panel-backup,panel-restore,panel-restore/rollback,api-token}`。

### 5.14 mcp — MCP Server

**协议**：MCP Streamable HTTP over **JSON-RPC 2.0**，协议版本 `2025-03-26`。支持 `initialize` / `notifications/initialized` / `tools/list` / `tools/call`，以及**批量请求（数组）**。

**★ 回环调用 + 进程级随机标记**：MCP 工具不直接执行，而是**回环 HTTP 调用面板自身 API**，转发请求方的 `Authorization` 与 `Cookie`——因此权限判定与审计与会话操作完全一致。请求头带 `X-MCP-Loopback: core.LoopbackSecret()`，该值是**进程启动时生成的 32 字节随机 hex**（早期版本固定为 `"1"`，会被同机反向代理后的外部请求伪造）。

**10 个工具**：`panel_status`、`list_sites`、`create_site`、`delete_site`、`toggle_site`、`list_nodes`、`node_exec`、`list_runtimes`、`install_runtime`、`api_request`（万能 REST 调用，强制 path 以 `/api/` 开头）。

**其它**：Token 只存 SHA-256 哈希，明文仅生成时展示一次；`api_request` 无固定 scope，需至少授权一个模块；响应体 `io.LimitReader(4MB)`；回环 TLS 跳过校验（面板证书为自签/私有 CA）。`/api/mcp/agent-guide` 生成面向 Claude Code / Codex / Cursor / Trae 的配置说明与 5 种证书信任方案。

### 5.15 其余模块

| 模块 | 要点 |
|---|---|
| **dashboard** | gopsutil 采集 7 类指标，3 秒采样，600 条环形缓冲（≈30 分钟），API 只返回最近 120 条；网络速率用 IOCounters 差分除时间差，负值归零 |
| **alert** | 30 秒 ticker 评估；指标白名单（cpu/mem/disk/load1）；持续 N 分钟判定用内存 map 记录首次成立时刻；冷却最小 5 分钟（`LastFiredAt` 落库，重启后仍有效）；删除规则级联删事件 |
| **proc** | systemd 服务名白名单 `^[A-Za-z0-9@._\-]+\.service$` + 动作限 `start/stop/restart/enable/disable`——双层约束防注入；`list-unit-files` 与 `list-units` 合并得 enabled 状态；进程列表限 100 条 |
| **notify** | SMTP（465 隐式 TLS / STARTTLS 双模式）+ 6 种 IM Webhook（钉钉/企微/飞书/Server酱/Bark/Telegram/通用）；掩码值 `******` 语义表示「未修改」；共享 HTTP 客户端 15s 超时防悬挂 goroutine |
| **objectstore** | minio-go；上传超时 30 分钟，连通性检查 15 秒；对象键前缀默认 `backups/` |
| **selfcert** | 自签 10 年（含公网 IP SAN）或中间 CA 交叉签发；公网 IP 判定排除回环/链路本地/RFC1918/169.254/ULA；出口 IP 双路径探测（UDP Dial 取本地地址 + 外部 HTTP 服务）；CA 签发有效期 = `ca.NotAfter - 24h` |
| **sshfp** | SSH 主机密钥 TOFU 指纹库（SPKI SHA-256），供 term 与 node 模块共用 |

---

## 六、三端客户端

### 6.1 Web 前端（`web/`）

**工程**：Vue 3.5 + Ant Design Vue 4.2 + Pinia + Vue Router + Axios + Vite 5.4。

**★ `antd-compat.ts` 兼容层**：项目历史使用 Element Plus，迁移到 Ant Design Vue 后通过兼容层保持业务视图 `<script setup>` 零改动：

- `ElMessage` → 映射到 antd `message.*`
- `ElMessageBox.confirm/prompt` → 用 `Modal.confirm` + `h()` 渲染 Input 实现 prompt
- 约 **60 个 Element Plus 图标名 → Ant Design Icons 别名**（`DashboardOutlined as Odometer`、`GlobalOutlined as Connection` 等）
- 自研 `v-loading` 指令（插入 `.wm-loading-mask` 遮罩）

**分包策略**（`vite.config.ts`）：`vendor-vue` / `vendor-antd` / `vendor-echarts` / `vendor-xterm` 四个手动 chunk——**登录页无需下载 echarts 与 xterm**。

**组件体系**（`web/src/components/`，全局注册，业务视图免 import）：

| 组件 | 作用 |
|---|---|
| `WmPageHeader` | 页头（eyebrow 分组名 + 标题 + 描述 + 插槽） |
| `WmSectionCard` | 区块卡容器（配 10 套模块色板） |
| `WmStatCard` | 指标卡（tone / progress / skeleton） |
| `WmStatusPill` | 状态徽标——内置语义映射表（`online→success`、`running→info`、`offline→muted`、`failed→danger` 等） |
| `WmEmptyState` / `WmNotice` / `WmCodeBlock` / `WmToolbar` | 空态 / 提示条 / 代码块 / 工具条 |
| **`WmTable`** | 表格适配器——把旧 `<el-table-column>` 风格模板**编译成** antd `columns`：递归展开 Fragment/v-for 识别条件列、`#default="{row}"` 插槽包装成 `customRender`、`type="selection"` 自动装配 `rowSelection`、自动算 `scroll.x` |
| `AppBindDialog` | 绑定 APP 对话框——生成绑定密钥 → 渲染 `hanyuxin://bind?...` 二维码 → 2 秒轮询绑定状态；另提供「复制绑定信息」供桌面客户端粘贴导入 |

**设计令牌**（`web/src/style.css`，46KB）：`--wm-primary #0d9488` 青绿主色、10 套模块色板（各带 `-soft` 浅底变体）、圆角/间距/阴影三级、`html.dark` 暗色覆盖。ECharts 通过 `chartPalette()` 运行时读 CSS 变量实现明暗跟随。`index.html` 内联脚本在首屏前读 `localStorage` 加 `dark` class 防闪烁。

**i18n**：自研轻量字典（`src/i18n.ts`），**未引入 vue-i18n**；zh-CN 为主、en 为辅，目前仅覆盖菜单/登录页/通用操作词，业务文案仍为中文。

**路由**（22 条）：`/dashboard`、`/website`、`/dns`、`/databases`、`/firewall`、`/security`、`/certs`、`/cron`、`/files`、`/terminal`、`/proc`、`/tunnel`、`/nodes`、`/alerts`、`/softstore`、`/dockerstore`、`/notify`、`/users`（admin）、`/setting`、`/login`。全部懒加载 + 全局前置守卫（`fetchMe()` 判登录、`meta.admin` 判角色）。

**终端实现**（`views/term-session.ts`）：`class TermTab` 封装「一个标签 = 一个 WebSocket + 一个 xterm 实例」；5 套主题；xterm 配置 scrollback 5000；`FitAddon` + `ClipboardAddon`；选中即复制；Ctrl+Shift+V/F/K 由 `attachCustomKeyEventHandler` 交还全局。WS 端点三选一（SSH / 本机 PTY / 容器 exec）。

### 6.2 Android APP（`app-android/`）

**技术**：Kotlin 2.0.21 + Compose BOM 2024.10.01 + Material 3，minSdk 26 / targetSdk 35 / compileSdk 35，versionName 1.3.2。**无 GMS 依赖**——扫码用 CameraX + ZXing 纯 Java。

**依赖**：OkHttp 4.12（含 WebSocket）、kotlinx-serialization 1.7.3、kotlinx-coroutines 1.9.0、biometric 1.1.0、security-crypto 1.1.0-alpha06、CameraX 1.4.1、zxing-core 3.5.3。**无 Retrofit / Hilt / Navigation-Compose**。

**★ 导航：自研 Overlay 覆盖式路由栈**（未用 Navigation-Compose）：

```kotlin
object Router {
    sealed class Route { AddServer, Scanner, Login, BindLogin, QrApprove, Editor, Alerts,
        Sites, Databases, AppStore, Docker, Terminal, Cron, Proc, Nodes,
        Firewall, Certs, Audit, Notify, Users, Settings }
    private val _stack = MutableStateFlow<List<Route>>(emptyList())
    fun push(r: Route) / fun pop()
}
```

`RootApp()` 取 `stack.lastOrNull()` 作为当前覆盖层，`when(o)` 分发；`BackHandler(enabled = overlay != null) { Router.pop() }` 实现系统返回键逐层回退。

**底部五 Tab**：概览（Speed 图标）/ 服务（Language）/ 运维（Settings）/ 文件（Folder）/ 我的（Person）。Tab 1「服务」是 5 张卡的宫格入口（网站/数据库/软件商店/Docker/终端），Tab 2「运维」是 9 张卡（计划任务/告警/进程/节点/防火墙/证书/审计/通知/用户）。设计意图：**复刻 Web 端的功能分组，但不复刻每个二级页的完整编辑能力**（如站点创建、证书签发在 APP 内引导至 Web 端）。

**网络层**（`data/ApiClient.kt`）：

- 按 `host|token|pin` 复用 `OkHttpClient`（`ConcurrentHashMap`）
- **TOFU 信任锚**：自签证书首次连接记录 SPKI SHA-256 Base64 指纹，之后不一致直接抛 `CertificateException("TOFU_PIN_MISMATCH: ...")`；配套 `hostnameVerifier { _, _ -> true }`
- `PanelClient` 解包 `{code,msg,data}`；HTTP 401 或 `code==401` → `UnauthorizedException`；`code!=0` → `ApiException(bizCode, msg)`
- 拦截器注入 `Authorization: Bearer <token>` 与 `Cookie: wm_entrance=<entrance>`
- 连接 15s / 读取 120s 超时；`StreamBody` 流式上传不把整文件读进内存

**本地存储**（`data/ServerStore.kt`）：全部落 `EncryptedSharedPreferences`（`AES256-SIV` 键 / `AES256_GCM` 值），含服务器列表、按 host 分键的 Token、TOFU 指纹、lastHost、生物识别开关。

**安全**：单 Activity（`FragmentActivity`，生物识别 `BiometricPrompt` 需要）；`LockGate` 生物识别门（`BIOMETRIC_WEAK or DEVICE_CREDENTIAL`）；深链 `hanyuxin://` scheme；`usesCleartextTraffic="true"` 允许明文 HTTP 面板。

**终端**：OkHttp WebSocket 连 `/api/ws/terminal`，**行模式**（非全屏 PTY）——输出走 `LazyColumn` 并做 ANSI 清洗（正则去 CSI/OSC/单字符序列），输入按 `{"type":"input","data":"cmd\n"}` JSON 帧发送。

### 6.3 Windows 桌面客户端（`cmd/desktop` + `internal/desktop`）

**技术选型**：`github.com/jchv/go-webview2`（纯 Go 封装 WebView2，无 CGO/DLL）——复用面板 Go 技术栈，`go build` 直出单 exe；相比 Wails v2（过重）、C#/WinForms（需 .NET 运行时）、Electron（100MB+）更轻。

**装配流程**（`cmd/desktop/main.go`）：

```
1. 准备 dataDir（%AppData%\HanyuxinPanel\desktop，0700）
2. Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--ignore-certificate-errors")
   —— 放行面板自签证书，仅本进程生效，不影响系统浏览器
3. store.Load(dataDir) 读服务器列表
4. 本地服务：随机 64 hex 令牌 → net.Listen("tcp", "127.0.0.1:0")
   → mgrOrigin = http://127.0.0.1:<port>
5. webview2.NewWithOptions{DataPath: ProfileDir, AutoFocus, 1280×840 居中}
6. bridge.register() 注册 9 个 JS 绑定
7. w.Init(bindShimScript) 注入兼容脚本
8. w.Init(homePillScript) 注入悬浮「⌂ 服务器管理」按钮
9. w.Navigate(mgrOrigin) → w.Run()
```

**★ `window.external` 兼容处理**：新版 WebView2 运行时中 `window.external` 是只读宿主对象，go-webview2 内置 Bind stub 的 `window.external.invoke` 赋值被**静默忽略**——所有绑定调用抛 `TypeError`，表象是管理页按钮全部没反应。`bindShimScript` 重新包装全部绑定，直接走 `window.chrome.webview.postMessage(JSON.stringify({id, method, params}))`，回调存储沿用 `window._rpc` 的 `nextSeq` 序号，**协议与库默认实现一致，Go 侧无感**。

**绑定清单**（`cmd/desktop/bridge.go`）：`appInfo`、`srvList`、`srvSave`、`srvDelete`、`srvImport`、`srvOpen`、`srvProbe`、`appHome`、`appOpenExternal`。

**免密登录**（`autoBindScript`）：文档创建即探测 `GET /api/auth/bind/status` → 未登录则 `POST /api/auth/bind/login`（`set_cookie:true`）→ 面板端 `Set-Cookie` 下发 HttpOnly `wm_session` → `location.reload()`。降级兼容：旧版面板不返回 Set-Cookie 时用 JS 写 Cookie。防循环：`sessionStorage` 存 `hxyBindState`，10 分钟内最多 3 次。

**账密自动填充**（`autoFillScript`）：用 `Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call()` 赋值并派发 `input`/`change` 事件——**不自动提交**（留 TOTP 余地）；40 次重试后放弃。

**★ 本地服务三层鉴权**（`internal/desktop/local/server.go`）：

1. **Host 校验**——必须恰为 `127.0.0.1:<port>`（防 DNS rebinding 读取响应）
2. **Origin 校验**——带 Origin 头时其 host 必须等于本服务 host（防恶意网页跨站借用）
3. **令牌校验**——`/fs/*` 与 `/ws/ssh/*` 必须带 `?t=<token>`，用 `crypto/subtle.ConstantTimeCompare` **常量时间比较**

**★ 凭据加密：Windows DPAPI**（`internal/desktop/store/secret_windows.go`）：直接 syscall 绑定 `crypt32.dll!CryptProtectData` / `CryptUnprotectData` + `kernel32.dll!LocalFree`；密文格式 `"dpapi:" + base64(std)`；作用域 **CurrentUser**（换用户或换机器不可解密）。明文永不落盘，列表接口只回 `has_password` / `has_key` 布尔。

**远端层**（`internal/desktop/remote/`）：

| 文件 | 实现 |
|---|---|
| `fs.go` | 统一 `FS` 接口（`List/Mkdir/Remove/Rename/Download/Upload/Close`），`OpenFS(sv, mode)` 按模式选 FTP 或 SFTP |
| `ssh.go` | `golang.org/x/crypto/ssh`；密码或私钥（PEM）二选一；`HostKeyCallback: ssh.InsecureIgnoreHostKey()`（TOFU 策略），成功后写 `known_hosts.json` 留痕 |
| `sftp.go` | `pkg/sftp`；**递归删除自实现**（FTP/SFTP 本身不提供） |
| `ftp.go` | `jlaffaye/ftp`，被动模式；FTP 条目类型映射为 Unix 风格权限串；**明文协议，FTPS 规划中** |

**壳页面**（`internal/desktop/ui/app.html`，671 行纯原生 JS）：侧栏三视图（服务器管理 / 多标签终端 / 文件管理），无框架。内嵌 `xterm.js`（282KB）+ `xterm.css` + `addon-fit.js`（go:embed 单 exe 分发）。

---

## 七、Agent 协议

`cmd/agent/main.go` — 单文件 533 行的反向连接 Agent。

### 7.1 连接与鉴权

```bash
hanyuxin-agent -s ws://<面板IP>:<端口> -t <token> [-name <节点名>] \
                [-ca-pin <SPKI指纹>] | [-token-file <路径>]
```

| 设计点 | 实现 |
|---|---|
| Token 不进 URL | 握手后首条 `hello` 消息携带 token 与节点名（避开反代访问日志与 `ps` 命令行）；`-token-file`（0600 文件）优先于 `-t` |
| TLS 校验 | 默认 `InsecureSkipVerify` 并打印醒目告警——中间人可冒充面板向本机下发 root 命令；配置 `--ca-pin`（SPKI SHA-256，hex 或 base64）后**强制校验** |
| 断线重连 | 3 秒起退避，**成功连接后重置**（避免一次抖动后长期卡在 30s 上限） |
| 心跳 | 指标每 15 秒上报一次 |

### 7.2 消息类型

| 方向 | type | 说明 |
|---|---|---|
| Agent → 面板 | `hello` | 注册（hostname / os / arch / version / token / name） |
| Agent → 面板 | `metric` | 指标采样（CPU / 内存 / 网络 / 负载） |
| Agent → 面板 | `exec_result` / `file_result` | 命令与文件操作结果回传 |
| Agent → 面板 | `term_out` | 终端输出（base64，`DataB64` 标记） |
| 面板 → Agent | `exec` | 执行 shell（带 `timeout_sec`） |
| 面板 → Agent | `file` | 文件操作（`ls` / `read` / `write` / `delete`） |
| 面板 → Agent | `term_open` / `term_in` / `term_close` | 交互式终端生命周期 |

### 7.3 文件操作安全边界

Agent 管理通道**等效 root**（面板本就具备下发任意命令的能力），因此文件接口不做路径白名单，仅：拒绝 `..` 字面量、读文件限 8MB、删除需 `force=true`、系统关键目录（`/`、`/bin`、`/etc`、`/usr`、`/var` 等）本身不可删。

连接断开时 `cleanupTerms()` 杀掉全部终端子进程，避免残留交互 shell。

---

## 八、构建与发布

### 8.1 Makefile 目标

| 目标 | 说明 |
|---|---|
| `make build-web` | `cd web && npm install && npm run build` → `web/dist`（被 go:embed 消费） |
| `make build` | 本机构建 `bin/hanyuxin(.exe)`，`CGO_ENABLED=0` |
| `make linux` / `make linux-arm64` | 交叉编译 Linux（含前端） |
| `make agent` / `make agent-arm64` | 多节点 Agent |
| `make desktop` | Windows 桌面客户端，`-H windowsgui -s -w` 隐藏控制台 |
| `make release` | 全平台构建并打 tar.gz |
| `make vet` | `go vet ./...` |

**构建顺序约束**：必须先构建前端再编译 Go（前端产物经 `go:embed` 嵌入）。

### 8.2 版本注入

`core.Version` 默认为 `"0.42.0"`，编译时由 `-ldflags "-X ...core.Version=<tag>"` 注入。CNB tag 构建驱动面板的在线升级清单比对——**版本号唯一真源是 Git tag，不是代码常量**。

### 8.3 CI/CD（`.cnb.yml`）

CNB 流水线：tag 触发 Release 构建 → 产物上传 CNB Release 附件 → 面板侧从 `https://cnb.cool/hanyuxin/panel/-/git/raw/main/release/upgrade-manifest.json` 拉取升级清单。近期提交显示已加入「Release 发布后自动清理旧面板版本（仅保留最新，不动 APP Release）」。

### 8.4 部署脚本（`scripts/`）

- `install.sh` — 一键安装（含轻量化配置注入），支持 `--upgrade`（自动备份旧二进制，可一键回滚）、`--force`。**注意：其下载链路在 v0.42.21 实测失败，见 [REVIEW-FOLLOWUP.md](REVIEW-FOLLOWUP.md) N1**
- `uninstall.sh` — 卸载，支持 `--keep-data`
- `smoke.sh` — 冒烟测试，**51 项打点**（核心 API + 扫码登录与 APP 会话全流程），判定标准：HTTP 200 且业务 `code == 0`

---

## 九、工程手法沉淀

本仓库在多处反复使用同一套模式，识别它们有助于理解代码：

| 模式 | 出现位置 | 价值 |
|---|---|---|
| **写前校验 + 自动回滚** | Nginx 配置、MySQL 轻量化配置、PHP-FPM 配置、隧道配置、面板自升级、备份恢复 | 配置类操作失败不留半成品状态 |
| **参数数组替代 Shell 拼接** | 防火墙规则 `Applied` 字段 | 从存储层消除命令注入面 |
| **标识符白名单 + 包裹** | dbmgr 的库名/用户名 | DDL 无法参数化场景的注入防护 |
| **凭据三态语义** | `""` = 不变 / `"\x00clear"` = 清除 / 有值 = 修改 | 掩码回显场景下正确处理"未修改" |
| **掩码值 `******`** | notify / dbmgr / objectstore / dns / term / appstore | API 返回不泄露机密，回传掩码表示跳过 |
| **TOFU 指纹锁定** | SSH 主机（sshfp）、APP 自签证书（ApiClient）、Agent `--ca-pin` | 自签环境下的可用性与安全平衡 |
| **幂等 Upsert** | DNS 记录、应用安装、cron 任务 | 重复执行不产生副作用 |
| **防自锁** | 防火墙安装/同步、建站启站、ACME 签发暂停 nginx | 避免运维操作把自己关在门外 |
| **失败清理闭包** | 运行时安装、Agent 安装、Docker 应用安装 | 任何阶段失败都清目录 |
| **共享密钥文件 + 0600** | `.term.key`、`.dns.key` | 加密密钥独立于数据库，且不落明文 |
| **单连接 SQLite** | `SetMaxOpenConns(1)` | 消除 `SQLITE_BUSY` 写冲突 |
| **流式处理大文件** | 自升级拷贝、文件上传、S3 上传、Agent 文件读 | 避免顶爆 `GOMEMLIMIT` |
| **原子替换** | `os.Rename`（面板升级、文件上传完成、配置写入） | 避免写到一半的中间态 |
| **路由参数即资源名** | `/api/dbmgr/mysql/databases/:name`、`/api/certs/:domain` | 简化前端调用与 REST 语义 |

---

## 十、已知问题与改进建议

> 本节是首次走读的结论。之后的增量审查（含本节的复核）见 [REVIEW-FOLLOWUP.md](REVIEW-FOLLOWUP.md)，其中两条会直接影响本文描述的行为：**一键安装链路当前失效**（§8.4）、**上传证书的私钥解析对 RSA / PKCS#8 失败**（§5.8）。

以下为本次代码走查中发现的、可验证的具体问题（按影响排序）：

### 10.1 功能缺口

| # | 问题 | 位置 | 影响 |
|---|---|---|---|
| 1 | Web 端侧栏存在「审计日志」菜单项（`/audit`），但**路由未注册** | `web/src/layouts/MainLayout.vue:225` vs `web/src/router/index.ts` | 点击后落到 catch-all 静默跳回 `/dashboard`。后端 `/api/audit/list` 与 `/api/audit/export` 已就绪，Android 端已有 `AuditScreen`，仅缺 Web 视图 |
| 2 | node 模块的 `files` / `fileRead` / `fileWrite` / `fileDelete` 四个 handler 已实现但**未在 `Register` 中注册路由** | `internal/modules/node/node.go:549,565,585,612`（注释声明的路由为 `GET /nodes/:id/files`、`GET/POST/DELETE /nodes/:id/file`） | 当前不可达（死代码）。`Register` 只注册了 8 条路由，无文件相关项；Web 与 Android 两端也均未调用这些端点——属于「已实现未接线」的功能储备 |

### 10.2 一致性问题

| # | 问题 | 位置 |
|---|---|---|
| 3 | Android `BuildVersion.CURRENT = "1.3.0"` 与 `build.gradle.kts` 的 `versionName = "1.3.2"` 不一致 | `app-android/.../data/Api.kt` 末尾 |
| 4 | README 徽章版本 `0.42.18`、代码常量 `0.42.0`、Git tag `v0.42.21` 三处版本号不同源 | `README.md:5` / `internal/core/db.go:17` |
| 5 | `appstore` 的 `appstore.go` 单文件 3,682 行 | `internal/modules/appstore/` — 建议按 Docker / 隧道 / 脚本 / 镜像源进一步拆分 |

### 10.3 工程规范

| # | 问题 | 位置 |
|---|---|---|
| 6 | `web/tsconfig.json` 为 `strict: false`；`package.json` **无 lint / test / typecheck 脚本** | `web/` |
| 7 | `app-android` **缺少 Gradle Wrapper**（无 `gradle/wrapper/`） | `app-android/` — 构建依赖本机 Gradle 8.9+ |
| 8 | Web 端 i18n 仅覆盖菜单与登录页，业务文案仍全中文 | `web/src/i18n.ts`（注释已说明「逐步迁移」） |
| 9 | 三端 UI 完全独立，无共享组件与设计令牌 | `internal/desktop/ui/app.html` vs `web/src/style.css` vs `app-android/.../ui/Theme.kt` — 主题色在 Web（青绿 `#0d9488`）、桌面（青绿 `#0e9e8e`）、Android（银行深蓝 `#1E4FA3`）之间不一致 |
| 10 | Android 端无 ViewModel/Repository 分层，状态直接在 Composable 内 `remember` | `app-android/.../ui/` |

### 10.4 建议的优先级动作

1. 补 `/audit` 路由与 Web 审计视图（#1）——功能已完成，仅差路由与页面，成本最低收益明显。
2. 为 node 文件接口接线（#2）——后端 handler 与 Agent 侧 `file` 协议均已就绪，只差路由注册与前端入口。
3. 版本号单一真源化（#3、#4）——建议以 Git tag 为准，构建期注入，前端从 `/api/setting/info` 拉取展示。
4. 引入 Web 端 lint + typecheck 脚本并开启 `strict`（#6）——在 `antd-compat` 迁移完成后收益明显。
5. 补 Gradle Wrapper（#7）——降低新人构建门槛。
6. 提取三端共享的协议层常量（错误码、路由前缀、主题语义色）到单一来源（#9）。

---

## 附录 A：后端路由清单（按模块）

| 模块 | 前缀 | 路由数 |
|---|---|---|
| appstore | `/api/apps/**`、`/api/apps/docker/**`、`/api/apps/tunnel/**`、`/api/apps/scripts/**` | 87 |
| auth | `/api/auth/**` | 32 |
| dbmgr | `/api/dbmgr/**` | 27 |
| website | `/api/sites/**` | 21 |
| setting | `/api/setting/**` | 18 |
| runtime | `/api/runtimes/**` | 15 |
| filem | `/api/files/**` | 14 |
| dns | `/api/dns/**` | 14 |
| desktop | 本地回环服务 | 13 |
| vulnscan | `/api/vulnscan/**` | 12 |
| term | `/api/ws/{terminal,docker-exec,ssh}`、`/api/term/hosts/**` | 12 |
| firewall | `/api/firewall/**` | 9 |
| cron | `/api/tasks/**`、`/api/task-logs/**` | 9 |
| node | `/api/nodes/**`、`/api/ws/agent`、`/api/ws/nodeterm/:id` | 8 |
| alert | `/api/alerts/**` | 6 |
| cert | `/api/certs/**` | 6 |
| mcp | `/api/mcp/**` | 6 |
| notify | `/api/notify/**` | 4 |
| audit | `/api/audit/**`、`/api/terminal-logs` | 4 |
| proc | `/api/proc/**` | 4 |
| objectstore | `/api/s3/**` | 3 |
| dashboard | `/api/dashboard/summary` | 1 |
| **面板后端小计** | | **312** |
| desktop | 桌面客户端本地回环服务（独立进程） | 13 |
| **合计** | | **325** |

## 附录 B：权限组说明

| 组 | 定义 | 含义 |
|---|---|---|
| `api` | `r.Group("/api", EntranceRequired(), audit.Middleware())` | 全部需安全入口 Cookie + 审计 |
| `protected` | `api.Group("", authSvc.Middleware())` | 任意已登录角色 |
| `protectedRW` | `+ RequireRole(admin, operator)` | 只读角色不可见（文件管理） |
| `protectedAdmin` | `+ RequireAdmin()` | 仅管理员（用户管理、面板备份、开放 API Token、MCP Token、漏洞修复） |
| `termGrp` | `protected + RequireRole(admin, operator)` | 终端为系统 shell，viewer 禁用 |
| WebSocket 节点终端 | `EntranceRequired() + Middleware() + RequireRole(admin, operator)` | WS 握手是 GET，必须显式限角色 |

## 附录 C：关键文件索引

| 主题 | 文件 |
|---|---|
| 装配与启动顺序 | `cmd/server/main.go` |
| 配置默认值与随机端口 | `internal/config/config.go` |
| SQLite DSN 与核心表 | `internal/core/db.go` |
| 统一响应约定 | `internal/core/resp.go` |
| 登录 / 会话 / TOTP / RBAC | `internal/auth/auth.go` |
| 扫码登录 / APP 绑定 | `internal/auth/qrlogin.go`、`internal/auth/bind.go` |
| API Token 哈希存储与 scope | `internal/auth/apitoken.go` |
| 审计中间件与脱敏 | `internal/audit/audit.go` |
| 命令执行出口 | `internal/execx/execx.go` |
| Nginx 写前校验回滚 | `internal/modules/website/website.go` |
| MySQL 轻量化与回滚 | `internal/modules/dbmgr/dbmgr.go` |
| ACME env 串行化 | `internal/modules/cert/cert.go` |
| 防火墙参数数组重放 | `internal/modules/firewall/firewall.go` |
| 文件分片原子上传 | `internal/modules/filem/filem.go` |
| MCP 回环调用 | `internal/modules/mcp/mcp.go` |
| 面板自升级完整性链 | `internal/modules/setting/setting.go` |
| AI 幻觉守门 | `internal/modules/vulnscan/vulnscan.go` |
| Agent 协议 | `cmd/agent/main.go` |
| WebView2 bind shim | `cmd/desktop/scripts.go` |
| 桌面本地三层鉴权 | `internal/desktop/local/server.go` |
| DPAPI 凭据加密 | `internal/desktop/store/secret_windows.go` |
| 前端兼容层 | `web/src/antd-compat.ts` |
| 前端表格适配器 | `web/src/components/WmTable.vue` |
| 终端会话封装 | `web/src/views/term-session.ts` |
| Android 网络层与 TOFU | `app-android/.../data/ApiClient.kt` |
| Android 路由栈 | `app-android/.../ui/Nav.kt` |
