# 寒语馨面板 优化建议

> 依据：本地工作目录 `webmblx`（面板 v0.42.18）的源码静态阅读，2026-11-25。
> 说明：以下结论来自读代码，未做运行验证；行号以当前工作目录为准，改动后可能偏移。行号后的函数名可作为定位依据。

## 概览

| 优先级 | 数量 | 主题 |
| --- | --- | --- |
| P0 | 3 | 只读角色（viewer）可提权到管理员或 root |
| P1 | 13 | 凭据与审计泄露、传输校验缺失、可导致数据损坏的缺陷 |
| P2 | 10 | 性能、资源占用、文档与工程一致性 |

P0 三条的共同原因是路由按“能否访问”分组，而没有逐条声明最低角色，下面第 1 至 3 条建议当天修复，改动量都在几行以内。

---

## 一、P0：viewer 角色提权

viewer 的拦截逻辑在 `internal/auth/auth.go:329-340`：只拦截非 GET 方法。因此凡是 GET 且有副作用或返回敏感数据的接口，viewer 都能调用。

### 1. viewer 可下载面板完整备份

- 位置：`cmd/server/main.go:124`（`settingMod.Register(protected)`），`internal/modules/setting/setting.go:52`（`GET /setting/panel-backup`）。
- 现象：该接口是 GET，挂在 `protected` 组上。
- 影响：备份包包含 `panel.db`、`config.yaml` 与托管证书私钥。库中会话令牌、开放 API Token、MCP Token 都是明文，`config.yaml` 含安全入口与本地加密密钥。只读用户下载后即完全接管面板。
- 建议：移到 `protectedAdmin`；或改为 POST 并要求管理员二次确认。

### 2. viewer 可读取服务器任意文件

- 位置：`cmd/server/main.go:112`（`filem.New(...).Register(protected)`）。
- 现象：文件浏览、读取、下载接口对 viewer 开放。
- 影响：可读取 `/opt/hanyuxin/config.yaml`、`data/panel.db`、`/etc/shadow` 等任意文件，后果同上；`/etc/shadow` 可用于离线破解。
- 建议：文件模块整体移到 `protectedRW`；至少读取与下载限定为 admin/operator。另外对面板自身的 `data_dir`、配置文件与证书目录做路径拒止，避免通过文件接口绕过备份下载的权限。

### 3. viewer 可打开节点 root 终端

- 位置：`cmd/server/main.go:99`（`/api/ws/nodeterm/:id` 只挂了 `EntranceRequired` 与 `Middleware`）。
- 现象：WebSocket 握手是 GET，不在 viewer 拦截范围内；该路由也没有像本机终端那样加 `RequireRole`。
- 影响：只读用户可在任意已接入节点上获得 root shell，且该通道没有命令留痕（见第 16 条）。
- 建议：补上 `authSvc.RequireRole(auth.RoleAdmin, auth.RoleOperator)`。

### 治本建议：路由默认拒绝

三处遗漏都源于在 `main.go` 里手工分组。建议把最低角色作为注册参数强制声明（模块注册函数必须接收一个明确的权限组），并在启动时输出“路由—角色”清单；再补一个遍历路由表的路由权限测试，三条 P0 都可以直接写成测试用例。

---

## 二、P1：安全与数据安全

### 4. 审计日志明文记录 SSH 私钥与口令

- 位置：`internal/audit/audit.go:42`，`sanitizeBody`。
- 现象：脱敏正则为 `password|passwd|pwd|secret|token|api[_-]?key|auth`，且只处理 JSON 顶层键。`/api/nodes/ssh-install` 请求体中的 `private_key`、`passphrase`（`internal/modules/node/sshinstall.go:37-39`）都不匹配。
- 影响：私钥与口令以明文写入 `data/audit/*.log`，保留 7 天。
- 建议：正则补充 `private[_-]?key|passphrase|credential`；递归处理嵌套对象；非 JSON 或超过一定体积的请求体只记录摘要。

### 5. 会话 Cookie 缺少 Secure 标志

- 位置：`internal/auth/auth.go:200`、`:520`，`bind.go:171`，`qrlogin.go:373`。
- 现象：只设置了 `HttpOnly` 与 `SameSite=Lax`。
- 影响：面板允许在配置中关闭 TLS，此时会话 Cookie 可随明文请求被嗅探。
- 建议：`cfg.Server.TLS.Enabled` 为真时设置 `Secure: true`。

### 6. 未配置可信代理，客户端 IP 可伪造

- 位置：`cmd/server/main.go:74`（`gin.New()` 之后没有调用 `SetTrustedProxies`）。
- 现象：Gin 默认信任所有代理，`c.ClientIP()` 取 `X-Forwarded-For`。
- 影响：登录失败锁定按 IP 计数（`auth.go` 的 `recordFail`/`locked`），伪造该头即可绕过锁定；审计日志中的 IP 同样可伪造。
- 建议：默认 `r.SetTrustedProxies(nil)`，需要反代时通过配置项显式声明；锁定改为“IP + 用户名”双维度。

### 7. 登录失败计数表不回收

- 位置：`internal/auth/auth.go:79-100`，`fails map`。
- 现象：某个 IP 的记录只在该 IP 再次登录时清理。
- 影响：被分布式扫描期间每个源 IP 留下一个条目，长期运行内存持续增长。
- 建议：后台定时清理，或改用带过期的结构。

### 8. Agent 连接面板时跳过证书校验

- 位置：`cmd/agent/main.go:143`（`InsecureSkipVerify: true`）。
- 影响：使用 `wss://` 时，中间人可冒充面板向 Agent 下发命令，而 Agent 以 root 执行。
- 建议：默认校验证书；自签场景提供 `--ca-pin <SPKI SHA256>` 指纹参数（APP 端已有同类实现）。

### 9. 令牌明文存库

- 位置：`internal/auth/apitoken.go`，`core.Session`。
- 现象：开放 API Token、MCP Token、Web 与 APP 会话令牌均以原文保存在 `Setting` 与 `Session` 表。
- 影响：任何一次数据库文件或备份包泄露都等于令牌泄露，与第 1、2 条叠加后风险放大。
- 建议：只保存 SHA-256，生成时展示一次；校验时对传入值取哈希后比较。

### 10. MCP 回环信任的判据可被同机反代绕过

- 位置：`internal/modules/mcp/mcp.go:585`（`X-MCP-Loopback: 1`），接收端在 `internal/auth/auth.go`。
- 现象：MCP Token 的放行条件是“来源地址为回环且带固定头值”。
- 影响：面板与本机 Nginx 反代同机部署时，所有外部请求的来源都是 `127.0.0.1`，MCP Token 便不再受“仅限 `/api/mcp`”约束，可按自身 scope 调用 REST 接口。
- 建议：不走真实 HTTP，改用进程内的 `http.RoundTripper` 或直接函数调用；若保留 HTTP，头值改为进程启动时生成的随机值。

### 11. 自升级的校验与版本比较

- 位置：`internal/modules/setting/setting.go:878`、`:767`。
- 现象：`req.SHA256` 为空时跳过校验；下载地址不受限制；`has_update` 用“版本号不相等”判断。
- 影响：远端清单为旧版本时也会提示“有更新”，实际是降级。
- 建议：SHA256 必填；下载地址限定 HTTPS 与域名白名单；版本改用语义化比较。

### 12. 解压存在符号链接穿越与压缩炸弹风险

- 位置：`internal/archive/archive.go:162-171`（`UnTarGz`）。
- 现象：先按条目创建指向任意路径的符号链接，后续文件条目路径只做了词法拼接，写入时会跟随该链接写到目标目录之外；解压也没有总字节数与条目数上限。
- 建议：拒绝 `TypeSymlink`/`TypeLink`，或校验 `Linkname` 落在目标目录内；每个文件写入前 `EvalSymlinks` 复核；限制解压总大小。

### 13. HTTP 服务未设头部超时

- 位置：`cmd/server/main.go:215`。
- 现象：`http.Server` 只设置了 `Addr` 与 `Handler`。
- 建议：增加 `ReadHeaderTimeout`、`IdleTimeout`，避免慢连接长期占用。

### 14. 数据库密码原样拼入 shell 脚本

- 位置：`internal/modules/dbmgr/dbmgr.go:942`、`:962`、`:1082`，`internal/modules/cron/cron.go:420`、`:440`。
- 现象：`export MYSQL_PWD=%s` 直接格式化密码。
- 影响：密码含引号、`$`、反引号时脚本损坏，极端情况下形成命令注入。
- 建议：做 shell 单引号转义，或经标准输入、临时凭据文件传递。

### 15. 命令执行日志可能带出密码

- 位置：`internal/execx/execx.go`。
- 现象：完整的命令行与失败输出写入 `panel.log`。
- 建议：对命令行与输出复用审计脱敏规则。

### 16. 终端命令留痕不完整

- 位置：`internal/modules/term/term.go:94`、`:274`（`lineRecorder` 仅两处）。
- 现象：本机终端与 SSH 终端有命令记录，容器终端（`handleDockerExec`）与节点终端（`HandleNodeTerm`）没有。
- 建议：两条通道接入同一记录器；文档中“终端命令留痕”的表述同步修正。

### 17. WebSocket 并发写与读上限

- 位置：`internal/modules/term/term.go`（`handleSSH` 的空闲检测协程与输出协程会同时写同一连接）。
- 影响：gorilla/websocket 要求同一时刻只有一个写者，并发写可能造成帧交错。
- 建议：所有写操作经同一把写锁或单一发送协程；各 WebSocket 连接统一设置 `SetReadLimit`。

### 18. 分片上传可能清空目标文件

- 位置：`internal/modules/filem/filem.go:432-449`（`uploadFinish`）。
- 现象：先 `os.Create(target)` 再逐片校验，分片缺失时目标文件已被截断；每片以 `os.ReadFile` 整体读入内存（单片上限 64 MB）；`data/chunks` 下未完成的目录没有过期清理。
- 建议：先校验全部分片存在，合并到临时文件后 `rename`；改为流式 `io.Copy`；启动时或定时清理超过一定时长的分片目录。

### 19. 面板证书签发会中断全部站点

- 位置：`internal/modules/setting/setting.go:304-315`（`acmeIssue`）。
- 现象：HTTP-01 验证前先 `systemctl stop nginx`，签发后恢复，约 15 秒。
- 影响：期间该服务器上所有网站不可访问。
- 建议：项目已集成 9 家 DNS 服务商 API，可改用 DNS-01；或在 Nginx 中加一条 `.well-known/acme-challenge` 的转发规则，无需停服。

---

## 三、P2：性能与资源

### 20. 仪表盘每次轮询都实时计算进程占用

- 位置：`internal/modules/dashboard/dashboard.go:154`、`:193-200`（`topProcesses`），`web/src/views/Dashboard.vue:300`。
- 现象：前端每 3 秒请求一次 `/dashboard/summary`，后端每次都遍历全部进程并逐个计算 CPU；标签页切到后台仍继续轮询。进程数多的机器上这是持续的 CPU 开销，与“小内存机轻量运行”的目标相悖。
- 建议：在采样协程里顺带计算并缓存 Top N，接口直接返回缓存；前端监听 `visibilitychange`，隐藏时暂停。

### 21. 前端公共包体积偏大

- 位置：`web/vite.config.ts:14`，产物 `web/dist/assets/index-*.js` 约 1.63 MB。
- 现象：路由已做懒加载，但 Vue、Ant Design Vue、Pinia、Axios 等公共依赖全部打进入口 chunk，登录页也要完整下载；`chunkSizeWarningLimit` 调到 2000 后构建不再提示。
- 建议：用 `manualChunks` 把组件库与框架拆成独立 vendor 包以利用长缓存；告警阈值恢复默认，避免掩盖体积回退。

### 22. SQLite 并发与刷盘设置

- 位置：`internal/core/db.go:106`。
- 现象：只开启了 WAL，没有 `busy_timeout` 与 `synchronous` 设置，连接池也未限制。
- 影响：终端逐行落库、节点指标定时写入与页面请求并发时容易出现 `database is locked`。
- 建议：追加 `PRAGMA busy_timeout=5000; PRAGMA synchronous=NORMAL;`，写连接限制为 1。

### 23. 升级时把二进制整体读入内存

- 位置：`internal/modules/setting/setting.go:891`、`:902`。
- 现象：备份旧二进制与写入新二进制都经过 `ReadFile`/`ReadAll`，瞬时占用约为二进制体积的两倍（amd64 约 104 MB）。
- 影响：安装脚本设置了 `GOMEMLIMIT=64MiB`，小内存机自升级时容易触发交换或被系统杀掉。
- 建议：改为文件到文件的流式拷贝加 `rename`。

### 24. 节点指标写库与清理

- 位置：`internal/modules/node/node.go`（`HandleAgent` 上报处理、`remove`）。
- 现象：每个节点每 15 秒写两次库；删除节点时未同步删除其指标数据。
- 建议：上报改为批量或按分钟聚合落库；删除节点时级联清理。

### 25. 审计日志读取

- 位置：`internal/audit/audit.go`（`auditDir`、`readAll`、`list`）。
- 现象：目录使用相对路径 `data/audit`，未取 `cfg.DataDir`；列表请求在持锁状态下把 7 天日志全部读入内存后再分页，期间阻塞写入。
- 建议：使用配置的数据目录；按天文件逐个读取并先过滤；或改为索引文件加偏移量。

### 26. Agent Token 走 URL 查询参数

- 位置：`internal/modules/node/node.go:222`（`c.Query("token")`）。
- 影响：Token 可能出现在反代的访问日志中。
- 建议：改为握手后的首条消息或 `Sec-WebSocket-Protocol` 子协议携带。

### 27. 命令执行的超时与输出

- 位置：`internal/execx/execx.go`。
- 现象：输出先无界累积再截断；超时只结束直接子进程，子进程派生的进程不受影响。
- 建议：使用带上限的写入器；以 `Setpgid` 启动并按进程组结束。

### 28. Android 客户端日志与连接复用

- 位置：`app-android/.../data/ApiClient.kt:92-125`。
- 现象：日志拦截器把 Token 前 10 位与安全入口串输出到 logcat；OkHttp 客户端按“主机 + 令牌 + 指纹”缓存，令牌续期后旧条目不会淘汰。
- 建议：日志仅在调试构建中输出；缓存键去掉令牌（令牌在拦截器中按当前值注入），并限制缓存数量。

### 29. 权限范围与文档不一致

- 位置：`internal/auth/apitoken.go:28`（`scopePrefixes`），`internal/modules/node/node.go:537-600`。
- 现象：`docs/API.md` 列出的 `dns` 权限范围在代码中不存在，自定义权限的 Token 无法访问域名解析接口；节点文件相关处理函数已实现但没有注册路由，文档中却有记载。
- 建议：补齐 `/api/dns` 范围；决定是否开放节点文件接口，并同步文档。

---

## 四、工程质量

### 30. 自动化测试

Go 侧 90 个源文件只有 6 个测试文件，前端与 Android 工程没有测试目录。建议优先覆盖四类纯逻辑且容易写成表驱动测试的部分：路由最低角色（见第一节治本建议）、审计脱敏、归档解压的路径处理、Token 权限范围匹配。这四项正好对应本文中风险最高的条目。

### 31. 大文件拆分

`internal/modules/appstore/appstore.go` 约 127 KB，建议按“安装、升级、卸载、状态、备份”等职责拆分。`setting.go` 中有 7 处直接使用 `exec.Command`，与项目“命令执行统一走 `execx`”的约定不一致，统一后超时、日志与脱敏才能生效。

### 32. 上一份说明文档已列出的事项

版本信息分散、一键安装下载链路、`deploy/hanyuxin.service` 与安装脚本不一致、Makefile 细节、文档过期、仓库根目录的大体积产物等，见《寒语馨面板-项目说明文档》第 10 章，此处不再重复。

---

## 五、建议的处理顺序

| 批次 | 条目 | 理由 |
| --- | --- | --- |
| 第一批 | 1、2、3、5、6 | 改动小，直接消除只读角色提权与锁定绕过 |
| 第二批 | 4、8、9、10、16、18、19 | 防止凭据泄露、数据损坏与服务中断 |
| 第三批 | 11、12、13、14、15、17、26、27、29 | 加固与一致性 |
| 第四批 | 7、20 至 25、28、30、31 | 性能、资源与工程改进 |

每批完成后建议跑一次 `scripts/smoke.sh`，并在第二批起补充对应的单元测试。
