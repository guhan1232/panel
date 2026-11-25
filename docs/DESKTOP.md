# 寒语馨面板 · Windows 桌面客户端设计文档

> 适用版本：面板 v0.41.0+ / 客户端 v1.0
> 状态：已实现（`cmd/desktop`，单 exe 分发）

## 1. 定位

与 Android APP 平行的原生 Windows 工具：**内置 WebView2 浏览器**，登录面板后即可像浏览器一样管理全部机器（网站、数据库、Docker、终端、节点管理等多机器运维能力由面板 Web 端全量提供，客户端不做功能复刻）。

核心体验：

| 能力 | 说明 |
|---|---|
| 服务器列表 | 本地管理多个面板接入配置（对应 APP 的服务器列表），卡片式增删改 |
| 内置浏览器 | 同一窗口内打开面板登录页并进入管理界面，无需第三方浏览器 |
| 扫码/粘贴导入 | 粘贴 Web 端「绑定 APP」二维码内容（`hanyuxin://bind?...`）自动填地址与安全入口，**并保存其中的绑定密钥** |
| 绑定密钥免密登录 | 打开面板遇到登录页时，自动用绑定密钥调 `POST /api/auth/bind/login` 换 30 天会话并写入 `wm_session` Cookie，无需账号密码（v1.0.3+） |
| **SSH 终端**（v1.1.0+） | 原生 SSH 直连（golang.org/x/crypto/ssh）：xterm.js 本地页 ⇄ 127.0.0.1 WebSocket ⇄ SSH PTY(xterm-256color)，支持自适应窗口尺寸、重连；同一条连接承载 SFTP |
| **SFTP 文件管理**（v1.1.0+） | 目录浏览/面包屑、下载（流式）、上传（multipart）、新建目录、改名、删除（递归）；凭据与面板配置同库存放，密文 DPAPI |
| **FTP 文件管理**（v1.1.0+） | 原生 FTP（jlaffaye/ftp，被动模式、MLSD/LIST）：与 SFTP 同一套文件管理 UI；支持匿名；明文协议（FTPS 后续版本） |
| 会话保留 | WebView2 独立用户数据目录，登录 Cookie 跨启动保留，下次打开免登录 |
| 账密自动填充 | 可选保存用户名密码（DPAPI 加密），打开面板时自动填入登录表单（不自动提交，留 TOTP 余地） |
| 自签证书放行 | 面板默认自签 HTTPS，客户端直接放行证书校验（仅本进程生效） |
| 测试连接 | 保存前探测 `https://host/s/entrance` 可达性与入口正确性 |
| 系统浏览器 | 可一键改用系统默认浏览器打开面板 |

## 2. 技术选型

| 方案 | 结论 |
|---|---|
| **Go + jchv/go-webview2**（WebView2 纯 Go 封装，无 CGO/DLL） | ✅ 采用：复用面板 Go 技术栈，`go build` 直出单 exe（约 7MB），无需 Node/打包器 |
| Wails v2 | 需 wails CLI 与前端工程化，客户端无自有 UI 业务，过重 |
| C# / WinForms + WebView2 | 需 .NET 运行时或自包含发布（体积大），与仓库语言栈不一致 |
| Electron | 体积 100MB+，排除 |

WebView2 运行时：Windows 10/11 一般已内置；未安装时程序启动会给出明确提示（装一次系统级运行时即可）。

SSH/SFTP/FTP 组件（v1.1.0）：`golang.org/x/crypto/ssh`（与面板服务端终端同栈）、`github.com/pkg/sftp`、`github.com/jlaffaye/ftp`；终端前端复用面板 Web 的 `@xterm/xterm` 资产（`go:embed` 内嵌）。

## 3. 架构

> v2.0 全量重构：单包拆分为四个职责包；三个独立页面合并为单壳应用；终端支持多标签并发会话。

```
┌─────────────────────────── 单 exe ────────────────────────────┐
│ cmd/desktop                 装配层                             │
│   main.go    WebView2 窗口 + 本地服务装配                      │
│   bridge.go  JS↔Go 绑定（srvList/srvSave/srvOpen/probe...）    │
│   scripts.go 注入脚本（桥 shim / 悬浮返回 / 免密自动登录 / 填充）│
├──────────────────────────────────────────────────────────────┤
│ internal/desktop/store    数据层                              │
│   servers.json 持久化 + DPAPI 凭据加密 + 地址/二维码解析        │
├──────────────────────────────────────────────────────────────┤
│ internal/desktop/remote   远端层                              │
│   DialSSH（TOFU 留痕）+ remoteFS 接口（sftpFS / ftpFS）        │
├──────────────────────────────────────────────────────────────┤
│ internal/desktop/local    本地服务（127.0.0.1 随机端口）       │
│   壳页面路由 + /fs/* 文件端点 + /ws/ssh/<id> 终端桥             │
├──────────────────────────────────────────────────────────────┤
│ internal/desktop/ui       界面资产（go:embed）                 │
│   app.html：侧栏导航（服务器 / 终端 / 文件）一体壳页面          │
└──────────────────────────────────────────────────────────────┘
数据：%AppData%\HanyuxinPanel\desktop\
  ├─ servers.json      服务器列表（密文字段 dpapi:）
  ├─ known_hosts.json  SSH 首连留痕（TOFU）
  └─ webview-profile\  WebView2 用户数据目录（登录会话持久化）
```

要点：

- **壳页面（app.html）**：单页三视图（服务器卡片 / 多标签终端 / 文件管理），不再页面间跳转；「打开面板」仍整窗导航至面板（免密自动登录），左下角悬浮按钮返回壳。
- **多标签终端**：每个标签独立 WebSocket 会话（/ws/ssh/<id>），可同时开多台服务器；WS 协议 `{"type":"resize",cols,rows}` 控制消息，其余字节为 stdin。
- **文件端点**：`/fs/list|mkdir|rm|rename`（JSON）、`/fs/dl`（流式下载）、`/fs/up`（multipart 上传）——HTTP 异步天然不卡 UI 线程。
- **Bind 桥**：go-webview2 的 Bind 内部走 `AddScriptToExecuteOnDocumentCreated`，绑定在所有文档可用；shim 重包装绕过只读的 window.external（详见 §安全与兼容）。
- **入口协议**：访问 `<host>/s/<entrance>` 由面板写 `wm_entrance` Cookie 并跳转首页；客户端只负责拼 URL，与 Web 端协议零改动。
- **二维码导入**：兼容「绑定 APP」码（`hanyuxin://bind`，提取 key + name）与登录码（`hanyuxin://login`，一次性 key 忽略）；也接受完整面板地址。
- **自签证书**：WebView2 环境变量 `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--ignore-certificate-errors` 放行（进程内生效）。
- **绑定密钥自动登录（v1.0.5 重写）**：导入 `hanyuxin://bind` 码时提取 `key`（DPAPI 加密落盘）。打开面板后**文档创建即探测登录态**：`GET /api/auth/bind/status` → 已登录则不动；未登录则 `POST /api/auth/bind/login`（`set_cookie:true`）→ 面板端 **Set-Cookie 下发 `wm_session`**（HttpOnly，可覆盖残留旧 Cookie——JS `document.cookie` 无法覆盖 HttpOnly，这是 v1.0.3 失败根因）→ 刷新直达面板（client=app，30 天滑动续期）。**Set-Cookie 需面板升级到含此改动的版本**；未升级面板走 JS 写 Cookie 降级。v1.0.5 相对 v1.0.4 的修复：① 不再依赖登录表单渲染时机（等表单出现才触发存在时序空窗，导致「第一次要登录」）；② srvOpen 脚本累积时只让最新 key 生效；③ sessionStorage 有界重试（10 分钟内最多 3 次）防密钥失效循环刷新；④ 触发时页面顶部显示「🔑 密钥自动登录中…」。编辑弹窗也可粘贴二维码补录/更新密钥（v1.0.1 及之前导入的条目不含 key，需补录一次）。无头冒烟：`--autotest --autotest-open <id>` 配合 `HXY_DESKTOP_PROFILE` 环境变量与 `TestSeedE2E` 可完整复现（已验证：首开免密直达 dashboard、二开不重复绑定）。bind 为一对一绑定，登录会顶替已绑定 APP 设备会话；仅未登录时才触发。
- **window.external 兼容性（v1.0.1 修复）**：新版 WebView2 运行时中 `window.external` 为只读宿主对象，go-webview2 内置 Bind stub 的 `window.external.invoke` 赋值被静默忽略，所有绑定调用抛 `TypeError`（表象：管理页按钮全部「没反应」）。客户端在 Navigate 前注入 `bindShimScript` 重新包装全部绑定函数，直接走 `window.chrome.webview.postMessage`，`_rpc` 序号/JSON 协议与库默认实现一致，Go 侧无感。
- **无头冒烟诊断**：`hanyuxin-desktop.exe --autotest` 自动执行绑定调用全链路（fetch 双通道日志），结果写 `%AppData%\HanyuxinPanel\desktop\autotest.log`，用于 CI 冒烟与桥断层定位。

## 4. 安全设计

| 项目 | 做法 |
|---|---|
| 凭据落盘 | DPAPI `CryptProtectData`（CurrentUser 作用域）+ `dpapi:` 前缀 base64；换用户/换机器不可解密 |
| 明文边界 | 密码仅在打开面板时解密注入脚本，列表接口只回 `has_password` 布尔 |
| 管理页端口 | 仅绑定 127.0.0.1 随机端口 |
| 外链 | `appOpenExternal` 仅放行 http/https |
| 数据目录 | `%AppData%` 下独立目录，0700/0600 权限 |

## 5. 构建与分发

```bash
make desktop          # 等价于下方 go build（Windows 本机执行）
go build -trimpath -ldflags "-H windowsgui -s -w" -o bin/hanyuxin-desktop.exe ./cmd/desktop
```

- `-H windowsgui`：双击无黑窗
- 产物为单个 `hanyuxin-desktop.exe`，直接拷贝分发；目标机器需有 WebView2 运行时
- 升级：覆盖 exe 即可，数据目录不动

## 6. SSH/SFTP/FTP 说明（v1.1.0）

- **配置**：编辑面板 → 「SSH / SFTP 直连」「FTP 直连」区。SSH 主机默认取面板地址域名、端口默认 22、用户默认 root；FTP 主机默认取 SSH 主机、端口 21、用户默认 anonymous。密码/私钥 DPAPI 加密落盘。
- **入口**：卡片按钮「SSH 终端」「SFTP 文件」「FTP 文件」——本地页 `http://127.0.0.1:<随机端口>/ssh/<id>`、`/files/<id>?mode=sftp|ftp`；文件操作走本地 JSON 端点（`/fs/list|mkdir|rm|rename`），上传 `/fs/up`（multipart）、下载 `/fs/dl`（流式）。
- **主机指纹**：TOFU 策略，首次连接的 host/port/user 记录到数据目录 `known_hosts.json` 供人工核对。
- **测试**：`TestSFTPE2E` / `TestSSHAuthFailure` 进程内 SSH+SFTP 服务器集成测试（ed25519 主机密钥 + 密码认证 + pkg/sftp 服务端），覆盖拨号、认证成功/失败、List/Mkdir/Upload/Download/Rename/Remove 全链路。
- **范围**：SSH 终端为交互 shell（无端口转发/SCP 独立通道）；SFTP 依赖服务器开启 sftp 子系统；FTP 为明文协议（FTPS 规划中）。
