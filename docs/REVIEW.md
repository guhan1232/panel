# 寒语馨面板 代码审查与优化建议（详细版）

> 依据：本地工作目录 `webmblx`（面板 v0.42.18）的源码静态阅读，2026-11-25。
> 性质：只读代码得出，未做运行验证与渗透测试；行号以当前工作目录为准，改动后会偏移，可按“文件 + 函数名”定位。
> 与 `OPTIMIZATION.md` 的关系：本文是它的扩展版，覆盖后者全部条目并新增约 20 条，编号重新编排，以本文为准。

## 0. 阅读范围

**逐行读过**：`cmd/server/main.go`、`cmd/agent/main.go`、`cmd/desktop/{bridge,scripts}.go`、`internal/auth/{auth,apitoken,bind,qrlogin}.go` 的主体、`internal/audit/audit.go`、`internal/execx/execx.go`、`internal/archive/archive.go`、`internal/core/db.go`、`internal/desktop/local/server.go`、`internal/modules` 下的 term、node、filem、firewall、dashboard、setting、mcp、vulnscan 的关键部分、`app-android` 的 `ApiClient.kt` 与 `ServerStore.kt`、`web` 的路由与构建配置。

**只做了关键词检索**：website、cert、cron、dbmgr、runtime、appstore 的大部分文件、`scripts/install.sh`、Android 其余界面、Web 其余页面。

**未覆盖**：appstore 的 docker、tunnel、retunnel、backup、credentials 内部逻辑，cert 的 ACME 续期细节，runtime 的各语言安装脚本，vulnscan 的组件盘点，前端各业务页面。

优先级定义：P0 为低权限用户可直接取得管理员或 root 权限；P1 为可导致凭据泄露、数据损坏、服务中断，或明显削弱安全边界；P2 为性能、资源与一致性改进。

---

## 1. 结论摘要

| 类别 | 编号 | 一句话说明 |
| --- | --- | --- |
| P0 提权 | A1 | viewer 可下载含明文令牌的整库备份 |
| P0 提权 | A2 | viewer 可读取服务器任意文件 |
| P0 提权 | A3 | viewer 可打开节点 root 终端 |
| 安全 | B1 | 审计日志明文记录 SSH 私钥与口令 |
| 安全 | B2 | 防火墙来源地址可注入 shell 命令（firewalld 环境） |
| 安全 | B3 | SSH 主机密钥在三处均不校验 |
| 安全 | B4 | 未配置可信代理，来源 IP 可伪造，登录锁定可绕过 |
| 安全 | B5 | 会话 Cookie 无 Secure 标志 |
| 安全 | B6 | 令牌与会话明文存库 |
| 安全 | B7 | Agent 连接跳过证书校验，Token 出现在进程参数中 |
| 安全 | B8 | 桌面客户端本地服务无鉴权，可被网页跨站调用 |
| 安全 | B9 | MCP 回环信任可被同机反代绕过 |
| 安全 | B10 | 缺少基础安全响应头 |
| 安全 | B11 | 自升级校验可跳过，版本比较不正确 |
| 安全 | B12 | 解压存在符号链接穿越与压缩炸弹风险 |
| 安全 | B13 | 绑定密钥与扫码登录的边界 |
| 缺陷 | C1 | 分片上传会先清空目标文件 |
| 缺陷 | C2 | 启用防火墙时写死 SSH 端口 22，可能把用户锁在外面 |
| 缺陷 | C3 | WebSocket 并发写与无读上限 |
| 缺陷 | C4 | 命令执行的超时与输出处理 |
| 缺陷 | C5 | 数据库密码原样拼入 shell |
| 缺陷 | C6 | 终端留痕不完整 |
| 缺陷 | C7 | HTTP 服务无头部超时 |
| 缺陷 | C8 | 签发面板证书会中断全部站点 |
| 缺陷 | C9 | Agent 文件读取先整读后判大小 |
| 缺陷 | C10 | 登录防护的几处弱点 |
| 性能 | D1 至 D8 | 见第 5 节 |
| 供应链 | E1 至 E5 | 见第 6 节 |
| 工程 | G1 至 G5 | 见第 8 节 |

A1 至 A3 改动都在几行以内，建议最先处理。B2 是本次新增里最值得注意的一条：它让“只授予防火墙权限的 API Token”也能执行任意命令。

---

## 2. P0：viewer 提权

根因在 `internal/auth/auth.go:329-340`：viewer 只拦截非 GET 方法。凡是 GET 且带副作用或返回敏感数据的接口，viewer 都能调用。路由又在 `cmd/server/main.go` 里手工分组，容易漏掉。

### A1 viewer 可下载面板完整备份

- 位置：`main.go:124`（`settingMod.Register(protected)`），`setting.go:52`（`GET /setting/panel-backup`）。
- 现状：接口为 GET，挂在 `protected` 组。
- 影响：`packPanelData` 打包 `panel.db`、`config.yaml`、`certs-managed`。库里的会话令牌、开放 API Token、MCP Token 均为明文（见 B6），`config.yaml` 含安全入口与本地加密密钥。只读用户下载后即可用管理员会话令牌直接接管。
- 建议：移到 `protectedAdmin`；下载类接口统一改为 POST 并要求管理员身份，避免被预加载或缓存。

```go
// setting.go Register
g.GET("/panel-backup", m.requireAdmin, m.panelBackup)

func (m *Module) requireAdmin(c *gin.Context) {
	if c.GetString("role") != "admin" {
		core.Err(c, 403, "仅管理员可执行此操作")
		c.Abort()
	}
}
```

### A2 viewer 可读取服务器任意文件

- 位置：`main.go:112`（`filem.New(cfg.DataDir).Register(protected)`）。
- 现状：浏览、读取、下载接口对 viewer 开放。
- 影响：可读取 `/opt/hanyuxin/config.yaml`、`data/panel.db`、`/etc/shadow`。即使修了 A1，这里仍能拿到同一个数据库文件。
- 建议：文件模块整体移到 `protectedRW`；无论何种角色，对面板自身的配置文件、数据目录、证书目录做路径拒止（按解析后的绝对路径前缀判断），防止经文件接口绕过备份权限。

```go
filem.New(cfg.DataDir).Register(protectedRW)
```

### A3 viewer 可打开节点 root 终端

- 位置：`main.go:99`（`/api/ws/nodeterm/:id` 只挂了 `EntranceRequired` 与 `Middleware`）。
- 现状：WebSocket 握手是 GET，不在 viewer 拦截范围；该路由没有像本机终端那样加 `RequireRole`。
- 影响：只读用户可在任意已接入节点上获得 root shell，且该通道无命令留痕（见 C6）。
- 建议：补上角色限制，与本机终端保持一致。

```go
r.GET("/api/ws/nodeterm/:id", authSvc.EntranceRequired(), authSvc.Middleware(),
	authSvc.RequireRole(auth.RoleAdmin, auth.RoleOperator), nodeMod.HandleNodeTerm)
```

### 治本：路由默认拒绝

三条遗漏的成因相同。建议：

1. 模块注册函数只接受明确的权限组参数，不再接受裸的 `protected`；需要只读访问的接口单独注册到只读组。
2. 启动时打印“方法、路径、最低角色”清单，便于评审。
3. 增加一个遍历 `r.Routes()` 的测试，断言所有非 GET 接口最低为 operator，所有下载、导出、终端类接口最低为 operator 或 admin。A1 至 A3 都能被这张表直接拦住。

建议的最低角色见附录 A。

---

## 3. P1：安全

### B1 审计日志明文记录 SSH 私钥与口令

- 位置：`internal/audit/audit.go:42`，`sanitizeBody`。
- 现状：脱敏正则为 `password|passwd|pwd|secret|token|api[_-]?key|auth`，且只处理 JSON 顶层键。`/api/nodes/ssh-install` 的请求体含 `private_key`、`passphrase`（`node/sshinstall.go:37-39`），二者都不匹配。
- 影响：私钥与口令明文写入 `data/audit/*.log`，保留 7 天；该目录对 viewer 可读（A2 修复前）。
- 建议：补齐关键字；递归处理嵌套对象；非 JSON 或超过 8 KB 的请求体只记录长度与摘要。

```go
var sensitiveKeys = regexp.MustCompile(`(?i)(pass(word|wd|phrase)|pwd|secret|token|api[_-]?key|private[_-]?key|auth|credential)`)
```

### B2 防火墙来源地址可注入 shell 命令

- 位置：`internal/modules/firewall/firewall.go:239`（校验），`:199-231`（`firewalldCmds`），`:258`（`RunShell` 执行）。
- 现状：来源地址的校验是“不是合法 IP，且不含 `/`，才报错”。也就是说任何带斜杠的字符串都会通过。随后该字符串被拼进 `firewall-cmd --add-rich-rule='...'` 并交给 shell 执行。
- 影响：在 firewalld 环境下，能调用 `POST /api/firewall/rule` 或 `/rules/import` 的调用方，可借助单引号闭合执行任意命令。操作员本来就有终端，影响有限；但只授予 `firewall` 范围的自定义 API Token 因此获得 root 执行能力，突破了范围限制。导入规则同样经过这条路径。
- 建议：严格解析；富规则改为参数数组传递，不经过 shell。

```go
if r.Source != "" {
	if strings.Contains(r.Source, "/") {
		if _, _, err := net.ParseCIDR(r.Source); err != nil {
			return nil, fmt.Errorf("来源应为合法 CIDR")
		}
	} else if net.ParseIP(r.Source) == nil {
		return nil, fmt.Errorf("来源应为 IP 或 CIDR")
	}
}
// 执行
_, _, err = execx.Run("firewall", 30*time.Second, "firewall-cmd", "--permanent", "--add-rich-rule="+rich)
```

注意 `removeRule` 与 `syncRules` 会回放 `Applied` 字段里保存的命令，修复时需同时迁移存量数据。

### B3 SSH 主机密钥在三处均不校验

- 位置：`internal/desktop/remote/ssh.go:55`、`internal/modules/node/sshinstall.go:198`、`internal/modules/term/hosts.go:279`（后者已标注 TODO）。
- 现状：均为 `InsecureIgnoreHostKey()`。
- 影响：`sshinstall` 会把 root 口令或私钥发给未验证的主机；桌面端与 SSH 终端会在中间人面前交出凭据。这类功能常用于首次连接陌生主机，恰是风险最高的场景。
- 建议：首次连接记录指纹（与 APP 的 TOFU 做法一致），之后不一致即拒绝；指纹在连接界面可见、可重置。`ssh-keyscan` 获取的指纹应展示给用户确认。

### B4 未配置可信代理，来源 IP 可伪造

- 位置：`cmd/server/main.go:74`（`gin.New()` 后未调用 `SetTrustedProxies`）。
- 现状：Gin 默认信任所有代理，`c.ClientIP()` 直接采信 `X-Forwarded-For`。
- 影响：登录锁定（`locked`/`recordFail`）、扫码登录与绑定登录的限频、审计日志里的 IP 都基于这个值。伪造请求头即可绕过限频。
- 建议：默认 `r.SetTrustedProxies(nil)`；确有反向代理时通过配置项声明可信网段。限频同时按“IP + 用户名”计数。

### B5 会话 Cookie 无 Secure 标志

- 位置：`auth.go:200`、`:520`，`bind.go:171`，`qrlogin.go:373`。
- 现状：只有 `HttpOnly` 与 `SameSite=Lax`。
- 影响：面板允许关闭 TLS，此时会话 Cookie 随明文请求传输。
- 建议：`cfg.Server.TLS.Enabled` 为真时设置 `Secure: true`；启动时若 TLS 关闭，在日志与设置页给出明确警告。

### B6 令牌与会话明文存库

- 位置：`auth/apitoken.go`（Token 记录），`core.Session`。
- 现状：开放 API Token、MCP Token、Web 与 APP 会话令牌、绑定密钥均以原文保存。
- 影响：任何一次数据库文件、备份包、磁盘快照泄露都等于令牌泄露。A1、A2 使这一点在当前版本中可直接触发。
- 建议：只保存 SHA-256，生成时展示一次；校验时对传入值取哈希后比较。迁移期兼容旧格式，读取时发现明文记录即就地升级。

### B7 Agent 的连接安全

- 位置：`cmd/agent/main.go:141-144`，`:95`；`node.go:222`。
- 现状：拨号时 `InsecureSkipVerify: true`；节点 Token 通过命令行 `-t` 传入，并出现在 URL 查询参数中。
- 影响：使用 `wss://` 时，中间人可冒充面板向 Agent 下发命令，Agent 以 root 执行。命令行参数在节点上可通过 `ps` 被任意本地用户看到；查询参数可能进入反向代理的访问日志。
- 建议：默认校验证书；自签场景提供 `--ca-pin <SPKI SHA256>`，或支持从 0600 权限的配置文件读取。Token 改为握手后的首条消息或 `Sec-WebSocket-Protocol` 子协议携带。

### B8 桌面客户端本地服务无鉴权

- 位置：`internal/desktop/local/server.go:30-127`、`:189-193`。
- 现状：本地服务监听 `127.0.0.1` 随机端口，`/fs/list`、`/fs/rm`、`/fs/rename`、`/fs/dl`、`/fs/up` 与 `/ws/ssh/{id}` 均不校验来源，WebSocket 的 `CheckOrigin` 恒为真，JSON 端点不检查 `Content-Type`，也不校验 `Host`。
- 影响：
  - 用户浏览恶意网页时，网页可用 `text/plain` 内容类型向本地服务提交 JSON（属于不需要预检的简单请求），借已保存的凭据在服务器上删除、重命名文件。
  - 浏览器对 WebSocket 不受同源限制，网页可连接 `/ws/ssh/{id}` 获得交互式 shell。
  - 不校验 `Host` 使 DNS 重绑定后还能读取响应。
  - 前提是猜到随机端口与服务器 ID，利用难度中等，但后果严重。
- 建议：启动时生成随机令牌注入壳页面，所有本地请求必须携带；校验 `Host` 恰为 `127.0.0.1:<port>`；带 `Origin` 头且不是壳页面来源的请求一律拒绝；WebSocket 同样要求令牌。

### B9 MCP 回环信任可被同机反代绕过

- 位置：`mcp/mcp.go:585`（发送固定头 `X-MCP-Loopback: 1`），`auth/auth.go:461`（接收端按“回环地址 + 该头”放行）。
- 现状：面板与本机 Nginx 同机部署时，所有外部请求来源都是 `127.0.0.1`。
- 影响：MCP Token 不再受“仅限 `/api/mcp`”约束，可按自身范围调用 REST 接口，与“MCP Token 独立”的设计意图不符。
- 建议：不走真实 HTTP，改用进程内 `http.RoundTripper`，或启动时生成随机头值。

### B10 缺少基础安全响应头

- 位置：全仓库检索无 `Content-Security-Policy`、`X-Frame-Options`、`X-Content-Type-Options`、`Referrer-Policy`、`Strict-Transport-Security`。
- 影响：面板可被任意站点嵌入（点击劫持，对一个能开 root 终端的控制台风险不小）；无 HSTS；无内容类型嗅探防护。
- 建议：在 `embed.go` 的响应里统一加头。面板有内联脚本与组件库注入的行内样式，可先用较宽松的 CSP 再逐步收紧，并关闭 TLS 时不下发 HSTS。

```
X-Frame-Options: DENY
X-Content-Type-Options: nosniff
Referrer-Policy: no-referrer
Content-Security-Policy: default-src 'self'; connect-src 'self' ws: wss:; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'self'
```

前端未使用 `v-html`，是加 CSP 的有利条件；落地前需在终端、图表、文件预览页面各验证一遍。

### B11 自升级的校验与版本比较

- 位置：`setting.go:878`、`:767`。
- 现状：`req.SHA256` 为空时跳过校验；下载地址不受限制；`has_update` 用“版本号不相等”判断。
- 影响：远端清单为旧版本时也提示“有更新”，实际是降级；清单与二进制同源，没有独立签名。
- 建议：SHA256 必填；地址限定 HTTPS 与域名白名单；版本改用语义化比较；中期在清单上增加 detached signature，由二进制内置公钥校验。

### B12 解压的安全边界

- 位置：`internal/archive/archive.go:162-171`（`UnTarGz`），`:191`（`UnZip`）。
- 现状：路径已做词法锚定，这是对的。但符号链接条目指向的目标未校验，后续文件条目写入时会跟随链接写到目标目录之外；解压没有总字节数与条目数上限。
- 影响：上传一个特制压缩包再解压，可以覆盖任意文件或写满磁盘。能执行解压的调用方多有终端权限，属于纵深防御问题；通过备份恢复（`panelRestore`）路径同样会解压上传的 zip。
- 建议：拒绝 `TypeSymlink` 与 `TypeLink`，或要求链接目标解析后仍在目标目录内；每个文件写入前复核解析后的路径；限制解压总大小（例如 4 GB）与条目数。

### B13 绑定密钥与扫码登录的边界

- 位置：`auth/bind.go`，`auth/qrlogin.go`。
- 现状：
  - 绑定密钥是长期有效的管理员凭据，无有效期、无最近使用记录，仅能通过重新生成来作废。
  - 匿名接口 `/auth/bind/login` 的 `set_cookie` 参数可让服务端下发会话 Cookie。
  - 扫码登录的状态轮询匿名可用，票据下发给任何持有 key 的轮询者；APP 批准后 Web 即获得 24 小时会话，不经 TOTP。
- 影响：绑定密钥一旦泄露等同于长期管理员凭据。扫码流程存在“二维码劫持”类风险：攻击者生成二维码诱导他人在 APP 上批准。
- 建议：绑定密钥增加有效期与最近使用时间，设置页可查看与单独吊销；APP 的确认页明确展示发起端的 IP、浏览器与时间，并要求生物识别确认后才批准；票据有效期保持现有的 60 秒，并只向创建二维码的同一浏览器下发（创建时返回一个随机的轮询令牌）。

---

## 4. P1：缺陷与健壮性

### C1 分片上传会先清空目标文件

- 位置：`internal/modules/filem/filem.go:432-449`（`uploadFinish`）。
- 现状：先 `os.Create(target)`，再逐片校验是否存在；分片缺失时目标文件已被截断为 0。每片以 `os.ReadFile` 整体读入内存（单片上限 64 MB）。`data/chunks` 下未完成的目录没有过期清理。
- 建议：先校验全部分片，合并到同目录临时文件，成功后 `rename`；改为流式 `io.Copy`；启动时与每日定时清理超过 24 小时的分片目录。

### C2 启用防火墙时写死 SSH 端口 22

- 位置：`firewall.go:294-305`（`ensureBase`），`:588-603`（`install`），`:534`、`:562`（防扫描的 `ufw limit 22/tcp`）。
- 现状：防自锁只放行 `22/tcp` 与面板端口。
- 影响：SSH 改了端口的机器上点“一键安装”，`ufw --force enable` 后默认拒绝入站，用户会立即失去 SSH 访问，只能靠控制台恢复。
- 建议：启用前读取 `sshd_config` 的 `Port` 或监听套接字确定实际端口，一并放行；安装前在界面提示将放行的端口；firewalld 路径同样补上 SSH。

### C3 WebSocket 并发写与无读上限

- 位置：`term/term.go`（`handleSSH` 的空闲检测协程与输出协程会同时写同一连接），其余 WebSocket 端点。
- 现状：gorilla/websocket 要求同一时刻只有一个写者；所有连接均未调用 `SetReadLimit`。
- 建议：写操作统一经一把写锁或单一发送协程；连接建立后设置读上限（终端 64 KB、Agent 4 MB）。

### C4 命令执行的超时与输出

- 位置：`internal/execx/execx.go`。
- 现状：输出先无界累积再截断；超时只结束直接子进程，子进程派生的进程不受影响；完整命令行与失败输出写入日志。
- 建议：使用带上限的写入器；以 `Setpgid` 启动并按进程组结束；日志复用 B1 的脱敏规则。

### C5 数据库密码原样拼入 shell

- 位置：`dbmgr/dbmgr.go:942`、`:962`、`:1082`、`:1102`，`cron/cron.go:420`、`:440`。
- 现状：`export MYSQL_PWD=%s` 直接格式化密码。
- 影响：密码含引号、`$`、反引号时脚本损坏，极端情况下形成注入。
- 建议：单引号转义，或经标准输入、0600 权限的临时凭据文件传递。

### C6 终端留痕不完整

- 位置：`term/term.go:94`、`:274`（`lineRecorder` 仅两处）。
- 现状：本机终端与 SSH 终端有命令记录，容器终端与节点终端没有。
- 建议：两条通道接入同一记录器；文档表述同步修正。

### C7 HTTP 服务无头部超时

- 位置：`cmd/server/main.go:215`。
- 建议：设置 `ReadHeaderTimeout`、`IdleTimeout`，WebSocket 端点不受 `ReadTimeout` 影响可单独说明。

### C8 签发面板证书会中断全部站点

- 位置：`setting.go:304-315`（`acmeIssue`）。
- 现状：HTTP-01 验证前 `systemctl stop nginx`，签发后恢复，约 15 秒；若签发过程中面板异常退出，Nginx 不会恢复。
- 建议：改用 DNS-01（已集成 9 家服务商 API），或在 Nginx 中加一条 `.well-known/acme-challenge` 的转发规则；至少用 `defer` 保证 Nginx 被重新拉起。

### C9 Agent 文件读取先整读后判大小

- 位置：`cmd/agent/main.go:239-250`（`read`），`:212-217`（路径检查），`:261-268`（`delete`）。
- 现状：`os.ReadFile` 整体读入后才判断是否超过 8 MB；路径检查只拒绝包含 `..` 的字符串，绝对路径不受限，形同虚设；删除可作用于任意路径；连接断开后已打开的 shell 不会被结束。
- 建议：先 `Stat` 再读；路径检查要么去掉，要么明确为“允许任意路径”的设计并写入文档；对 `/`、`/etc`、`/boot` 等设置删除拒止名单；连接关闭时结束全部终端进程。重连退避在成功连接后应重置，目前会一直保持 30 秒上限。

### C10 登录防护的几处弱点

- 位置：`auth.go:74-101`、`:139-212`。
- 现状：
  - 失败计数表只在对应 IP 再次登录时清理，被分布式扫描时持续增长。
  - 锁定状态只在内存，面板重启即清零。
  - 用户名不存在时跳过 bcrypt 比较，存在基于响应时间的用户名枚举。
  - TOTP 验证码在有效窗口内可重复使用。
- 建议：定时清理计数表；锁定按“IP + 用户名”双维度；用户不存在时也执行一次 dummy bcrypt；记录最近使用的验证码时间步并拒绝重放。

---

## 5. P2：性能与资源

| 编号 | 位置 | 问题 | 建议 |
| --- | --- | --- | --- |
| D1 | `dashboard/dashboard.go:154`、`:193-200`，`Dashboard.vue:300` | 仪表盘每 3 秒轮询，后端每次实时遍历全部进程计算 CPU；标签页切到后台仍在轮询 | 在采样协程里缓存 Top N；监听 `visibilitychange` 暂停 |
| D2 | `core/db.go:106` | SQLite 只开了 WAL，无 `busy_timeout` 与 `synchronous`，连接池未限制 | 追加 `PRAGMA busy_timeout=5000; PRAGMA synchronous=NORMAL;`，写连接限 1 |
| D3 | `setting.go:891`、`:902` | 升级时把二进制整体读入内存，峰值约为体积两倍（amd64 约 104 MB），而安装脚本设置了 `GOMEMLIMIT=64MiB` | 改为文件到文件流式拷贝加 `rename` |
| D4 | `audit/audit.go`（`auditDir`、`readAll`、`list`） | 审计目录用相对路径，未取 `cfg.DataDir`；列表请求持锁读入 7 天日志后再分页，期间阻塞写入 | 使用配置目录；按文件流式过滤；或建立索引 |
| D5 | `node/node.go`（上报处理、`remove`） | 每节点每 15 秒写两次库；删除节点不清理指标 | 批量或按分钟聚合落库；级联删除 |
| D6 | `web/vite.config.ts:14`，产物 `index-*.js` 1.63 MB | 公共依赖全部进入口 chunk，登录页也要完整下载；告警阈值被调到 2000 | `manualChunks` 拆出组件库与框架；恢复默认告警 |
| D7 | `auth.go:237-275` | Cookie 会话在同一请求内被入口中间件与会话中间件各查一次库 | 与 Bearer 会话一样在 `gin.Context` 内缓存 |
| D8 | `notify/notify.go:171`、`:182`；`appstore/appstore.go:3169`、`:3200` | Telegram 与 Bark 调用使用无超时的默认客户端；多处每个请求新建 `http.Client` | 统一使用带超时的共享客户端 |

---

## 6. 供应链与发布

| 编号 | 位置 | 问题 | 建议 |
| --- | --- | --- | --- |
| E1 | `dbmgr/dbmgr.go:262` | MySQL 软件源使用 `deb [trusted=yes]`，关闭了该源的签名校验 | 导入并固定 MySQL 官方签名密钥 |
| E2 | `runtime/runtime.go`（全文件无校验和逻辑） | Node.js、Go、JDK、PHP 等运行时安装包下载后不校验哈希 | 内置各版本 SHA256，或在目录中维护并校验 |
| E3 | `appstore/scripts.go:129-155` | 脚本模板允许 `http://` 地址，下载后直接以 root 执行，仅做 HTML 检测 | 仅允许 HTTPS；仓库脚本固定提交哈希；三方脚本安装前展示内容并二次确认 |
| E4 | `scripts/install.sh:77-88` | 校验和只在清单带 `sha256` 且系统有 `sha256sum` 时才执行；清单靠 `grep` 与 `sed` 解析 | 校验改为强制；用 `python3` 或 `jq` 解析清单（缺失时失败） |
| E5 | `node/sshinstall.go:29` | Agent 下载地址固定为仓库 raw 路径，无哈希 | 随清单下发哈希并在远端校验 |

---

## 7. 客户端专项

### Android APP

| 编号 | 位置 | 问题 | 建议 |
| --- | --- | --- | --- |
| F1 | `ui/MeScreens.kt:267` | 自更新只是把 `apk_url` 交给系统浏览器打开；面板下发的 `sha256` 在 APP 中没有任何使用 | 应用内下载并先校验哈希，再交给安装器；或删除该字段以免误导 |
| F2 | `data/ApiClient.kt:118` | 日志拦截器把 Token 前 10 位与安全入口串输出到 logcat | 仅在调试构建输出，标签去掉遗留的 `AZHTTP` |
| F3 | `data/ApiClient.kt:92-125` | OkHttp 客户端按“主机 + 令牌 + 指纹”缓存，令牌续期后旧条目不淘汰 | 缓存键去掉令牌，在拦截器里按当前值注入 |
| F4 | `MainActivity.kt` | 未设置 `FLAG_SECURE`，最近任务与截屏可见服务器数据 | 开启生物识别锁时同时设置 |

### 桌面客户端

见 B3、B8。另有两点较轻：`bridge.go` 的 `srvOpen` 每次都调用 `w.Init` 追加一段含凭据的脚本，多次打开后脚本累积，建议先移除旧的；`autoFillScript` 把账号密码注入页面脚本，面板自身页面若有 XSS 即可读取，建议只对登录页路径注入，登录成功后清空。

### Web 前端

未使用 `v-html`，本地存储只放主题、语言与面板名称，未发现令牌落入 `localStorage`，整体干净。除 D1、D6 外无需调整。

---

## 8. 工程质量

| 编号 | 问题 | 建议 |
| --- | --- | --- |
| G1 | Go 侧 90 个源文件只有 6 个测试；前端与 Android 无测试 | 优先补四类表驱动测试：路由最低角色、审计脱敏、归档解压路径、Token 范围匹配 |
| G2 | `appstore/appstore.go` 约 128 KB | 按安装、升级、卸载、状态、备份拆分 |
| G3 | `setting.go` 有 7 处直接使用 `exec.Command`，与“统一走 `execx`”的约定不一致 | 统一后超时、日志与脱敏才能生效 |
| G4 | `scopePrefixes` 缺 `/api/dns`，而 `docs/API.md` 列出了 `dns` 范围；节点文件接口已实现未注册，文档却有记载 | 补齐范围；决定是否开放并同步文档 |
| G5 | 应用安装后自动在防火墙放行 compose 映射的宿主端口 | 改为安装时可选，默认只对本机回环放行 |

上一份说明文档第 10 章列出的版本信息分散、一键安装下载链路、服务单元文件不一致、Makefile 细节、仓库根目录大体积产物等事项仍然成立，不再重复。

---

## 9. 修复顺序与验收

| 批次 | 条目 | 验收方式 |
| --- | --- | --- |
| 第一批 | A1、A2、A3、B4、B5 | 用 viewer 账号请求备份下载、文件读取、节点终端，均应返回 403；伪造 `X-Forwarded-For` 连续登录失败仍被锁定；HTTPS 下响应的 `Set-Cookie` 含 `Secure` |
| 第二批 | B1、B2、B3、B7、B8、B9、C1、C2、C6 | 提交带 `private_key` 的请求后审计日志中为掩码；带引号的来源地址被拒绝；分片缺片时目标文件内容不变；SSH 非 22 端口的机器安装防火墙后仍可登录 |
| 第三批 | B6、B10、B11、B12、B13、C3 至 C5、C7 至 C10 | 数据库中查不到令牌原文；响应含安全头；自升级缺哈希时拒绝；符号链接压缩包被拒绝 |
| 第四批 | D、E、F、G 各项 | 按条目各自验证 |

每批完成后运行 `scripts/smoke.sh`；从第二批起，为对应条目补上单元测试。

---

## 附录 A：建议的路由最低角色

| 模块或接口 | 现状 | 建议 |
| --- | --- | --- |
| `/api/setting/panel-backup` | 任意登录角色 | admin |
| `/api/files/*`（读取、下载、列表） | 任意登录角色 | admin 或 operator；面板数据目录与配置文件仅 admin |
| `/api/ws/nodeterm/:id` | 任意登录角色 | admin 或 operator |
| `/api/sessions`、`/api/auth/sessions` | 任意登录角色，返回全部会话 | 只返回当前用户的会话；admin 可看全部 |
| `/api/audit/export` | 任意登录角色 | admin 或 operator |
| `/api/setting/upgrade/check` | GET，但会发起外部请求 | admin 或 operator，并改为 POST |
| `/api/dns/accounts` | 任意登录角色 | 确认响应不含密钥原文；含则限 admin |
| `/api/firewall/rule`、`/rules/import` | 任意可写角色 | 维持 operator，但需先完成 B2 |

## 附录 B：检查过且做得好的地方

- 密码使用 bcrypt，默认成本；会话与 Token 的比较使用恒定时间函数。
- 扫码票据 60 秒一次性，二维码记录有定时清扫。
- 解压路径做了词法锚定，面板没有直接使用 `v-html`。
- 证书私钥、ACME 账户密钥、脚本包均以 0600 或 0700 落盘。
- 漏洞扫描的修复动作用参数数组执行，不经过 shell。
- 前端静态资源带长缓存且 `index.html` 为 `no-store`。
- 签名密钥与本机配置已在 `.gitignore` 中且未被跟踪。
