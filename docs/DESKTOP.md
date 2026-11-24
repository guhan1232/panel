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
| 扫码/粘贴导入 | 粘贴 Web 端「绑定 APP」二维码内容（`hanyuxin://login?...`）自动填地址与安全入口 |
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

## 3. 架构

```
┌─────────────────────────── 单 exe ───────────────────────────┐
│  WebView2 窗口（唯一浏览器内核实例）                            │
│  ├─ 本地管理页  http://127.0.0.1:<随机端口>/   （go:embed 内嵌）│
│  │    srvList / srvSave / srvDelete / srvImport / srvProbe     │
│  │    srvOpen / appHome / appOpenExternal  ← Bind JS 桥        │
│  └─ 面板页  https://<host>/s/<entrance> → 面板 Web 全功能       │
│         Init 注入：左下角「⌂ 服务器管理」悬浮返回按钮            │
│         Init 注入：登录表单自动填充（autocomplete 选择器）       │
└──────────────────────────────────────────────────────────────┘
数据：%AppData%\HanyuxinPanel\desktop\
  ├─ servers.json      服务器列表（密码为 dpapi: 密文）
  └─ webview-profile\  WebView2 用户数据目录（登录会话持久化）
```

要点：

- **Bind 桥**：go-webview2 的 `Bind` 内部走 `AddScriptToExecuteOnDocumentCreated`，绑定函数在管理页与面板页均可用；网络探测放 goroutine + `Dispatch` 回调，不阻塞 UI 线程。
- **入口协议**：访问 `<host>/s/<entrance>` 由面板写 `wm_entrance` Cookie 并跳转首页；客户端只负责拼 URL，与 Web 端协议零改动。
- **二维码导入**：兼容两种内容——登录二维码（含一次性 key，忽略 key 仅取 host/entrance）与「绑定 APP」二维码（仅 host/entrance）。
- **自签证书**：通过 WebView2 官方环境变量 `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--ignore-certificate-errors` 放行（进程内生效，不改系统配置）。正式证书/域名反代不受影响。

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
