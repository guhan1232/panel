# ui/DockerScreen.kt 审查报告（key: docker）

审查日期：2026-11-27。对象：`app-android/app/src/main/java/cn/hanyuxin/panel/ui/DockerScreen.kt`，交叉验证 `data/Api.kt`、`ui/Nav.kt`、`ui/Components.kt`、`ui/Theme.kt`、`ui/MeScreens.kt` 及各同层屏幕。

## ① 用途与入口路由

- 用途：Docker 管理——引擎概览 + 容器（启停/重启/删除/日志）+ 镜像（列表/拉取/清理悬空）。DockerScreen.kt:1,71。
- 路由：`Route.Docker(server)` 定义于 Nav.kt:60；渲染于 Nav.kt:185（`is Router.Route.Docker -> DockerScreen(o.server)`）。
- 唯一入口：服务宫格 HubScreens.kt:60 `HubItem("Docker", "容器 / 镜像管理", …, Router.Route.Docker(server))`。全仓库 grep `Route.Docker` 仅定义/渲染/宫格三处，无深链入口。
- 引擎未安装时引导卡跳软件商店：DockerScreen.kt:169 `Router.push(Router.Route.AppStore(server))`。
- **任务描述中的「详情 / 备份 / 凭据」三块功能在本屏不存在**（证据见「额外核实」第 2 条与 ⑤），实际功能面为「容器列表 + 日志弹窗 + 镜像管理」。

## ② 布局骨架

- 无 Scaffold、无顶栏返回按钮（依赖覆盖式 Router + 系统返回）；无下拉刷新（全 `ui/` 目录 grep `PullToRefresh|pullRefresh` 零命中）。
- 骨架：手写 Column（DockerScreen.kt:110）→ 顶部区（111-137：标题+副标题 114-125、刷新 IconButton 127、busy 进度条 129-133、ErrorBanner 135）→ 分支：未安装引导卡（142-179）或「StatTile×3（183-187）+ Segmented（190）+ SearchField（192）」→ 容器 LazyColumn（203-212）/ 镜像 LazyColumn（214-252）。
- 轮询：**无**。`LaunchedEffect(server.host, reload, tab)`（100-107）一次性拉取，手动刷新仅 `reload++`（127）。对照：概览屏有 3s 轮询惯例（DashboardScreen.kt:52-55 `while(true){ … delay(3000) }`），本屏未采用。
- 日志查看：AlertDialog（259-264）内 CodeBlock 高 360dp；镜像拉取：AlertDialog（267-289）。

## ③ 状态与生命周期

- 全部 `remember` 本地态（73-84：overview/tab/reload/err/containers/images/busy/query/logs/pullOpen/pullImage/pullOut），无 ViewModel、无 MutableStateFlow。
- `act`（86-92）：busy 互斥（87）+ `rememberCoroutineScope` 启动（89），成功 `reload++`（90）触发 LaunchedEffect 重拉，异常写 `err`（90），finally 复位 busy（90）。作用域随屏幕离开自动取消，无监听器泄漏。
- `viewLogs`（94-97）：apiGuard（定义于 Nav.kt:98）一次性拉日志；不设 busy、无防抖。
- LaunchedEffect key 含 `tab`（100）→ 切 tab 会重拉 overview（冗余请求）；`containers`/`images` 切走不清空（77-78），切回直接渲染旧数据、无 loading 态。
- err 生命周期：成功分支不清 `err`（101-106），对照同库惯例 AppStoreScreen.kt:116 `…?.let { templates = it; err = null }`、FilesScreen.kt:85、SitesScreen.kt:59 均有 `err = null`；且 ErrorBanner 本身无关闭按钮（Components.kt:140-148）→ 出错后横幅驻留，直到下一次错误覆盖。

## ④ UI/一致性问题

1. `StatTile` 自绘（293-310）与共享 `StatCard`（Components.kt:67-90）职责重叠：圆角 14dp（296）偏离 PanelCard 基准 16dp（Components.kt:54-56），数值颜色用语义 tint（306）而 StatCard 用 onSurface，布局（StatusDot+label 在上）也不同。
2. 共享组件 `ActionChip` 定义在本屏文件且为 public（405-418），被 CronScreen.kt:88/122/123、DatabaseScreen.kt:108-132、FirewallCertsScreen.kt:102、PanelGroupScreens.kt:307/333/366 等 10+ 处复用——应迁入 Components.kt。
3. 历史色别名 `SkyBlue`/`Emerald` 定义在 MeScreens.kt:80-85（注释自认"历史命名别名"），本屏 6 处引用（186、349、382、385、396、397）——应直接用 Theme.kt 的 `InfoSky`（:17）/`OkGreen`（:14），别名文件归属错误。
4. 圆角无 token：18dp（146）、11dp（170、222、232）、9dp（382、409）散落，体系基准 16dp（326、375、PanelCard Components.kt:55）。
5. ImageCard 的 "Size" 胶囊用 Emerald=OkGreen（397）——绿色在本主题是"成功"语义，尺寸应为中性色（IdleGray）。
6. 容器状态二值化：仅 running→OkGreen，其余全 IdleGray（323），paused/restarting/created 不分色，338 直接显示原始 `State` 字符串。
7. 无障碍：整卡 clickable 无 role/label（328）；ImageCard 图标 `contentDescription = null`（385）。
8. 复用到位项：Segmented(190)、SearchField(192)、TagChip(338/349/396)、StatusDot(301/332)、EmptyView(209/250)、LoadingView(208/249)、ErrorBanner(135)、CodeBlock(242/262/274) 均来自共享库。

## ⑤ 功能 BUG（按严重度）

- **B1（高 · 危险操作）删除容器无任何确认、直接 force remove**：363-365 `ActionChip("删除", busy, danger = true, …) { onAction { Api.dockerContainerAction(clientFor(server), name, "remove", force = true) } }`；Api.kt:207-210 拼 `?force=1`。全 app 删除惯例均有确认对话框：CronScreen.kt:123→195-197、DatabaseScreen.kt:119/132→213-215（"确认删除"）、PanelGroupScreens.kt:517-520、AppStoreScreen.kt:348-384（两段式强卸确认）；且 Nav.kt:49-50/257-266 已有通用 `Route.Confirm` 确认路由，本屏未用。
- **B2（高 · 功能不可用）日志弹窗不可滚动 + 静默截断**：`CodeBlock`（Components.kt:393-400）是固定 height 的 Box + 静态 Text，无 `verticalScroll`；DockerScreen.kt:262 传 `height = 360.dp`、内容 `content.take(6000)` → 超出 360dp 可视区的日志被裁切且无法滚动查看；无"已截断"提示，弹窗仅"关闭"按钮（263），无刷新/复制。
- **B3（中 · 危险操作）清理悬空镜像无确认**：229-235 直接 `act { pullOut = "清理完成\n" + Api.dockerPrune(…) }`，Api.kt:226-230 服务端 `POST /api/apps/docker/images/prune?force=1` 批量删除，误触即生效。
- **B4（中）错误横幅永久驻留**：101-106 成功不清 err + ErrorBanner 无关闭（见 ③）。
- **B5（低）查日志无防抖/无加载态**：94-97 不走 busy；busy 中"日志"按钮禁用（362）但整卡 clickable（328）仍可触发，可重复并发请求；请求期间无任何 loading 指示。
- **B6（低）切 tab 冗余请求 + 旧数据**：LaunchedEffect key 含 tab（100）每次切换都重拉 overview；77-78 旧列表不清空。
- **B7（低）输出截断上限不一致且静默**：6000（262）/ 3000（274）/ 2500（242、281）字符三处不同，无截断提示；281 处服务端 output 已 `take(2500)` 后，242 处再 `take(2500)` 实为死截断。
- **B8（极低）**：act busy 时静默 return（87）无反馈；`Ports` 解析依赖服务端把字段拍平为逗号分隔字符串（324；Api.kt:203 注释声明大写字段为字符串）——格式脆弱点，非现症 bug。

## ⑥ 重构建议（最小方案）

1. B1/B3：删除/清理改走通用确认 `Router.push(Router.Route.Confirm(...))`（Nav.kt:50）或仿 DatabaseScreen.kt:213 加 AlertDialog，确认文案带容器名/镜像规模。
2. B2：CodeBlock 加 `Modifier.verticalScroll(rememberScrollState())`（改 Components.kt 一处，CronScreen 日志同样受益）；日志弹窗加"刷新/复制"与截断提示（如"tail=200 行，超长已截断"）。
3. B4/B6：LaunchedEffect 拆两个（overview 用 key host+reload；列表用 key host+reload+tab），成功分支 `err = null`，切 tab 置空旧列表。
4. B5：viewLogs 并入 busy 或加局部 loading；328 卡片点击在 busy 时禁用。
5. 一致性：StatTile→StatCard 或抽入 Components.kt；ActionChip 迁 Components.kt；SkyBlue/Emerald 引用改 InfoSky/OkGreen。
6. 「详情」缺位：点击卡片=看日志（328）是唯一深入路径；建议加容器详情页（端口全量/环境变量/挂载/健康状态），日志入口保留在详情页与操作行。

## 额外核实（三项，均完成）

1. **日志轮询/输出上限**：无轮询——`viewLogs`（94-97）一次性 GET；`Api.dockerLogs` 默认 `tail=200` 行（Api.kt:212-213，调用处未覆盖参数），UI 无自动刷新。输出上限三层：服务端 200 行 → UI 端 `take(6000)` 字符（262）→ 拉取/清理输出 `take(2500)`/`take(3000)`（281、242、274）。实际可见量还受 CodeBlock 固定高度不可滚动（B2）进一步压缩——即"有上限，且层层静默截断"。
2. **reveal 凭据展示方式**：Docker 模块无凭据功能——全模块 grep「备份/凭据/credential/reveal/Backup」零命中，dockerLogs 仅返回纯文本。全 app 密码输入均恒掩码、无"眼睛"reveal 切换：AuthScreens.kt:353、PanelGroupScreens.kt:388/474、SettingsScreen.kt:137-141（grep `isPasswordVisible|显示密码` 零命中）；绑定密钥 bindKey 仅经深链/扫码传入，无明文展示路径（Nav.kt:113 注释）。→ 本屏无泄密面，也无 reveal 先例可循。
3. **危险操作确认**：删除容器（363-365）与清理悬空镜像（229-235）均无确认；停止/重启（356-357）无确认（业界常规，可接受）。唯一防线是 busy 互斥（86-92）+ 按钮 `enabled = !busy`（407）。

## 待证项

- 服务端 `/api/apps/docker/containers/<name>/logs` 是否支持 `since`/follow/更大 tail：前端写死 tail=200（Api.kt:212），若服务端支持可做轮询追尾——服务端代码不在本仓库，需另行确认。
- `Ports` 字段服务端序列化格式（324 依赖逗号分隔字符串；Api.kt:203 注释）：若服务端改为原生 JSON 数组，端口胶囊将静默消失，需对照服务端 docker ps 组装逻辑。
