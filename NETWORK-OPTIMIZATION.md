# CluPanel 网络与性能优化方案

> 面向本仓库（Go 1.26 + React 19 单二进制面板）的完整优化方案，取代同名的上一版"选型评估"。
>
> **结论**：面板的网络瓶颈不在"并发连接数"，而在**节点通道的可靠性缺陷、单连接数据库上的同步读写、每 3 秒一次的重轮询，以及完全没有压缩的传输**。这四类问题都不需要换网络库。
>
> 证据标注：**[已实测]** 表示在本仓库跑过验证命令；**[代码推断]** 表示由源码读出、尚未在运行环境中复现。

---

## 一、与上一版的差异

继续读源码后，上一版有 3 处结论需要修正：

| 上一版结论 | 修正 |
|---|---|
| 本机终端"8 KB 缓冲阻塞写 WS，没有背压" | **说法有误**。本机 / 容器 / SSH 终端走 `wsWriter`，带 10s 写期限、失败即关连接（`internal/modules/term/term.go:41-68`）。阻塞写本身就是对 PTY 的背压，行为是合理的。真正没有保护的是**节点终端**（见 2.1）。 |
| 最划算的改动之一是"引入 ants 协程池" | **优先级下调**。面板的并发由交互式会话驱动，量级很小；现有两处临时 `chan` 信号量（`internal/modules/traffic/collector.go:447`、`internal/modules/vulnscan/vulnscan.go:404-412`）已经起到了限流作用。ants 是可选项，不是优先项。 |
| 分片上传合并"逐片串行校验拷贝"可并发化 | **已降为最低优先级**。合并阶段写入必须顺序（同一临时文件 + 整文件摘要），接收阶段本来就是流式（`internal/modules/filem/filem.go:797`），收益有限。 |

另外新增了 5 个上一版没有发现的问题，其中 1 个已实测确认会丢数据（2.3 的 P0-1）。

---

## 二、约束条件

任何方案都要先过这四关：

| 约束 | 来源 | 影响 |
|---|---|---|
| `GOMEMLIMIT=64MiB` + `GOGC=50`，常驻约 44 MB | `scripts/install.sh:298-299` | 不能用"内存换吞吐"；`GOGC=50` 下分配密集的方案会显著增加 CPU |
| 安装脚本只放行 `$PORT/tcp` | `scripts/install.sh:329,331` | QUIC 走 UDP，当前不会被放行 |
| 面板支持反向代理部署 | `cmd/server/main.go:84-89`（`trusted_proxies`） | 经 Nginx 反代时 h3 / QUIC 不会自动透传，任何新传输都必须保留 WS 回退 |
| CSS 层序由三处 `@layer` 声明锁定 | `AGENTS.md` | 任何静态资源处理都不能合并或重排 CSS chunk |

---

## 三、问题清单

### 3.1 节点通道（`internal/modules/node/node.go`、`cmd/agent/main.go`）

| # | 问题 | 位置 | 证据 |
|---|---|---|---|
| A1 | **面板写 Agent 没有写期限**。Agent 侧 TCP 卡住时，`send` 会在 `wmu` 上无限阻塞，之后所有发往该节点的调用全部挂起 | `node.go:82-86` | 代码推断 |
| A2 | **Agent 读没有读期限，也没有 ping/pong**。面板进程被杀或网络半开时，Agent 只能等 TCP 重传超时（默认十几分钟量级）才重连 | `cmd/agent/main.go:199-201` | 代码推断 |
| A3 | **连接断开时不通知等待中的调用**。`pending` / `pendingFile` 里的请求会一直等到各自的超时（exec 最长 `TimeoutSec+10s`） | `node.go:295-346` 未做清理 | 代码推断 |
| A4 | **节点终端回写浏览器没有写期限、没有互斥**。浏览器卡住时，这一行写会阻塞 Agent 的整个读循环，该节点的指标入库、命令结果全部被堵住 | `node.go:342` | 代码推断 |
| A5 | **终端桥注册晚于 `term_open` 下发**。Agent 的首批输出可能到达时 `terms[termID]` 还不存在，被直接丢弃 | `node.go:710` 先发，`node.go:719-721` 后注册 | 代码推断 |
| A6 | **文件读取上限与面板帧上限冲突**。Agent 允许读 8 MB 文件并 base64 编码（约 10.7 MB），而面板的单帧读上限是 4 MB，超过后面板关闭整条 Agent 连接 | `cmd/agent/main.go:348,357` 对 `node.go:267` | 代码推断 |
| A7 | **指标入库发生在读循环里，且每条指标 2 次写库**（插入 + 更新 `last_seen`）。数据库只有 1 个连接，读循环会被任何慢查询拖住 | `node.go:308-313`、`internal/core/db.go:165` | 代码推断 |
| A8 | **`exec` 不感知客户端断开**。浏览器取消后，面板仍等到超时，也不会通知 Agent 取消 | `node.go:433-442` | 代码推断 |
| A9 | **Agent 的 `exec` / `file` 无并发上限**。每条指令起一个 goroutine，没有信号量 | `cmd/agent/main.go:206,215` | 代码推断 |
| A10 | `exec` 与 `ExecOnNode` 是两份近乎相同的代码 | `node.go:398-443`、`node.go:486-533` | 代码推断 |
| A11 | 节点列表存在 N+1 查询：每个节点单独查一次最新指标，并各加一次锁 | `node.go:366-381` | 代码推断 |
| A12 | 重连退避固定 3s，无抖动。面板重启时全部 Agent 会在同一时刻重连 | `cmd/agent/main.go:138,150` | 代码推断 |

### 3.2 终端（`internal/modules/term/term.go`、`web/src/pages/Terminal/term-session.ts`）

| # | 问题 | 位置 | 证据 |
|---|---|---|---|
| B1 | **PTY 原始字节以文本帧发送**。8 KB 一次读取可能把一个多字节 UTF-8 字符切成两帧，每帧单独看都是非法 UTF-8；输出非 UTF-8 内容（如 GBK）时同样如此。表现为中文乱码，部分浏览器会直接断开 | `term.go:352,444,213` | 代码推断，未在浏览器复现 |
| B2 | 本机终端与容器终端**没有读期限，也没有空闲超时**（SSH 终端有 10 分钟提醒 / 15 分钟断开）。关掉的标签页若未触发关闭帧，PTY 与 goroutine 会一直留着 | `term.go:364-378,454-467` 对比 `term.go:171-202` | 代码推断 |
| B3 | **节点终端没有 PTY**。Agent 用 `StdinPipe` / `StdoutPipe` 启动 shell，没有 TTY、无法传递窗口大小；前端的 `ResizeObserver` 只做了适配，没有通知 Agent | `cmd/agent/main.go:429-439`、`web/src/pages/Nodes/NodeTerminal.tsx:30` | 代码推断 |
| B4 | 节点终端输出是 **JSON + base64 双重编码**，每 4 KB 一个 JSON 帧，体积增加约三分之一，面板还要再解码一次 | `cmd/agent/main.go:450-455`、`node.go:336-342` | 代码推断 |
| B5 | 前端用 `event.data.startsWith('{"type":')` 判断控制帧，PTY 输出里恰好出现该前缀时会被误解析 | `term-session.ts:107` | 代码推断 |

### 3.3 数据库（`internal/core/db.go`、`internal/modules/node/node.go`）

| # | 问题 | 位置 | 证据 |
|---|---|---|---|
| C1 | **小时聚合从未生效，3 天以上的节点指标实际会丢失。** 聚合 SQL 用了 MySQL 的 `date_format`，面板是 SQLite，查询报错；错误被 `rerr == nil` 分支吞掉，不写日志。原始指标 3 天后被清理，小时表始终为空 | `node.go:544-549` | **已实测**：在 SQLite 上执行同一 SQL 返回 `no such function: date_format`，换成 `strftime` 后正常返回 1 行 |
| C2 | **连接池上限为 1**。WAL 模式本允许"一写多读"并发，单连接使所有读写串行，一个慢查询会阻塞整个面板，包括 Agent 读循环里的指标写入 | `internal/core/db.go:165-166` | 代码推断 |

### 3.4 仪表盘与轮询（`internal/modules/dashboard/dashboard.go`、`web/src/pages/Dashboard/useDashboardModel.ts`）

| # | 问题 | 位置 | 证据 |
|---|---|---|---|
| D1 | **每次轮询都全量枚举进程**。`topProcesses` 对每个进程调用 `CPUPercent`、`Name`、`MemoryPercent`，每 3 秒执行一遍，进程数多的机器上开销明显 | `dashboard.go:193-213` | 代码推断 |
| D2 | 每次轮询都重新读取 `host.Info`、所有挂载点用量 | `dashboard.go:135-152` | 代码推断 |
| D3 | **每次都返回完整 120 点历史**（约 18 KB JSON），而其中 119 点客户端已经有了 | `dashboard.go:131-133,165` | 代码推断 |
| D4 | **标签页在后台时仍以 3 秒间隔轮询**，没有监听页面可见性 | `useDashboardModel.ts:68-77` | 代码推断 |

### 3.5 传输与静态资源（`embed.go`、`web/dist`）

| # | 问题 | 位置 | 证据 |
|---|---|---|---|
| E1 | **没有任何压缩**。产物目录里没有 `.gz` / `.br` 文件，Go 端也没有压缩中间件 | `embed.go:43-54` | 已实测：`web/dist` 下 0 个压缩文件 |
| E2 | 前端产物共 7.9 MB，其中字体 74 个文件占 4.7 MB；`vendor-react` 803 KB、`vendor-echarts` 510 KB、`vendor-xterm` 293 KB 均以原始体积传输 | `web/dist/assets` | 已实测：`du` 统计 |
| E3 | API 的 JSON 响应未压缩，仪表盘、节点列表这类高频接口每次传完整明文 | `internal/core/resp.go:16-23` | 代码推断 |
| E4 | 每个静态请求都把整个文件读进内存再输出；`index.html` 每次请求都重新读取 | `embed.go:28,48` | 代码推断 |

### 3.6 文件与对象存储

| # | 问题 | 位置 | 证据 |
|---|---|---|---|
| F1 | S3 上传未指定分片大小与并发数，使用 minio-go 默认值。默认分片较大，在 64 MiB 内存上限下有大备份顶爆内存的风险 | `internal/objectstore/objectstore.go:63` | 代码推断，峰值内存需实测 |
| F2 | 节点文件读取受 A6 影响不可靠；节点文件通道没有分片，单帧承载整个文件 | `cmd/agent/main.go:337-358` | 代码推断 |

### 3.7 库选型结论（保留上一版核对结果）

| 库 | 结论 | 关键依据 |
|---|---|---|
| quic-go | 第三阶段使用，须保留 WS 回退 | v0.65.0 已在 `go.mod` 中（gin v1.12.0 的间接依赖），业务代码尚未使用；QUIC 走 UDP，需先放行 |
| Netpoll | 不引入 | 不支持 Windows；2026-03 已移除 UDP 支持；面向自研 RPC 框架 |
| gnet | 不引入 | TLS 支持仍在 Roadmap；Windows 版仅限开发测试；事件驱动模型与现有 WS 桥不兼容 |
| `x/net/quic` | 不使用 | 文档标注 "not ready for production usage"，无 0-RTT、无地址迁移、无 PMTUD |
| ants | 可选 | 现有信号量已够用，仅在出现明确的短任务高并发场景时引入 |

---

## 四、优化方案

按"先修缺陷，再做减负，最后换传输"的顺序。每一项都可以独立提交、独立回滚。

### 阶段一：修复可靠性缺陷（P0）

#### P0-1 修复小时聚合（C1）

把 `date_format` 换成 SQLite 的 `strftime`，并在查询出错时记录日志。

```go
rows2, rerr := m.db.Raw(`SELECT node_id,`+
	" strftime('%Y-%m-%d %H:00:00', time, 'localtime') AS hr,"+
	" AVG(cpu) AS avg_cpu, MAX(cpu) AS max_cpu, AVG(mem_pct) AS avg_mem, MAX(mem_pct) AS max_mem,"+
	" MAX(load1) AS max_load1, COUNT(*) AS samples "+
	"FROM node_metrics WHERE time > ? GROUP BY node_id, hr HAVING COUNT(*) >= 2", lastHour).Rows()
if rerr != nil {
	slog.Warn("节点小时聚合查询失败", "err", rerr)
	return
}
```

注意：实测中 `time` 列按 UTC 存储（本地 19 点的数据被分到 11 点桶），所以需要 `'localtime'`。落地时按前端月视图的时区约定确认一次。

**验收**：补一个单元测试，写入若干指标后调用 `aggregateHourly()`，断言 `NodeMetricHourly` 有对应行。

#### P0-2 面板写 Agent 加写期限（A1）

```go
const agentWriteTimeout = 10 * time.Second

func (a *agentConn) send(v any) error {
	a.wmu.Lock()
	defer a.wmu.Unlock()
	_ = a.conn.SetWriteDeadline(time.Now().Add(agentWriteTimeout))
	if err := a.conn.WriteJSON(v); err != nil {
		_ = a.conn.Close() // 写失败即关闭，让读循环退出并触发 P0-4 的清理
		return err
	}
	return nil
}
```

**验收**：用 `tc`（或一个只接受连接不读取的假 Agent）模拟对端不读，断言 `send` 在 10s 内返回错误。

#### P0-3 Agent 侧心跳（A2）

Agent 每 20s 发一个 ping，收到 pong 时延长读期限；60s 内没有收到任何帧则关闭并重连。

```go
_ = ws.SetPongHandler(func(string) error {
	return ws.SetReadDeadline(time.Now().Add(60 * time.Second))
})
go func() {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			// WriteControl 可与其他写并发，不需要经过 c.mu
			if err := ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				_ = ws.Close()
				return
			}
		}
	}
}()
```

读循环每次 `ReadJSON` 前设置 `SetReadDeadline`。面板侧不需要改动：gorilla 默认的 ping 处理器会自动回 pong，Agent 的任何帧都会刷新面板的 60s 读期限。

**验收**：用防火墙规则丢弃面板方向的包（模拟半开连接），断言 Agent 在约 60s 内重连，而不是等到 TCP 超时。

#### P0-4 断开时立即失败等待中的调用（A3、A4）

在 `HandleAgent` 的收尾阶段（`defer m.hub.remove` 附近）增加清理：

- 遍历 `pending` 与 `pendingFile`，向属于本节点的 channel 发送错误结果并删除条目；
- 关闭属于本节点的所有终端桥连接。

同时把 `termBridge` 的写入改为带写期限的串行写（与 `term.go` 的 `wsWriter` 相同的做法），避免 A4 的队头阻塞。

**验收**：断开 Agent 连接后，正在等待的 `exec` 请求立即返回错误；节点终端页面立即显示断开。

#### P0-5 消除文件读取上限冲突（A6、F2）

两个改法，推荐后者：

1. 最小改动：把 Agent 的文件读取上限降到 3 MB，与面板 4 MB 帧上限匹配。
2. 正确做法：节点文件按 1 MB 分片传输，面板侧逐片拼接。这样同时去掉了 base64 的体积开销，并为第三阶段的 QUIC 流式传输打好基础。

**验收**：通过节点文件管理读取一个 5 MB 文件，Agent 连接保持不断开。

#### P0-6 终端输出改用二进制帧（B1、B5）

服务端统一用 `websocket.BinaryMessage` 发送 PTY 输出，控制帧继续用 JSON 文本帧。客户端用流式解码器处理二进制帧，跨帧的多字节字符可以正确拼接：

```ts
const decoder = new TextDecoder()
socket.binaryType = 'arraybuffer'
socket.onmessage = (event) => {
  if (typeof event.data === 'string') { /* 控制帧 */ }
  else this.term.write(decoder.decode(event.data, { stream: true }))
}
```

节点终端（`node.go:342`）在 base64 解码后同样改发二进制帧，并合并短时间内连续到达的小块。

**验收**：在终端执行 `cat` 一个含大量中文的文件，以及 `printf '\xe4\xb8'` 后换行再输出，均无乱码、连接不断开。

### 阶段二：减负（P1）

#### P1-1 仪表盘采样与接口拆分（D1、D2、D3）

- 把进程列表、磁盘用量的采集移到后台采样器，按较慢的节奏刷新（例如 10s 一次），接口只读内存快照。
- 历史数据支持增量：请求带上最后一条的时间戳，服务端只返回之后的点。
- 上述改动都在后端完成，前端接口路径不变。

**验收**：进程数为 500 的机器上，`/dashboard/summary` 的耗时与 CPU 占用明显下降（用 `go test -bench` 或压测对比改动前后）。

#### P1-2 页面不可见时暂停轮询（D4）

监听 `visibilitychange`：隐藏时停止定时器，恢复可见时立即刷新一次。

**验收**：切到其他标签页 1 分钟，网络面板里没有 `/dashboard/summary` 请求。

#### P1-3 指标写入移出读循环（A7、A11）

- 指标先写入一个带缓冲的 channel，由单独的 goroutine 批量入库，读循环不再等待数据库。
- 在内存里维护每个节点的最新指标，节点列表与告警回调直接读内存，不再逐节点查询。
- 告警回调目前每 30s 对每个节点查一次最新指标（`cmd/server/main.go:250-259`），改为读同一份内存快照。
- 去掉每条指标一次的 `last_seen` 更新，改为降频更新。

**验收**：人为让数据库慢 5 秒（例如在一个事务里持有写锁），Agent 的读循环仍能即时处理 `exec_result`。

#### P1-4 数据库读写分离（C2）

WAL 模式支持多个读者与一个写者并发。建立两个连接池指向同一文件：写池上限 1，读池上限若干（建议从 4 开始）。改动前先在真实数据上确认 `SQLITE_BUSY` 的出现频率，改动后确认没有增加。

**验收**：并发读请求的 P99 延迟下降；`go test ./...` 全部通过；48 小时运行无 `database is locked` 日志。

#### P1-5 预压缩静态资源（E1、E2、E4）

构建期生成 `.gz` 与 `.br`，由 Go 按请求的 `Accept-Encoding` 直接输出预压缩文件，运行时零压缩开销、零额外内存。

- 字体（woff2）已压缩，跳过。
- 只处理 JS 与 CSS，**不得合并或重排 CSS 文件**（见 `AGENTS.md` 的层序约束）。
- `ServeStatic` 改为按扩展名选择预压缩文件，并设置 `Vary: Accept-Encoding` 与正确的 `Content-Type`。

**验收**：改动后在构建产物上检查 `vendor-react-*.js.gz` 与 `.br` 存在；任选 `.select__trigger`、`table tbody td`、`.list-box-item`，computed `padding-inline` 非 0。

#### P1-6 API 响应压缩（E3）

对 JSON 响应启用 gzip，阈值设为 1 KB，压缩级别用低级别（速度优先，降低 `GOGC=50` 下的 CPU 压力）。压缩缓冲区用 `sync.Pool` 复用。WebSocket 升级请求跳过。

**验收**：`/dashboard/summary` 响应带 `Content-Encoding: gzip`，体积下降明显；面板常驻内存仍在 44 MB 量级。

#### P1-7 其余小项

| 项 | 改动 |
|---|---|
| A5 | 先注册终端桥，再下发 `term_open` |
| A8 | `exec` 使用 `c.Request.Context()`，客户端断开时下发 `exec_cancel` |
| A9 | Agent 侧增加并发上限（例如同时 8 个 `exec`），超出的排队 |
| A10 | `exec` 与 `ExecOnNode` 合并为一个内部函数 |
| A12 | 重连退避改为指数增长并加入随机抖动，上限 60s |
| B2 | 本机与容器终端补上读期限与空闲超时，与 SSH 终端保持一致 |
| B3 | 节点终端改用 `creack/pty`（已是直接依赖）启动 shell，并传递窗口大小 |
| B4 | 节点终端输出改为二进制帧，去掉 base64 与 JSON 封装 |
| F1 | S3 上传显式设置较小的分片与并发数，并实测上传峰值内存 |

### 阶段三：QUIC（P2）

#### 前置条件

1. `scripts/install.sh:328-332` 增加 `$PORT/udp` 放行；已安装机器的升级路径也要覆盖。
2. 阶段一完成。心跳、写期限、分片、二进制帧都与传输层无关，换传输时直接复用。
3. 实测内置 CA 证书（ML-DSA-65）能否完成 QUIC 握手。QUIC 强制 TLS 1.3，不支持时需改用经典算法证书。
4. 选 3 到 5 个不同地区、不同运营商的节点做 UDP 可达性与丢包实测。

#### 设计

| 项 | 方案 |
|---|---|
| 接入方式 | Agent 优先尝试 QUIC（握手超时 3s），失败则回落现有 WS。回落策略由配置项控制，默认关闭 QUIC |
| 监听 | 面板在同一端口的 UDP 上监听，TCP 上的现有服务不变 |
| 流划分 | 每个节点一条 QUIC 连接；`hello` 走控制流；指标用单向流周期发送；每次 `exec`、每次文件操作、每个终端会话各开一条独立的双向流 |
| 证书校验 | 复用 `certLoader` 的证书加载逻辑，ALPN 使用独立协议名；Agent 侧保留 `--ca-pin` 指纹校验 |
| 内存控制 | 显式设置接收窗口与最大空闲时间，限制单连接的并发流数量，数值以实测为准 |
| 可观测性 | 开启 qlog 输出，用于分析握手耗时与丢包 |

#### 验收

- 在 UDP 被完全丢弃的网络里，Agent 在 3s 内回落 WS，功能不缺失。
- 弱网（限速 + 丢包）下，节点终端会话进行中执行一条耗时命令，终端输出不受阻塞。
- 开启 QUIC 后，面板常驻内存仍在上限内。

---

## 五、明确不做

- 不引入 Netpoll / gnet 替换标准库 `net`。
- 不使用 `x/net/quic` 作为生产实现。
- 不把 HTTP/3 作为面板对外服务的默认协议：经 Nginx 反代时不可用，且需要 UDP 放行。
- 不为了压测数字更换协程池库。

---

## 六、回归核对清单

每次改动后执行：

- [ ] `go vet ./...` 与 `go test ./...` 通过
- [ ] `web` 目录下 `npm run typecheck`、`npm run lint`、`npm run test` 通过
- [ ] 构建产物上，`.select__trigger`、`table tbody td`、`.list-box-item` 的 computed `padding-inline` 非 0
- [ ] 面板常驻内存在 44 MB 量级
- [ ] 节点离线后，命令与文件请求立即失败，而不是等到超时
- [ ] Agent 在面板重启后 60s 内重连

---

## 七、实施顺序与风险

| 顺序 | 内容 | 风险 | 回滚方式 |
|---|---|---|---|
| 1 | P0-1 小时聚合修复 | 低。只影响聚合查询 | 还原 SQL |
| 2 | P0-2、P0-3、P0-4 连接可靠性 | 中。新增的心跳与超时可能暴露此前被掩盖的慢网络问题 | 逐项独立提交，可单独回滚 |
| 3 | P0-5、P0-6 终端与文件帧格式 | 中。需要前后端同时发布 | 协议里加版本字段，服务端按版本兼容 |
| 4 | P1-1、P1-2 轮询减负 | 低 | 独立提交 |
| 5 | P1-3、P1-4 数据库 | 中。读写分离需要充分测试 | 连接池上限为配置项 |
| 6 | P1-5、P1-6 压缩 | 低。注意 CSS chunk 顺序 | 独立提交 |
| 7 | 阶段三 QUIC | 高。依赖网络环境 | 配置项默认关闭 |

当前基线：`go vet ./internal/modules/node/` 通过；`go test` 在 `node`、`term` 两个包通过，`dashboard` 包没有测试文件。

---

## 八、实施状态（2026-12-12）

阶段一（P0）与阶段二（P1）已全部落地，逐项独立提交：

| 提交 | 内容 |
|---|---|
| 65353569 | P0-1（C1）小时聚合 date_format→strftime + 空表水位/字符串时间/单连接死锁修复 |
| b1aa56fc | P0-2/3/4（A1/A2/A3/A4）写期限、Agent 心跳、断开清理、退避抖动 + A5/A8/A9/A10/A12 |
| 0e4b8b14 | P0-5/P0-6（A6/F2/B1-B5）文件分片读取、终端二进制帧、节点终端 PTY |
| 1f95be72 | P1-1/2/3（D1-D4/A7/A11）慢采样、增量历史、指标管线（channel 批量入库 + 内存快照） |
| 80065cff | P1-4（C2）连接池 1→4 + WAL 并发读（字面读写分池在面板 QPS 下收益不成比例，用放大池达成同一目标） |
| 2ee9e865 | P1-5（E1/E2/E4）构建期 .br/.gz 预压缩 + ServeStatic 协商 + 入口页缓存（未合并/重排 CSS，层序约束完好） |
| 63268fb9 | P1-6（E3）/api gzip 中间件（1KB 阈值、级别 1、sync.Pool、zip/WS 直通） |
| c33d6268 | P1-7（F1）S3 上传 8MiB 分片 + 2 并发 |

回归核对：go vet + 全量 go test 33 包通过；tsc/eslint（0 错误，1 条遗留警告）/vitest 101/101 通过；
构建产物抽查 .select__trigger/.list-box-item/table td 的 padding 规则在位，index.html 内联
@layer 与 kit 先行加载顺序未动（gen-compress 只新增兄弟文件，不改写任何 CSS）。
节点离线立即失败有单测覆盖（TestAgentDisconnectFailsPendingExec）；Agent 重连退避上限 60s。

待真实环境验证（本机无法模拟）：面板常驻内存 44MB 量级；48h 无 database is locked；
/summary gzip 实测体积；S3 大备份上传峰值内存；进程数 500 机器的 summary 耗时对比。
阶段三（QUIC/P2）按计划暂缓——依赖多地区 UDP 实测，配置项设计为默认关闭。
