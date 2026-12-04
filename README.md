# 寒语馨面板 · Hanyuxin Panel

> 单二进制的 Linux 服务器管理面板。Go + Vue 3，一条命令安装，默认 HTTPS，常驻内存约 44 MB。
> 覆盖建站、域名、CDN、数据库、Docker、终端、证书、防火墙、漏洞扫描与多节点运维，并提供 Android APP 与 Windows 桌面客户端。

![Version](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fcnb.cool%2Fhanyuxin%2Fpanel%2F-%2Fgit%2Fraw%2Fmain%2Frelease%2Fupgrade-manifest.json&query=%24.version&label=version&color=blue)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8)
![Vue](https://img.shields.io/badge/Vue-3-4FC08D)
![License](https://img.shields.io/badge/license-GPL--v3-blue)

- **主仓库**：<https://cnb.cool/hanyuxin/panel>
- **软件发布**：<https://cnb.cool/hanyuxin/panel/-/releases>
- **升级清单**：<https://cnb.cool/hanyuxin/panel/-/git/raw/main/release/upgrade-manifest.json>

## 核心特性

- **单二进制部署**：前端经 `go:embed` 嵌入，一个文件就是完整面板，systemd 一键托管。
- **默认 HTTPS**：使用内置面板中间 CA 签发证书，自动包含公网 IP、回环地址与 localhost SAN。
- **独立 FRP 证书链**：FRP 使用经典 ECDSA P-384 CA，兼容 Go FRP 的 TLS / mTLS 校验。
- **旧证书自动迁移**：旧版自签证书在面板启动时自动替换并备份，已有自定义 CA 证书保留。
- **开箱即用**：安全入口、登录锁定、TOTP、审计日志、凭据加密与防自锁防火墙默认启用。
- **小内存友好**：4 GB 及以下服务器自动启用轻量化策略，面板本体常驻约 44 MB。
- **多端同管**：Web、Android APP、Windows 桌面客户端共用同一套面板数据。

## 一键安装

```bash
curl -fsSL https://cnb.cool/hanyuxin/panel/-/git/raw/main/scripts/install.sh | bash
```

安装完成后会输出访问地址 `https://<IP>:<端口>/s/<安全入口>`，以及初始管理员凭据的保存位置。

### 系统要求

- Linux x86_64 / arm64
- Debian 10+ / Ubuntu 20.04+ / RHEL 系
- `curl`、`python3`、`openssl`、`sha256sum`
- 内置面板 CA 使用 ML-DSA-65，服务端需要 **OpenSSL 3.5+**

### 常用参数

| 命令 | 说明 |
|---|---|
| `bash install.sh --upgrade` | 命令行升级，自动备份旧二进制，配置与数据不动 |
| `bash install.sh --force` | 跳过已安装检查，强制重装 |
| `bash install.sh --listen :端口` | 指定监听地址，默认 `:27958` |
| `bash install.sh --ca-cert ca.crt --ca-key ca.key` | 使用自有中间 CA 签发面板证书，有效期跟随 CA |
| `bash install.sh --bin /path/hanyuxin` | 使用本地二进制安装 |
| `bash install.sh --no-firewall` | 不自动放行防火墙端口 |
| `sudo bash scripts/uninstall.sh` | 卸载，默认保留数据；`--purge-data` 连数据一并删除 |

已安装的面板推荐在「系统设置 → 面板在线升级」中一键升级，系统会自动校验 SHA256 并识别 amd64 / arm64。

## 证书下载与信任

面板默认证书链为：

```text
面板叶子证书 → mianbanzjg 中间 CA → rootcag 根证书
```

FRP 使用独立的经典 CA：

```text
FRP 服务端 / 客户端证书 → frp-classic-ca
```

### 公开证书下载

| 用途 | 证书 | 有效期至 | 文件 SHA256 | 下载 |
|---|---|---|---|---|
| 面板根证书 | `rootcag.crt` | 2036-12-01 | `84c1fe4a8a7ca64e35d84d5c9df029691d832c5df08bf1d4d8abaa77564acc03` | [下载根证书](https://cnb.cool/hanyuxin/panel/-/git/raw/main/internal/selfcert/pki/rootcag.crt) |
| 面板中间 CA | `mianbanzjg.crt` | 2031-12-03 | `20a8b26eb9aef1ad509c1258d2c70f6ea84b930e140ed2fd0edf7d27923a306e` | [下载中间 CA](https://cnb.cool/hanyuxin/panel/-/git/raw/main/internal/selfcert/pki/mianbanzjg.crt) |
| FRP 信任证书 | `frp-classic-ca.crt` | 2036-12-01 | `9be4d35a6abd295be5750d126cc29481e912489eef06ebd06eed9a0d56e9be46` | [下载 FRP CA](https://cnb.cool/hanyuxin/panel/-/git/raw/main/internal/selfcert/pki/frp-classic-ca.crt) |

本页仅提供 `.crt` 证书文件下载，不提供 `.key` 私钥下载链接。证书用于建立信任；不要将私钥导入浏览器、操作系统或客户端。

### 如何信任

1. 下载 `rootcag.crt`，导入操作系统或浏览器的受信任根证书存储。
2. 面板服务端已自动下发中间 CA；客户端只需信任根证书即可验证完整证书链。
3. FRP 客户端将 `frp-classic-ca.crt` 配置为 `transport.tls.trustedCaFile`。
4. 下载后可核对文件 SHA256，避免使用被篡改的证书。

> **兼容性说明**：面板根证书与中间 CA 采用 ML-DSA-65。服务端签发需要 OpenSSL 3.5+；不支持 ML-DSA 的旧客户端可能无法验证面板证书。需要广泛兼容时，请在面板中使用 Let's Encrypt 等公有 CA 证书，或配置自有经典 CA。

## 功能总览

### 站点与服务

| 模块 | 说明 |
|---|---|
| 网站 | Nginx 站点管理、域名绑定、SSL 托管、强制 HTTPS、写前 `nginx -t` 校验与失败回滚、访问日志、站点导入与联动清理 |
| 域名解析 | 阿里云、腾讯云、华为云、百度云、火山引擎、京东云、Azure、AWS Route 53、Cloudflare 等 9 家服务商 |
| CDN | 恒枢云 SCDN 对接，建站一键开通，证书签发与续期后自动上传边缘节点 |
| 数据库 | MySQL / PostgreSQL 建库、用户与授权，MySQL / MariaDB 安装卸载，备份与恢复 |
| 运行时 | PHP、Python、Node 多版本安装、切换与卸载，PHP-FPM 轻量调优 |
| 软件商店 | 容器编排模板、原生二进制、系统包与脚本应用仓库，支持自定义脚本包 |
| Docker | 应用、容器、镜像、Compose、网络、存储卷、仓库、设置与备份恢复 |
| 终端 | 本机 Shell、SSH、容器终端，多标签并发，SSH 凭据加密存储 |

### 系统运维

| 模块 | 说明 |
|---|---|
| 计划任务 | Shell、目录备份、数据库备份、URL 探测、日志轮转、系统更新、Docker 清理 |
| 告警策略 | CPU、内存、负载阈值规则，联动邮件、IM Webhook、Server酱、Bark、Telegram 等渠道 |
| 文件管理 | 浏览、上传下载、在线编辑、压缩解压、权限属主修改与回收站 |
| 进程管理 | 进程与 systemd 服务实时状态和控制 |
| 隧道穿透 | FRP 服务端 / 客户端一键安装、注册码、配对包、配置校验与自动接管 |
| 节点管理 | Agent 反连接入、远程指标与命令执行、SSH 一键安装 |
| 防火墙 | ufw / firewalld 安装、端口规则、防扫描、导入导出与同步重放 |
| SSL 证书 | 证书上传、ACME 签发与自动续期、20 家 DNS 服务商、HTTP-01 / DNS-01、CDN 同步 |
| 安全中心 | 系统组件与容器镜像 CVE 扫描、AI 辅助研判、一键升级 |
| 通知与存储 | SMTP / IM Webhook 测试发送、S3 兼容对象存储备份 |
| 审计日志 | 写操作与登录事件留痕、筛选分页、CSV 导出、敏感参数掩码 |
| 用户管理 | 管理员 / 操作员 / 只读三角色 RBAC |

### 面板

| 模块 | 说明 |
|---|---|
| HTTPS 与域名访问 | 内置中间 CA、Let's Encrypt、自定义 CA，一键 NGINX 域名反代 |
| 在线升级 | CNB Release 清单 + SHA256 校验，amd64 / arm64 自适应 |
| 开放 API 与 MCP | API Token 与 MCP Server 独立授权，按模块划分权限 |
| 账号安全 | TOTP、登录锁定、会话管理、超时自动退出 |
| 系统设置 | 账号与安全、接入与扩展、网络访问、运维设置 |
| 界面 | 中英切换、亮暗主题、响应式布局、移动端抽屉导航 |

## 多端

### Web

动物森林风视觉，支持自定义品牌名、全局背景、亮暗主题、中英切换与移动端抽屉导航。

### Windows 桌面客户端

单 exe 原生工具，Go + WebView2，约 9 MB。

- 服务器卡片管理、多标签终端、SFTP / FTP 文件管理
- 扫码绑定、绑定密钥免密自动登录
- Windows DPAPI 加密保存账密与文件管理凭据
- 原生 SSH 终端，自适应窗口尺寸

构建：`make desktop`，产物为 `bin/hanyuxin-desktop.exe`。

### Android APP

原生 Kotlin + Compose，无 GMS 依赖，与 Web 端功能对齐。

- 卡包首页、设备总控中心、全局功能搜索
- 扫码绑定、深链、账号密码与 TOTP 登录
- 生物识别锁、证书 TOFU 指纹锁定、令牌加密存储
- 应用内更新、SHA256 校验与安装器唤起

下载：[Releases](https://cnb.cool/hanyuxin/panel/-/releases) 中的 `app-release` 标签。源码位于 `azapp` 分支。

## 安全设计

- **安全入口**：所有页面与接口经过入口 Cookie 校验，未携带时不暴露面板结构。
- **默认 HTTPS**：内置中间 CA、Let's Encrypt 或自定义 CA，TLS 下启用 HSTS 与 CSP。
- **登录防护**：登录锁定、TOTP、会话超时与设备管理。
- **凭据加密**：SSH、DNS、CDN 等凭据加密落库，密钥独立于数据库。
- **全量审计**：写操作留痕，终端命令中的敏感参数自动掩码。
- **防自锁**：防火墙安装与站点启用时自动放行 SSH 与面板端口。

## 从源码构建

前端产物经 `go:embed` 嵌入二进制，需要先构建前端再编译 Go。

```bash
make build-web       # 前端：npm install + vite build → web/dist
make build           # 本机构建 bin/hanyuxin(.exe)
make linux           # Linux amd64
make linux-arm64     # Linux arm64
make agent           # 多节点 Agent（amd64）
make agent-arm64     # 多节点 Agent（arm64）
make desktop         # Windows 桌面客户端
make release         # 全平台构建并打包到 bin/
make vet             # go vet 全量检查
```

- 版本号通过 `-ldflags "-X cnb.cool/hanyuxin/panel/internal/core.Version=<版本>"` 注入，不带 `v` 前缀。
- 修改前端后必须执行 `make build-web`，并将 `web/dist` 一并提交。

## 发布链路

| 触发 | 动作 |
|---|---|
| push `main` | CI 质量门：go vet / test / build + 前端干净重建与嵌入校验 |
| push `panel-v*` 标签 | 双架构构建 → CNB Release → 匿名下载 SHA256 自检 → 回写升级清单 → 清理旧面板 Release |
| push `azapp` 分支 | Android APP 云端正式签名构建并发布到 Release |

```bash
git tag panel-vX.Y.Z
git push origin panel-vX.Y.Z
```

发布协议使用 Git ref CAS 锁避免并发写回，版本号必须单调递增。升级清单回写提交是发布完成的权威信号。

## 仓库结构

| 路径 | 说明 |
|---|---|
| `cmd/server` | 面板主程序 |
| `cmd/agent` | 多节点 Agent |
| `cmd/desktop`、`internal/desktop` | Windows 桌面客户端 |
| `internal/modules` | 网站、DNS、CDN、数据库、软件商店、证书、防火墙等业务模块 |
| `internal/selfcert` | 内置 CA、证书签发与旧自签证书迁移 |
| `web/` | Vue 3 + Ant Design Vue 前端，`web/dist` 入库并嵌入 |
| `scripts/` | 安装、卸载、冒烟测试与发布工具 |
| `release/` | 在线升级清单，由 CI 维护 |
| `deploy/` | systemd 单元示例 |
| `azapp` 分支 | Android APP 源码 |
| `jiaoben` 分支 | 脚本应用仓库 |

## License

[GPL-3.0](LICENSE)
