# UI 审查报告：概览 / 站点 / 数据库（key=dash）

- 审查对象：`app-android/app/src/main/java/cn/hanyuxin/panel/ui/DashboardScreen.kt`、`ui/SitesScreen.kt`、`ui/DatabaseScreen.kt`
- 辅证文件：`ui/Nav.kt`、`ui/Components.kt`、`ui/Theme.kt`、`ui/HubScreens.kt`、`ui/DockerScreen.kt`、`data/Api.kt`、`data/ApiClient.kt`、`data/Models.kt`、服务端 `internal/modules/dashboard/dashboard.go`、Web 端 `web/src/views/Dashboard.vue`
- 结论摘要：三屏整体符合银行风设计系统，功能可用。主要风险集中在**仪表盘轮询生命周期**（App 切后台不停止，D1 同类残留）与 **DatabaseScreen 绕过通用守卫 apiGuard**（401 不回登录）。图表数据**不会**无限增长（客户端整体替换 + 服务端 120 点窗口，确定）。置信等级：高（全部基于一手代码，行号为当前真实行号）。

---

## 一、DashboardScreen.kt（概览 Tab）

### ① 用途与入口路由
- 仪表盘首页，展示主机信息、CPU/内存/网速、趋势图、磁盘、主机信息卡。
- 无独立 Route：由 `MainScaffold` 底部 Tab 0 直接渲染（`Nav.kt:246` `0 -> DashboardScreen(server)`）；`MainScaffold` 仅在无 overlay 时渲染（`Nav.kt:197`）。谁 push 它：无人 push，是 Tab 常驻屏。

### ② 布局骨架
- 无 Scaffold/顶栏/下拉刷新：根 `Column(fillMaxSize)`（`DashboardScreen.kt:60`）内一个 `LazyColumn`（`DashboardScreen.kt:70`，间距 10dp）。
- 结构顺序：ErrorBanner（L61）→ 英雄卡（L72-111，PanelBrandBrush 渐变 + 3 个 HeroChip）→ CPU/内存 StatCard（L113-128）→ 下载/上传 StatCard（L130-145）→ 三张图表 PanelCard（L147-165）→ 磁盘 StatCard 列表（L167-182，90/80 阈值红/琥珀/绿，L170-174）→ 主机信息 PanelCard（L183-198）。
- 轮询间隔：**3s**（L55 `delay(3000)`；`Api.kt:78` 注释“3s 轮询与 Web 端一致”；`Api.kt:80` GET `/api/dashboard/summary`）。

### ③ 状态与生命周期
- `data` 按 `remember(server.host)`（L49），`err` 普通 remember（L50）。
- 轮询协程：`LaunchedEffect(server.host) { while(true) { apiGuard{...}; delay(3000) } }`（L52-57）。切 Tab / 压栈 overlay 时 DashboardScreen 离开组合 → effect 取消 → 轮询停止（`Nav.kt:245-246` 条件分支、`Nav.kt:173` overlay 覆盖式渲染）。
- **App 切后台/锁屏不停止**：全仓库无 Lifecycle/ON_STOP 监听（仅 `AuthScreens.kt:255` 相机 bindToLifecycle），`MainActivity.kt` 亦无前后台处理 → 后台仍每 3s 请求，直到进程被杀。详见「四、额外核实」。
- 401 → apiGuard → `Session.leave`（`Nav.kt:85,98`）→ `current=null` → MainScaffold 卸载，轮询停止。✅
- 失败重试无退避：网络不可用时每 3s 固定重试（L53-56），OkHttp connect 15s / read 120s（`ApiClient.kt:107-108`），最坏单周期 ≈123s。
- 状态不跨组合保留：切 Tab 返回后 `data` 重新初始化为 null，闪「加载中…」。

### ④ UI / 一致性问题
- 小节标题手写 `Text(..., 13.sp)`（L149、155、161、188），未用共享 `SectionLabel`（`Components.kt` 283-290 区段）。
- 英雄卡硬编码：圆角 20dp（L78）、内边距 18dp（L79）、图标容器 42dp/13dp/白 0.18f（L84）、字号 17sp/11sp（L93、98）——属设计系统内 hero 变体但参数未抽组件。
- `String.format("%.2f", ...)` 用默认 Locale（L106、120），小数点逗号区域会显示「1,23」；共享 `pct()`（`Components.kt:182`）同问题。
- 磁盘 `items(d.disks.size)` 无 key（L168），每 3s 全量重组。
- 未使用 import：`FontFamily`（L37）。

### ⑤ 功能 BUG
1. **首屏加载失败无任何提示**：`ErrorBanner` 仅在已有数据时显示（L61 `err?.let { if (d != null) it else null }`），`d == null` 分支固定渲染「加载中…」+ LoadingView（L62-68）→ 首次请求失败（超时/网络错误）时用户永远看到加载态，无重试按钮。中危。
2. 首次 `history` 少于 2 点时 `LineChart` 直接空白（`Components.kt:100`），图表卡为白板。低。

### ⑥ 重构建议（最小方案）
- 轮询加生命周期门：`LifecycleEventObserver` 在 ON_STOP 置 `paused=true`、ON_START 恢复并在循环顶部 `if (paused) { delay(500); continue }`；或将轮询抽成 `produceState`/repeatOnLifecycle 模式。
- `d == null && err != null` 时渲染 ErrorBanner + 重试按钮替代 LoadingView。
- 磁盘 items 改 `items(d.disks.size, key = { d.disks[it].mount })`。
- `pct`/`String.format` 统一加 `Locale.US`（或 `Locale.ROOT`），改 `Components.kt:169-183` 一处即可。

---

## 二、SitesScreen.kt（网站管理）

### ① 用途与入口路由
- 网站列表 + 启停开关 + 只读详情弹窗（创建/编辑引导去 Web 端）。
- 入口：服务宫格 → `Router.Route.Sites`（`HubScreens.kt:57`），由 `RootApp` 渲染（`Nav.kt:182`），压栈覆盖主界面。

### ② 布局骨架
- 无 Scaffold：`Column(fillMaxSize.padding(16dp))`（L62）；标题行 + 右上角刷新 IconButton（L63-66，**无下拉刷新**）；ErrorBanner（L67）；`when` 三态：LoadingView（L70）/ EmptyView（L71）/ LazyColumn（L72）。
- 无轮询，数据只在进入与手动刷新时加载（L58-60，`reload++` 触发）。

### ③ 状态与生命周期
- `rememberCoroutineScope`（L51）承载 toggle 协程；`sites/err/toggling/detail/reload` 五个 remember（L52-56）。
- 加载：`LaunchedEffect(server.host, reload)`（L58），成功清 err（L59）✅。
- Toggle：`scope.launch { apiGuard{...}?.let { reload++ }; toggling = null }`（L94-99）。apiGuard 已兜 401 → 回登录。⚠️ `toggling = null` 不在 finally 里（L98），协程被取消（离开屏幕）时不会执行，但状态随屏销毁，实际无影响。
- 列表 `items(..., key = { it.id })`（L73）✅。

### ④ UI / 一致性问题
- 列表卡用裸 `Card + RoundedCornerShape(14.dp)`（L74-77），无阴影；与 `PanelCard`（16dp + 2dp shadow，`Components.kt:52-61`）不一致；内边距 14dp（L79）与 PanelCard 相同但未复用组件。
- `CircularProgressIndicator` 用 `height(20.dp).width(20.dp)` 而非 `size(20.dp)`（L88）。
- 未使用 import：`FontFamily`（L38）、`ApiException`（L43）。

### ⑤ 功能 BUG
1. Toggle 成功后 `reload++` 整列表静默刷新，无乐观更新——开关点击到刷新完成前 UI 无即时反馈（依赖 toggling spinner，L87-99）。低（体验）。
2. 详情弹窗持有的 `s` 是进入弹窗时的快照（L55、L77、L110），列表刷新后弹窗数据不更新；弹窗开启期间无法触发刷新，影响有限。低。

### ⑥ 重构建议（最小方案）
- 卡片改 `PanelCard` 或抽 `SiteRow`（复用 `IconBadge + SettingsRow` 模式），shape 统一 16dp。
- toggle 收尾移入 `finally { toggling = null }`。
- 增加下拉刷新（`PullToRefreshBox`）替代右上角刷新按钮。

---

## 三、DatabaseScreen.kt（数据库管理）

### ① 用途与入口路由
- MySQL/PostgreSQL 双引擎：库列表/建库/删库 + 用户列表/创建/删除/授权。
- 入口：服务宫格 → `Router.Route.Databases`（`HubScreens.kt:58`），由 `RootApp` 渲染（`Nav.kt:183`）。

### ② 布局骨架
- 无 Scaffold：`Column(fillMaxSize.padding(16dp))`（L91）；标题 + 刷新（L92-95）；引擎 `FilterChip` 行（L96-100）；ErrorBanner（L102）；未安装空态（L103-106）；ActionChip 行（L107-110）；LazyColumn 库 + 用户两个区段（L111-138）。
- 无轮询、无下拉刷新，手动刷新（L94）。

### ③ 状态与生命周期
- 15 个 remember 状态（L48-62），`busy` 全局互斥（L65）。
- 加载：`LaunchedEffect(server.host, reload, engine)`（L72-88）串行三个请求：dbStatus → dbDatabases → dbUsers（慢，可并行）。
- `act()`（L64-70）**绕过 apiGuard**：`try { block(); reload++ } catch (e: Exception) { err = ... } finally { busy = false }` → `UnauthorizedException` 不会触发 `Session.leave` 回登录（对比 `Nav.kt:98` 契约），会话失效后停留本页反复报错。中危。
- `catch (e: Exception)` 会吞 `CancellationException`（L68，协程取消属于正常流程）——离开屏幕时只是写无效状态，但属反模式。
- **成功路径不清 err**：L73/74/84/86 四处 `?.let` 均未置 `err = null`（对比 SitesScreen L59）→ 一旦出错，错误条即使后续刷新成功也永久驻留。中低危。
- 引擎切换（L98）只清 `databases`，`users/status` 不清 → 旧引擎用户列表短暂残留。

### ④ UI / 一致性问题
- 引擎切换用 `FilterChip`（L96-100），共享 `Segmented` 的注释明确「替代 TabRow / FilterChip」（`Components.kt:286-288`）→ 应换 Segmented。
- `ActionChip` 是跨屏共享组件但定义在 `DockerScreen.kt:405`，未下沉 `Components.kt`（本屏 L108-109、119、131-132 均在用）。
- 列表卡 `RoundedCornerShape(12.dp)`（L116、128）与 PanelCard 16dp、Sites 14dp 三种圆角并存。
- 全限定 `androidx.compose.ui.text.font.FontFamily.Monospace`（L118、130），未走 import。
- `items(dbs)`/`items(users)` 无 key（L115、127）。

### ⑤ 功能 BUG
1. **401 不回登录**：`act()` 未走 apiGuard（L64-70），与全 App 会话守卫契约不一致。中危。
2. **创建用户密码框明文显示**（L166 `OutlinedTextField` 无 `visualTransformation`）。中低危。
3. **对话框取消路径清理不一致**：createDb 的 `onDismissRequest` 清 `newName`（L144）但「取消」按钮不清（L152，M3 AlertDialog 点取消不触发 onDismissRequest）；createUser 的取消/onDismiss 均不清 `newName`（L158、177）→ 上次建库名残留，下次打开「创建用户」预填旧库名，易误建用户。低-中。
4. 授权对话框快捷 chip 只列 `dbs.take(3)`（L191），其余库必须手输名，易输错。低。
5. 授权/删除确认的关闭逻辑写在 `act` 的 block 内（L204、L225）：失败时弹窗保持打开（可手动取消），成功才关闭。低。
6. `busy` 互斥下，删除/授权/创建共用同一状态，正确；但 `act` 内 `reload++` 在 block 之后（L68），失败不刷新 ✅。

### ⑥ 重构建议（最小方案）
- `act` 改为：`scope.launch { try { block(); reload++; err = null } catch (e: CancellationException) { throw e } catch (e: UnauthorizedException) { Session.leave(clearToken = true) } catch (e: Exception) { err = ... } finally { busy = false } }`，或直接复用 apiGuard + 成功回调。
- 密码框加 `visualTransformation = PasswordVisualTransformation()`。
- 三个对话框统一 `onDismissRequest` 与「取消」按钮共用同一个关闭 lambda（内含清 state）。
- 授权 chip 改 `LazyRow` 列出全部库（或上限 10 个 + 手输兜底）。
- LaunchedEffect 三个请求 `launch` 并行（`coroutineScope { }` 包裹）。

---

## 四、额外核实

### 4.1 仪表盘轮询与页面生命周期（D1 类对照）
- **间隔 3s，确定**：`DashboardScreen.kt:55` `delay(3000)`；`Api.kt:78`「3s 轮询与 Web 端一致」；Web 端 `web/src/views/Dashboard.vue:300` `window.setInterval(refresh, 3000)`。实际周期 = 3s + 请求耗时（delay 在请求后）。
- **停止行为矩阵**：
  | 场景 | 是否停止 | 证据 |
  |---|---|---|
  | 切底部 Tab | ✅ 停 | `Nav.kt:245-246` 条件分支销毁 DashboardScreen，LaunchedEffect 取消 |
  | 压栈 overlay（网站/数据库等） | ✅ 停 | `Nav.kt:173` overlay 覆盖渲染，MainScaffold 离开组合 |
  | 401 会话失效 | ✅ 停 | apiGuard → `Session.leave`（`Nav.kt:85,98`）→ MainScaffold 卸载 |
  | **App 切后台 / 锁屏** | ❌ **不停** | 全仓库无 Lifecycle/ON_STOP 监听（唯一命中是相机 `AuthScreens.kt:255`）；`MainActivity.kt` 无前后台处理 |
- **D1 结论**：Web 端问题（3s 轮询无 visibilitychange，`Dashboard.vue:297-302`，全 `web/src` 无 visibilitychange 命中）在 Web 仍然存在；APP 端优于 Web——Tab/页面级离开会停，但**后台运行期间轮询持续**，属 D1 同类残留。影响：电量/流量/服务端负载；不影响正确性（返回前台最多 3s 旧数据）。
- 失败重试无退避 + 无网络时长连接超时 15s（`ApiClient.kt:107`）→ 断网时每周期最多 15s+3s 一次重试。

### 4.2 图表数据是否无限增长 —— 否（确定）
- 客户端：每 3s `data = it` **整体替换** `DashboardSummary`（`DashboardScreen.kt:54`），无 append/累积；`DashboardSummary.history` 为服务端给的定长列表（`Models.kt:67-73`）。
- 服务端（一手代码）：采样间隔 3s、环形缓冲 `historyLen = 600`（≈30 分钟，`internal/modules/dashboard/dashboard.go:25-26`）；采样线程 append 后裁剪到 600（L74-77）；**summary 接口只返回最近 120 点**（L129-132 `if len(h) > 120 { h = h[len(h)-120:] }`）；远程节点路径同样 `Limit(120)`（L218）。→ APP 每次收到 ≤120 个点，内存/绘制恒定。

---

## 五、与共享组件/设计系统不一致清单（汇总）

| # | 问题 | 位置 | 应为 |
|---|---|---|---|
| 1 | 裸 Card 圆角 14dp、无阴影 | SitesScreen.kt:74-77 | PanelCard（16dp+2dp shadow，Components.kt:52-61） |
| 2 | 裸 Card 圆角 12dp | DatabaseScreen.kt:116、128 | 同上（全 App 统一 16dp） |
| 3 | 引擎切换 FilterChip | DatabaseScreen.kt:96-100 | Segmented（Components.kt:286-288，注释明确替代 FilterChip） |
| 4 | ActionChip 定义在业务屏里被 5+ 屏共用 | DockerScreen.kt:405（DatabaseScreen.kt:108-132 等引用） | 下沉 Components.kt |
| 5 | 图表/主机小节标题手写 13sp Text | DashboardScreen.kt:149、155、161、188 | SectionLabel |
| 6 | 全限定 FontFamily.Monospace | DatabaseScreen.kt:118、130 | import 后使用（SitesScreen.kt:38 已 import 未用，反向浪费） |
| 7 | hero 卡硬编码 20dp/18dp/42dp/17sp/11sp/0.18f | DashboardScreen.kt:78-84、93、98 | 抽 HeroCard 组件参数化 |
| 8 | 刷新交互：右上角 IconButton，无下拉刷新 | SitesScreen.kt:65、DatabaseScreen.kt:94 | PullToRefresh（Dashboard 轮询可豁免） |
| 9 | 未使用 import | DashboardScreen.kt:37；SitesScreen.kt:38、43 | 清理 |
| 10 | `String.format` 默认 Locale | DashboardScreen.kt:106、120；Components.kt:182 | `Locale.US/ROOT` 统一 |

---

## 六、待证项 / 下一步
- 服务端 `Sample.time` 采样断点（进程重启后 history 清零）在 APP 上的表现：重启瞬间图表「跳变」，可加 time 间隙检测。属服务端行为，APP 可选兜底。
- `Api.dbUsers` 返回 `List<Any>`（`Api.kt:242-243`）是类型安全缺口（mysql→List&lt;DbUser&gt;，pg→List&lt;String&gt;），建议拆成两个签名函数。
- Web 端 Dashboard.vue 是否还有其它轮询页（Proc.vue 5s auto，`web/src/views/Proc.vue:130`）同属 D1 类，可在后续 web 审查中归并。
