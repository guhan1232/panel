# UI 审查报告 —— 软件商店 AppStoreScreen（key: appstore）

- 审查对象：`app-android/app/src/main/java/cn/hanyuxin/panel/ui/AppStoreScreen.kt`（396 行，下称"本文件"，行号均为该文件真实行号）
- 交叉引用文件：`data/Api.kt`、`data/Models.kt`、`data/ApiClient.kt`、`ui/Nav.kt`、`ui/Components.kt`、`ui/Theme.kt`、`ui/MeScreens.kt`、`ui/DashboardScreen.kt`、`ui/HubScreens.kt`、`ui/DockerScreen.kt`
- 审查日期：2026-11-27

## 结论摘要（置信度：高，全部结论基于一手代码）

软件商店屏功能骨架完整（模板列表/搜索/安装表单/已装列表/升级/两段式卸载），但**任务进度机制整体缺失**：安装、升级、卸载全部是 fire-and-forget，UI 文案承诺的"可在已安装页查看状态"没有实现支撑。卸载强确认（两段式）**存在但触发条件错误**：任何 `ApiException` 都会进入强制卸载弹窗，而不是仅面板依赖保护错误。安装表单的参数输入**全部明文、无掩码**，模型层缺 secret 标志导致 UI 无从区分密码类参数。

### 三个额外核实项的直接回答

| 核实项 | 结论 | 关键证据 |
|---|---|---|
| 长任务轮询的停止条件 | **本屏不存在任何轮询**，因此谈不上停止条件；全 APP 唯一的轮询循环在概览屏（3s），停止条件仅为离开组合时协程被取消 | 本文件 :229-235/:311-316/:355-368 均为一次性请求；`ui/DashboardScreen.kt:52-57` `while(true) + delay(3000)` |
| 卸载强确认（两段式） | **存在**（一段普通卸载 :347-373 → 二段强制卸载 :375-395），但二段触发条件是"任意 ApiException"而非依赖保护专用错误码，实现与注释意图不符 | 本文件 :359-362 与 :360 注释；`data/ApiClient.kt:30`（bizCode 字段）、:179 |
| 凭据明文展示掩码 | **无掩码**。模板参数模型无 secret 标志，安装弹窗所有参数一律明文 `OutlinedTextField`，无 `PasswordVisualTransformation` | `data/Models.kt:108`；本文件 :211-217 |

---

## ① 用途与入口路由（谁 push 它）

- 用途：应用模板一键安装（含参数表单）+ 已装应用管理（升级/卸载/强卸两段式），见文件头注释 :1。
- 路由：`Router.Route.AppStore(server)`，渲染于 `ui/Nav.kt:184` `is Router.Route.AppStore -> AppStoreScreen(o.server)`。
- 入口共 2 处 push：
  1. `ui/HubScreens.kt:59` ——「服务」宫格 `HubItem("软件商店", "应用安装与管理", Icons.Outlined.Extension, BrandGold, Router.Route.AppStore(server))`；
  2. `ui/DockerScreen.kt:169` —— 容器页 `onClick = { Router.push(Router.Route.AppStore(server)) }`。
- 导航形态：覆盖式 overlay 全屏，本屏无顶栏返回按钮，依赖系统返回（`ui/Nav.kt:171` `BackHandler(enabled = overlay != null) { Router.pop() }`）。与 DockerScreen/SitesScreen 等其它宫格二级页一致，不算缺陷。

## ② 布局骨架

- 无 Scaffold：顶层 `Column(Modifier.fillMaxSize())`（:72）。头部固定区（:73-85）：标题 + 副标题 + 刷新 `IconButton`（:80，`reload++`）+ `Segmented` 两个 Tab「应用模板/已安装」（:83），下方按 tab 整屏切换（:86）。
- **无下拉刷新**，刷新仅靠右上角按钮（:80）；**无任何轮询**。
- 两个 Tab 各自 `LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp))`（:133、:267），无 bottom contentPadding。
- 弹窗 3 个：安装参数弹窗 `InstallDialog`（:204-239，由 :193 挂载）、普通卸载确认（:348-372）、强制卸载确认（:376-394）。

## ③ 状态与生命周期

- 状态全部 `remember + mutableStateOf/mutableIntStateOf`：屏幕级 `tab/reload`（:69-70）；TemplatesTab `templates/err/installing/query`（:110-113）；InstallDialog `name/params/busy/err`（:199-202，name 默认 `tpl.key`，params 默认值预填 `tpl.params.associate { it.key to it.def }` :200）；InstalledTab `apps/err/busyId/forceTarget/strongConfirm`（:249-253）。
- 协程：`rememberCoroutineScope`（:198、:248）承载安装/升级/卸载写请求；两个 Tab 各一个 `LaunchedEffect(server.host, reload)` 一次性拉取（:115-117、:257-259）。tab 切换即销毁重建对应 Tab，离开屏幕组合销毁，无监听器/轮询残留，无泄漏。
- **生命周期缺口**：写操作（安装 :229-235、升级 :311-316、卸载 :355-368/:383-389）全部用裸 `try/catch`，不走 `apiGuard`。`apiGuard`（`ui/Nav.kt:98-107`）约定 401 → `Session.leave(clearToken=true)` 回登录；而本屏 401（`UnauthorizedException`，`data/ApiClient.kt:33`）落到 `catch (e: Exception)` 后只写弹窗 err（:233）或 toast（:314、:364、:388），用户停留在失效会话里继续操作。注意 `ApiException` 与 `UnauthorizedException` 是兄弟类（`data/ApiClient.kt:30` vs :33），`catch (e: ApiException)` 不会吞 401，但兜底的 `catch (e: Exception)` 吞掉后也不做会话处理。
- 加载路径（:116、:258）正确使用了 `apiGuard`——写路径与读路径守卫不一致。

## ④ UI/一致性问题（偏离共享组件/设计系统）

1. **手写卡片复刻 PanelCard 而未复用**：模板卡（:144-149）与已装卡（:275-280）都是 `Card(shape = RoundedCornerShape(16.dp), colors = surface) + Column(padding(14.dp))`，与 `PanelCard`（`ui/Components.kt:54-58`，白卡 16dp 圆角）规格相同但未调用。根因是 `PanelCard` 不支持 `onClick`/`contentPadding`——组件缺口，建议扩展后替换。
2. **颜色别名跨文件耦合**：`kindTint`（:100-106）使用 `SkyBlue/Emerald/Amber/Violet`（:101-104），这些是 `ui/MeScreens.kt:80-84` 定义的 `internal val` 别名（`SkyBlue = InfoSky`、`Emerald = OkGreen`、`Amber = WarnAmber`、`Violet = BrandGold`）；:174 的版本 TagChip 也用 `SkyBlue`，:287 的"工具" TagChip 用 `Slate`（=IdleGray）。别名应下沉到 `ui/Theme.kt`；且 `Violet` 实为品牌金 `BrandGold`，语义名与实际色错位。
3. **硬编码字号/间距**：11/12/13/15.sp 与 4/8/10/11/14.dp 散落（:78、:139-140、:152、:154-157、:181、:209-210、:220、:286、:293 等），未走 Typography/spacing token。与代码库其它屏的写法一致，属全局性技术债，本屏不额外扣分，但 11.dp（:152、:283）这种非栅格间距建议归一。
4. **Spinner 两种写法**：安装弹窗用 `Modifier.height(20.dp).width(20.dp)`（:224），已装行内用 `Modifier.size(20.dp)`（:306）——同一组件两种表达。
5. **卸载按钮触控目标过小**：手写 `Box.size(32.dp).background(error.copy(alpha=0.14f), CircleShape).clickable { ... }`（:326-331）。raw Box 的 clickable 不享受 Material3 最小触控目标补偿（48dp），且 ripple 边界是矩形、视觉是圆形；`Icons.Outlined.Delete` 的 contentDescription 挂在 Icon（:334）而点击语义在 Box，无 `Role.Button`，无障碍读屏体验差。
6. **破坏性递进颠倒**：一段卸载确认按钮 `Text("卸载")` 无警示色（:369），二段"强制卸载"反而 `color = MaterialTheme.colorScheme.error`（:391）。更危险的第一次确认反而视觉最弱。
7. **弹窗内容不可滚动**：`InstallDialog` 的 text 区 `Column(verticalArrangement = Arrangement.spacedBy(8.dp))`（:208）无 `Modifier.verticalScroll`，参数多的模板（每参数一个 OutlinedTextField :211-218）在低屏上会被裁切。
8. LazyColumn 无 bottom contentPadding（:133、:267），列表滚动到底部时最后一行紧贴屏幕底缘。

## ⑤ 功能 BUG（按严重度，行号+证据）

1. **【高】任务进度机制缺失，UI 承诺落空**。安装弹窗写"安装为长任务，可在「已安装」页查看状态"（:220），但：(a) `AppInst` 模型没有任何 status/progress 字段（`data/Models.kt:122-130`，仅 id/name/app_key/kind/tool/version/binary）；(b) 已装列表只渲染 app_key/kind/version 元数据（:289-296）；(c) 安装/升级/卸载均为一次性请求 + toast"任务已启动" + 单次 `onReload()`（:232、:313-315、:358、:366、:386、:389），无周期刷新。任务进行中/失败/进度在 APP 内**无处可见**；列表在任务完成前始终显示旧状态。全 APP 唯一的任务类界面是 CronScreen（定时任务日志，`ui/CronScreen.kt:79`），与应用安装任务无关；运维宫格也无任务进度入口（`ui/HubScreens.kt:66-80`）。
2. **【高】强卸二段式触发条件过宽**。注释声称"面板依赖保护（v0.40.7）：拒绝普通卸载 → 二段式强卸确认"（:360），实现却是 `catch (e: ApiException) { err = e.message; strongConfirm = a }`（:359-362）。`ApiException` 覆盖所有非 2xx（404/429/500，`data/ApiClient.kt:174`）、业务 code != 0（:179）与响应解析失败（:177, bizCode=-1）。后果：一次瞬时 500 或"应用不存在"也会弹出"强制卸载"确认框（:378-379 直接把该错误当弹窗正文），诱导用户执行 `force=true`（:385）。`ApiException` 有 `bizCode` 字段（`data/ApiClient.kt:30`）可供区分，此处未检查。
3. **【中】三条写路径绕过 apiGuard，会话过期不回登录**。安装 :233（401 文案写进弹窗 err）、升级 :314（toast）、卸载 :363-364 与 :387-388（toast），均不触发 `Session.leave`；违背统一守卫语义（`ui/Nav.kt:98` 注释"401 → 退出会话回登录页"）。用户在失效会话中会收到一句"未登录或会话已过期" toast 后继续面对可交互界面。
4. **【中】凭据参数无掩码**。`TplParam` 只有 key/label/def/required（`data/Models.kt:108`），无 secret/密码标志；InstallDialog 对所有参数统一渲染明文 `OutlinedTextField`（:211-218），无 `PasswordVisualTransformation`、无可见性切换图标；且 def 默认值预填显示（:200）。任何密码类模板参数（如数据库密码）在弹窗打开时即明文可见，旁观/截屏/录屏均泄露。
5. **【低】tab 级 err 残留**。依赖保护失败时 `err = e.message` 写入 InstalledTab 状态（:361），顶栏 `ErrorBanner`（:262）在用户取消强卸弹窗后仍持续显示，直到下一次拉取成功才清除（:258）。取消弹窗 ≠ 错误消失，语义混淆。
6. **【低】remove_data 能力未暴露**。`Api.uninstallApp` 支持 `removeData` 参数（`data/Api.kt:99-101`，body 含 `remove_data`），UI 两处调用恒传 `false`（:357、:385），卸载弹窗没有"同时删除应用数据"选项——服务端能力在移动端不可达（是否该暴露属产品决策，记录备查）。
7. **【低】busyId 单槽并发竞态**。`busyId` 是单个 `Long?`（:251）。A 行操作未完成时点 B 行：B 的 spinner 正常出现（:305），但 A 的协程结束时 `busyId = null`（:315/:366/:389）会把 B 行的 spinner 提前清掉，按钮在请求未完成时恢复可点，可能重复提交。操作本身无互斥锁，只靠 UI 灰按钮。
8. **【低】实例名无客户端格式校验**。label 承诺"小写字母数字短横线"（:210），提交前仅 `name.trim().lowercase()`（:231），无正则校验，格式错误只能靠服务端报错往返。必填校验已实现（:226-227）。

## ⑥ 重构建议（最小方案）

1. **补任务进度（最高优先）**：给 `AppInst` 增加 `status` 字段（依赖服务端 `/api/apps` 返回）；InstalledTab 把 `LaunchedEffect(server.host, reload)` 的单次拉取改为循环——存在非终态记录时每 3s 重拉、全部到终态即停止（停止条件显式化：`while (isActive && list.any { it.status in 进行中集合 })`），行内用共享 `StatusDot`/`TagChip` 显示状态。若服务端只有全局任务接口，则复用 `/api/tasks` 轮询并在列表顶部挂"进行中任务"条。
2. **收窄强卸触发**：`catch (e: ApiException)` 内先判断 `e.bizCode` 是否等于面板依赖保护专用码，是才 `strongConfirm = a`，否则走 toast 分支；同时取消强卸弹窗时清 `err`（或错误只进弹窗文案、不写 tab 级 err）。
3. **写操作统一走 apiGuard**：三处 `scope.launch { try/catch }` 换成 `apiGuard(onError = {...})`，401 自动回登录，其余走 toast/err。
4. **凭据掩码**：`TplParam` 加 `secret: Boolean = false`（服务端模板元数据同步补充）；InstallDialog 按 `p.secret` 套 `PasswordVisualTransformation` + 尾部可见性切换 `IconButton`。
5. **组件归一**：`PanelCard` 增加 `onClick`/`contentPadding` 参数，替换 :144-149、:275-280 两处手写卡；颜色别名（SkyBlue/Emerald/Amber/Violet/Slate）下沉 `ui/Theme.kt` 并改名消歧（Violet→BrandGold 直接引用）；卸载按钮改 `IconButton` + 40dp+ 触控目标；一段卸载确认按钮加 error 色；InstallDialog text 区加 `verticalScroll`；spinner 统一 `Modifier.size(20.dp)`。
6. **busyId 改集合**：`busyIds: Set<Long>`（immutable snapshot state），完成时移除自身 id，消除跨行竞态。
