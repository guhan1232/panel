# 运维三件 UI 审查报告（key: ops）

- 审查对象：`ui/FirewallCertsScreen.kt`（防火墙+证书）、`ui/CronScreen.kt`（计划任务）、`ui/ProcNodesScreen.kt`（进程+节点）
- 源码根：`app-android/app/src/main/java/cn/hanyuxin/panel/`
- 日期：2026-11-27。所有行号为当前快照真实行号。
- 严重度：P1 功能缺陷（会话/数据正确性）＞ P2 交互缺陷 ＞ P3 打磨项。

---

## 0. 额外核查项结论

### 0.1 危险操作确认核查

| 操作 | 确认弹窗 | 证据 | 说明 |
|---|---|---|---|
| 删防火墙规则 | ✅ | FirewallCertsScreen.kt:164-173 | 文案说明"同步前系统防火墙规则保持不变"（:168）；确认按钮红色（:170） |
| 删 SSL 证书 | ✅ | FirewallCertsScreen.kt:275-284 | 文案提示站点 HTTPS 将失效（:279） |
| 删计划任务 | ✅ | CronScreen.kt:196-205 | 文案提示连带删除执行日志（:200） |
| 结束进程 | ✅ | ProcNodesScreen.kt:145-152 | 提示"服务类进程可能被 systemd 自动拉起"（:149）；`procKill(pid, false)` 温和模式（:150，Api.kt:284-286 force=false） |
| 服务 stop/start/restart | ✅ | ProcNodesScreen.kt:154-163 | 统一文案"对 X 执行 action？"；但确认按钮"确定"非危险色、action 为英文原文（见 3.4-F10） |
| **防火墙"同步到系统"** | ❌ | FirewallCertsScreen.kt:103 | 点击即 POST /api/firewall/sync（Api.kt:312）把面板规则刷进系统防火墙，误触可能锁死自己的管理端口。**建议加确认** |
| **任务"立即执行"** | ❌ | CronScreen.kt:122 | 点击即 POST /api/tasks/$id/run（Api.kt:268），成功后仅静默 reload，无任何提示 |
| **节点执行任意 shell** | ❌ | ProcNodesScreen.kt:234-243 | 对话框内点"执行"直接跑脚本，无二次确认；对比其余危险操作均有 AlertDialog。破坏性不低于删任务，**建议加确认或执行前回显目标节点** |

防双击：确认按钮未绑 `enabled=!busy`，依赖 `act` 的 busy 互斥（FirewallCertsScreen.kt:66、CronScreen.kt:71、ProcNodesScreen.kt:65）——重复点击静默 no-op，安全但无反馈。

### 0.2 节点终端 WS 生命周期核查

**事实：节点屏没有 WS 终端。** NodesScreen 与节点的全部交互是同步 HTTP `Api.nodeExec`（ProcNodesScreen.kt:238 → Api.kt:294-297，POST /api/nodes/$id/exec）。全项目唯一 WebSocket 在服务器终端 `TerminalScreen.kt`（Route.Terminal，入口 HubScreens.kt:61，连 /api/ws/terminal）。若共享上下文的"节点终端 WS"指节点屏内有 WS，属描述偏差；以下按 TerminalScreen 核查：

- 建连：`DisposableEffect(server.host)`（TerminalScreen.kt:69-91），Bearer + wm_entrance 头（:71-73）。
- 保活：`pingInterval(30s)`、WS `readTimeout(0)`（:74-78），配置正确。
- **销毁：`onDispose { closed = true; socket.close(1000, "bye") }`（:121-126）——离开屏即优雅关闭，无泄漏；`closed` 标志防止 dispose 后 onFailure/onClosed 再改 UI 状态（:110-117）。生命周期正确。**
- 内存：输出上限 4000 块裁最旧 1000（N25，:82-86），长会话不无限增长。
- 缺口：onFailure 只改状态无自动重连（:110-112），需退出重进；`enabled = status == "已连接（本机）"` 用中文字符串比较当连接态依据（:132、:145、:162），改文案即断功能，建议改枚举。

---

## 1. FirewallScreen（防火墙）

### ① 用途与入口路由
- 防火墙状态/防扫描开关/规则增删/同步到系统。`Router.Route.Firewall(server)`（Nav.kt:61 附近定义，Nav.kt:190 渲染），由运维宫格 push：HubScreens.kt:74 `HubItem("防火墙", ..., Router.Route.Firewall(server))`。退出仅靠系统返回 BackHandler（Nav.kt:171），屏内无返回键。

### ② 布局骨架
- 无 Scaffold/TopAppBar：`Column(fillMaxSize, padding 16)` 手写标题行 + 刷新 IconButton（FirewallCertsScreen.kt:78-82）。无下拉刷新、无轮询（对比 Dashboard 3s 轮询注释 Api.kt:78-80），数据全靠手动刷新。
- 状态卡 PanelCard（:84）、规则列表裸 Card 12dp（:112）内 LazyColumn（:110）。

### ③ 状态与生命周期
- 全 `remember`（:53-60）。Manifest 锁定 `configChanges="orientation|screenSize|keyboardHidden"`（AndroidManifest.xml:22），旋转不重建，仅进程回收丢状态——可接受。
- 加载：`LaunchedEffect(server.host, reload)`（:73-76）走 apiGuard，401 正确回登录（Nav.kt:97-105）。
- 变更：`act()`（:65-71）`rememberCoroutineScope` 启动，busy 互斥、finally 复位；**catch(Exception) 把 401 也吞成错误条，不回登录（见 BUG F1）**。pop 时协程取消，无善后。

### ④ UI/一致性问题
- 弹窗内 FilterChip 经私有 FilterSel（:177-180）——设计系统规定 Segmented 替代 FilterChip（Components.kt:218-244 注释）；与 ProcScreen 直接用 FilterChip（ProcNodesScreen.kt:86-90）形成两种写法。
- 规则卡裸 Card 12dp 圆角（:112）非 PanelCard（16dp+shadow，Components.kt:16-27）。
- 放行/拒绝状态用裸 Text（:117-121）非 TagChip。
- 无硬编码颜色（色板达标）。

### ⑤ 功能 BUG
- **F1（P1）变更操作 401 不回登录**：act 的 `catch (e: Exception) { err = ... }`（:69）吞掉 UnauthorizedException，删规则/加规则/同步/防扫描全部中招；apiGuard 契约（Nav.kt:97-105）与 UnauthorizedException 注释"应回到登录页"（ApiClient.kt:17-18）均未被执行。表现为死会话页面上反复报"未登录或会话已过期"。
- **F2（P2）"同步到系统"无确认**：:103 点击即生效（见 0.1）。
- **F3（P2）添加规则失败时错误被弹窗遮挡**：:154-158 失败时 addOpen 保持开启，err 写到弹窗后面的 ErrorBanner（:105），用户看不到失败原因。
- F4（P3）防扫描 Switch busy 期间可点但 act 静默 return（:97），无 disabled 视觉。
- F5（P3）防扫描开关无乐观更新/无 loading 提示，依赖 reload 全刷（:97 + act reload++）。

### ⑥ 重构建议（最小方案）
1. `act` 内包 `apiGuard`（或提成共享 `runOp`），401 自动回登录。
2. fwSync 加 AlertDialog 确认，文案列出影响。
3. 弹窗内加局部 err 展示（或失败不关弹窗时把 err 传入弹窗）。
4. 标题行换 TopAppBar+返回键；规则卡换 PanelCard、状态换 TagChip。

---

## 2. CertsScreen（SSL 证书）

### ① 用途与入口路由
- 证书列表/删除/HTTP-01 申请。`Router.Route.Certs(server)`（Nav.kt:191 渲染），入口 HubScreens.kt:75。同上仅系统返回。

### ② 布局骨架
- 同防火屏骨架（:212-217 标题行）。无下拉刷新/轮询。说明文案（:218）。列表裸 Card 12dp（:226）。

### ③ 状态与生命周期
- 与防火屏同构：remember（:190-197）、apiGuard 加载（:206-208）、act 变更（:198-204，401 缺陷同 F1）。

### ④ UI/一致性问题
- 剩余天数状态用裸 Text 颜色（:231-237）非 TagChip/StatusDot。
- 签发输出用裸 Text+Monospace 固定 180dp（:258）而非共享 CodeBlock（Components.kt:307-320，专为"日志/命令输出"设计）。
- 文件头注释声明"上传 PEM"（:1），但屏内无上传入口——名不副实（见 F8）。

### ⑤ 功能 BUG
- **F6（P1）同 F1**：删证书/申请证书 401 不回登录（:202）。
- **F7（P2）"剩余 <30 天面板自动续期"（:218）与 UI 状态色打架**：`days_left <= 30` 即标红（:232-234），但文案说 <30 天会自动续期——红被视为告警，语义冲突，用户会误以为需要手动处理。
- F8（P3）`certUpload` API 已定义（Api.kt:321-323）但无 UI 入口，APP 端功能缺口。
- F9（P3，待证）列表 `key = { it.domain }`（:225）：若后端允许同 domain 多条证书，LazyColumn duplicate key 直接崩溃；需后端唯一性约束佐证。

### ⑥ 重构建议（最小方案）
1. act 包 apiGuard；2. 剩余天数着色阈值与自动续期语义对齐（如 ≤30 黄、≤15 红）；3. 输出区换 CodeBlock；4. 补上传 PEM 入口。

---

## 3. CronScreen（计划任务）

### ① 用途与入口路由
- 任务列表/启停/立即执行/删除/执行日志/新建 shell 任务。`Router.Route.Cron(server)`（Nav.kt:187），入口 HubScreens.kt:70。

### ② 布局骨架
- 同前：Column+标题行+刷新（CronScreen.kt:80-84），无下拉刷新/轮询；任务卡裸 Card 14dp（:97）。

### ③ 状态与生命周期
- remember（:57-68）、apiGuard 加载（:78-80）、act（:70-74）。
- 日志查询在 act 内**嵌套 apiGuard**（:102、:144）——401 正确回登录，是三文件中唯一做对的路径，可作为统一改法模板。

### ④ UI/一致性问题
- 任务状态色裸 Text（:114-118）、日志状态裸 Text（:148-152）非 TagChip。
- 日志详情输出裸 Text 320dp（:169）非 CodeBlock。
- 任务卡 14dp 圆角（:97）与防火墙/进程卡 12dp 不一致（同类卡片两规格）。

### ⑤ 功能 BUG
- **F10（P1）变更操作 401 不回登录**：启停/执行/删除/新建走 act（:111、:122、:189、:202）吞 401（:73）。
- **F11（P2）新建任务失败错误被遮挡**：:189 失败时弹窗保持，err 在弹窗后（:87）。
- **F12（P2）"执行"无确认、无反馈**（:122）：立即执行任意已配置任务，成功只静默刷列表，用户无法感知是否已触发。
- F13（P3）新建弹窗关闭行为不一致：`onDismissRequest` 清空 nName/nCmd（:176），"取消"按钮不清空（:192）——同一弹窗两种退出、两种数据残留。
- F14（P3）任务启停 Switch busy 期间可点但静默 no-op（:111），且 toggle 用服务器翻转语义（Api.kt:267），快速连点在 busy 互斥下安全但无反馈。
- F15（P3）cron 表达式无本地校验（:188 仅 isNotBlank），错误格式要到服务器才报错，报错还被弹窗挡住（同 F11）。

### ⑥ 重构建议（最小方案）
1. act 统一包 apiGuard（仿 :102 写法上提）；2. 新建/添加类弹窗内展示 err；3. "执行"加确认或触发后弹"已触发"提示；4. 弹窗退出行为统一（都清或都不清）；5. 日志区换 CodeBlock。

---

## 4. ProcScreen（进程管理）

### ① 用途与入口路由
- 进程列表/结束进程 + systemd 服务 stop/start/restart。`Router.Route.Proc(server)`（Nav.kt:188），入口 HubScreens.kt:72。

### ② 布局骨架
- 同前骨架（ProcNodesScreen.kt:84-91）。Tab（进程/服务）+ 排序 FilterChip 行（:86-90）；无下拉刷新、无轮询——进程列表这种秒级变化的数据不轮询，陈旧感最强。

### ③ 状态与生命周期
- remember（:53-62）、act（:64-70）、`LaunchedEffect(server.host, reload, tab, sort)`（:72-79）——切 Tab/排序自动重拉，tab/sort 参与键正确。

### ④ UI/一致性问题
- Tab 与排序用 FilterChip（:86-90），设计系统规定 Segmented（Components.kt:218-244 注释）；且 Tab 与排序混排一行，小屏拥挤。
- 进程卡/服务卡裸 Card 12dp（:101、:121）非 PanelCard。

### ⑤ 功能 BUG
- **F16（P1）变更操作 401 不回登录**（:67；kill/service action 在 :150、:160）。
- **F17（P2）服务重启无差异化文案**：stop/start/restart 统一"对 X 执行 restart？"式英文 action（:159），确认按钮"确定"非危险色（:160）——重启生产服务的确认强度低于删任务。
- F18（P3）服务列表 `items(list)` 无 key（:120），刷新时动画/状态不保。
- F19（P3）排序切换与刷新共用 reload 键无竞态（LaunchedEffect 串行），但切 tab 时另一列表旧数据残留展示（:98-99 判空仅看当前 tab 的 list），旧数据 + Loading 状态交替，轻微。

### ⑥ 重构建议（最小方案）
1. Tab 换 Segmented、排序独立一行；2. 服务操作确认按钮按 action 着色（stop/restart 红色）并翻译 action；3. 服务列表补 key；4. act 包 apiGuard。

---

## 5. NodesScreen（节点管理）

### ① 用途与入口路由
- 节点状态列表/远程执行脚本。`Router.Route.Nodes(server)`（Nav.kt:189），入口 HubScreens.kt:73。新增节点指引用 Web 端（:194）。

### ② 布局骨架
- 同前骨架（ProcNodesScreen.kt:183-187），无轮询——节点 last_seen 是典型轮询数据，现状只能手动刷。

### ③ 状态与生命周期
- remember（:172-178）、apiGuard 加载（:180-182）。**此屏无 act 封装**，busy 只在执行时手动置位（:235-242）——模式与其它屏不一致，执行分支裸 try/catch（见 F20）。

### ④ UI/一致性问题
- "已上报"用裸 Text+OkGreen（:202-205）非 StatusDot+TagChip。
- 执行输出裸 Text 220dp（:230）非 CodeBlock。
- 节点卡 14dp 圆角（:193）与进程卡 12dp 不一致。

### ⑤ 功能 BUG
- **F20（P1）执行 401 被写进对话框输出区**（:241 `"执行失败: 未登录或会话已过期"`），不回登录；且加载列表虽走 apiGuard，执行分支绕开。
- **F21（P1）nodeExec 受 120s 读超时限制**：同步 HTTP POST（Api.kt:294-297），clientFor `readTimeout(120s)`（ApiClient.kt:105）；脚本跑超 2 分钟必 SocketTimeout，UI 显示"执行失败: timeout"（:241），**无法区分节点上脚本已执行还是没执行**（重试可能重复执行破坏性脚本）。TerminalScreen 对 WS 特意设 readTimeout(0)（TerminalScreen.kt:77），节点 exec 无同等待遇。建议改异步任务轮询或专用超时。
- **F22（P2）任意脚本执行无确认**（:234-243，见 0.1）。
- **F23（P2）"已上报"无时效判断**（:202-205）：last_seen 非空即绿——掉线三个月的节点仍显示在线绿字；:209 虽展示"最近上报时间"，但状态语义失真。建议阈值（如 >10 分钟转灰）。

### ⑥ 重构建议（最小方案）
1. 执行前二次确认（回显目标节点名）；2. last_seen 加时效阈值着色；3. nodeExec 异步化或延长专用超时 + 超时文案注明"脚本可能仍在执行"；4. 状态行换 StatusDot。

---

## 6. 与共享组件/设计系统不一致清单（汇总）

1. **Segmented 未用**：ProcScreen Tab+排序用 FilterChip（ProcNodesScreen.kt:86-90）；FirewallScreen 弹窗经私有 FilterSel 用 FilterChip（FirewallCertsScreen.kt:177-180）。Components.kt:218-244 明确 Segmented"替代 TabRow/FilterChip"。
2. **PanelCard 未用于列表卡**：裸 Card 圆角 12dp（FirewallCertsScreen.kt:112、226；ProcNodesScreen.kt:101、121）与 14dp（CronScreen.kt:97；ProcNodesScreen.kt:193）并存，PanelCard 规范 16dp+shadow(2dp)（Components.kt:16-27），且丢浮起阴影。
3. **StatusDot/TagChip 未用**：节点已上报（ProcNodesScreen.kt:202-205）、任务状态（CronScreen.kt:114-118、:148-152）、规则放行/拒绝（FirewallCertsScreen.kt:117-121）、证书剩余天数（:231-237）均为裸 Text。
4. **CodeBlock 未用**：任务输出（CronScreen.kt:169）、证书签发输出（FirewallCertsScreen.kt:258）、节点执行输出（ProcNodesScreen.kt:230）均为裸 Text+Monospace，Components.kt:307-320 的深色代码块正是为此设计。
5. **全屏页无 TopAppBar/返回键**：五屏均只有标题行+刷新（FirewallCertsScreen.kt:79-81、:214-216；CronScreen.kt:81-83；ProcNodesScreen.kt:84-89、:184-186），对比 SettingsScreen.kt:87-92 的 TopAppBar+ArrowBack 模式；退出全靠系统 BackHandler（Nav.kt:171）。
6. **ActionChip 归属错位**：定义在 DockerScreen.kt:405-411，三个运维屏跨文件引用兄弟屏私有组件，应上提 Components.kt。
7. **act 与 apiGuard 契约割裂**：apiGuard（Nav.kt:97-105）只覆盖加载路径；四份 act 副本（FirewallCertsScreen.kt:65/:198、CronScreen.kt:70、ProcNodesScreen.kt:64）+ NodesScreen 无封装的手写分支（ProcNodesScreen.kt:235-242），五处实现三两种写法。
8. **硬编码颜色：无发现**（达标）；字号 11/12/13.sp 直接硬编码遍布三屏（设计系统组件亦如此，属项目级风格）。

## 7. 待证项

- 证书 domain 唯一性（决定 F9 是否成立）：查面板后端 /api/certs 实现或文档。
- nodeExec 服务端是否异步/有无脚本超时（决定 F21 的修法）：查后端 /api/nodes/$id/exec。

## 8. 建议下一步

优先级从高到低：① 把 act 统一上提为共享 `runOp`（内嵌 apiGuard），一次修掉 F1/F6/F10/F16/F20；② 给 nodeExec 定异步方案（F21）；③ fwSync / taskRun / nodeExec 三处补确认（F2/F12/F22）；④ 组件替换批量改（Segmented/PanelCard/TagChip/CodeBlock）。
