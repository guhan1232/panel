# UI 审查报告：panelgroup —— PanelGroupScreens / SettingsScreen / Cron·Me 交叉组件

审查日期：2026-11-27 · 源码基线：`app-android/app/src/main/java/cn/hanyuxin/panel/`（本地工作区快照）
行号均为当前文件真实行号，已逐条经磁盘字节核验。证据等级标注：〔代码〕一手代码/测试级；〔配置〕构建与清单配置；〔推断〕需实机验证。

---

## 0. 结论摘要

- PanelGroupScreens 三页（Audit/Notify/Users）与 SettingsScreen 功能可用，但存在 **2 个高危功能缺陷**：Notify 页加载失败后仍可保存默认配置覆盖服务器真实配置；CronScreen 的 `act()` 绕过 apiGuard 导致 401 不回登录页。
- 顶栏样式存在 **三种并存模式**；targetSdk 35 强制 edge-to-edge 下除 SettingsScreen 外全部 overlay 页无 inset 处理。
- 轮询：四页均无轮询（一次性加载）。分页：Audit 完整；Notify/Users 天然无分页；Cron 日志截断前 20 条、Alerts 事件截断前 50 条且均无翻页 UI。

---

## 1. AuditScreen（审计日志，PanelGroupScreens.kt:93-238）

### ① 用途与入口路由
宫格「运维」页第 7 卡「审计日志」（HubScreens.kt:76）→ `Router.push(Route.Audit)`（HubScreens.kt:97）→ Route 定义 Nav.kt:67 → 装配 Nav.kt:192 `AuditScreen(o.server)`。全库唯一入口，无深链直跳（handleScan 仅产生 Scanner/BindLogin/QrApprove/Login/Confirm，Nav.kt:80-139）。

### ② 布局骨架
- `PageScaffold("审计日志")`（:124）：私有自绘骨架（:69-79）——Column + 顶部 Spacer(4.dp) + titleLarge Bold 标题 + Spacer(10.dp)；**无 Scaffold、无返回控件、无下拉刷新**。
- TabRow 两页签「操作日志 / 终端命令」（:125-128）→ ErrorBanner（:129）→ 筛选行（tab0 双行 :130-154 / tab1 单行 :155-167）→ loading spinner（:168-170）或 LazyColumn（:171-235）。
- 分页：计数行「共 N 条 · 第 X 页」（:176-181）+ 底部「上一页/下一页」按钮（:222-234），页大小 20 硬编码（:112、:115）。无轮询。

### ③ 状态与生命周期
- remember 状态组 :96-104（tab/items/total/page/loading/err/三个筛选器）；`rememberCoroutineScope`（:95）+ `clientFor(server)`（:106）。
- `LaunchedEffect(tab, page) { load() }`（:122）；load() 内 `scope.launch` + `apiGuard`（:107-121）——401 由 apiGuard 统一 Session.leave 回登录 ✓。
- 离开屏幕：LaunchedEffect 取消，rememberCoroutineScope 的在途请求随组合销毁取消，无泄漏 ✓。

### ④ UI/一致性问题
- PageScaffold 无返回控件；同批 overlay 页中 SettingsScreen 有返回箭头（SettingsScreen.kt:90）、AlertsScreen 有关闭按钮（MeScreens.kt:369），本页无任何返回入口，仅靠系统返回手势（Nav.kt:171 BackHandler）。
- ErrorBanner 位于 TabRow **下方**（:129），而 AlertsScreen 位于 TabRow **上方**（MeScreens.kt:371），顺序相反。
- 字号硬编码 10/11/12sp 遍布卡片（:189-218）；计数/分页条自绘文本无共享组件。
- 分页条仅在 `total > 20` 时渲染（:222），loading 时整列表被 spinner 替换（:168-170）→ 翻页时列表闪烁、滚动位置丢失。

### ⑤ 功能 BUG
- **A1〔代码〕筛选器泄漏进翻页/换 tab 请求**：load() 每次读取 fMethod/fPath/fUser 当前值（:112、:115），但 LaunchedEffect 键只有 tab/page（:122）。用户输入新筛选未点「查询」直接翻页（:229/:231）或换 tab（:126/:127）时，请求携带未确认的新筛选 → 列表数据集突变且与「查询」按钮语义不符。
- **A2〔代码〕查询按钮双请求**：`{ page = 1; load() }`（:153、:165）——当 page≠1 时，page=1 触发 LaunchedEffect 重启再调一次 load，手动 load 又调一次 → 同参数并发双请求；快速连点「下一页」（:231）时 page=2、3 两个请求并发（:109），响应完成顺序不定，items/total 可能停留在旧页数据（无请求序号/取消守卫）。
- **A3〔代码〕tab 切换只清 items 不清 total**（:126-127）→ 换 tab 首帧沿用旧 total 与旧分页条状态（loading 置位前的一帧闪烁）。
- 〔低〕ActionChip busy 恒 false（:153、:165）——查询期间芯片无忙态（列表 spinner 有反馈，可接受）。

### ⑥ 重构建议（最小方案）
1. 筛选器纳入 LaunchedEffect 键，删除手动 load（或相反：键不变、查询按钮唯一触发点，翻页时快照筛选值）。
2. load() 增加请求序号守卫：`val req = ++reqId`，响应返回时 `if (req != reqId) return`。
3. 分页条移出 loading 分支（loading 时保留 LazyColumn + 底部 spinner），避免整表替换。

---

## 2. NotifyScreen（通知与存储，PanelGroupScreens.kt:242-392）

### ① 用途与入口路由
宫格「运维」页第 8 卡「通知与存储」（HubScreens.kt:77）→ Route.Notify（Nav.kt:68）→ Nav.kt:193。唯一入口。

### ② 布局骨架
- PageScaffold（:265）同 §1；loading spinner（:266-269，`return@PageScaffold` 提前返回）；LazyColumn 三张 PanelCard：SMTP（:278-310）/ IM Webhook（:313-336）/ S3（:339-369）。
- 无轮询、无下拉刷新、无分页概念（一次性拉全量配置：notifyConfig :256 + s3Config :260，串行）。

### ③ 状态与生命周期
- email/toStr/hook/s3/loading/toast remember（:245-250）；LaunchedEffect(Unit) 加载（:254-263）；保存/测试走 rememberCoroutineScope（:300-367）。
- apiGuard 全覆盖（:255、:303、:307、:329、:333、:362、:366）✓ 401 回登录。

### ④ UI/一致性问题
- 提示体系自成一派：toast 渲染为 LazyColumn 内蓝色 Text（:275），而 Users/Audit 用红色 ErrorBanner、MeScreen 用 Android Toast（MeScreens.kt:102）、SettingsScreen 用蓝色 Text（SettingsScreen.kt:99-101）——**四种风格三种并存于本批页面**。且成功与失败同为蓝色，无法区分（onError 也写 toast，:255）。
- `fun toast(s: String)`（:253）与状态变量同名且从未被调用——死函数（Kotlin 允许函数/变量重名解析，非编译错误）。
- LabeledField 私有表单件（:375-392）：`singleLine = !isPassword || true`（:387）恒为 true，死逻辑；label 超长（类型枚举提示 :322）在小屏 OutlinedTextField 中易截断。
- 死 import：clickable(:5)、size(:15)、CircleShape(:19)、DropdownMenuItem(:27)、ExposedDropdownMenuBox(:28)、ExposedDropdownMenuDefaults(:29)——疑似下拉菜单重构残留。
- 模型混用风格：`email = email.copy(host = ...)`（:287）与 `email.port = ...` 直接改 var 字段（:289）并存（NotifyEmailCfg 字段全 var，Models.kt:385-394）。

### ⑤ 功能 BUG
- **N1〔代码·高〕加载失败后保存会用默认值覆盖服务器配置**：notifyConfig/s3Config 失败仅 toast（:255），`loading=false` 后三张卡照常可编辑，表单值停留在 `NotifyEmailCfg()`/`S3Cfg()` 默认值（Models.kt:385-413：ssl=true、port=465、prefix="backups/" 等）。用户点「保存」（:307、:333、:366）即把空配置写盘，覆盖服务器真实 SMTP/Webhook/S3 配置，全程无拦截、无二次确认。
- **N2〔代码·中〕端口字段不触发重组 + 非法输入静默回落**：`email.port = it.toIntOrNull() ?: 465`（:289）修改 State 持有对象的内部字段，State 引用不变 → 不触发重组。输入 "abc" 时输入框显示 abc（TextField 内部态）但实际 port 已回落 465，保存发送 465；且任意重组（toast 更新等）会把输入框吸回 `port.toString()`，用户输入无征兆丢失。应改 `email = email.copy(port = ...)`。
- 〔低〕「发送测试邮件」（:303）与「测试连通性」（:362）均**先保存再测试**——按钮语义是"测试"，实际副作用是写盘，误导用户在不想保存时把半成品配置存上。
- 〔低〕全部 ActionChip busy=false 硬编码（:300-366）→ 测试/保存可连点，重复发送测试邮件、重复写盘。

### ⑥ 重构建议
1. 加载失败态禁止编辑与保存：ErrorBanner + 「重试」按钮，成功前 Save/测试按钮 enabled=false。
2. port 走 copy()；保存前本地校验（endpoint/host 非空、端口 1-65535）。
3. 测试按钮改用当前表单值临时构造请求或明确标注「保存并测试」。
4. toast 迁移到统一组件（ErrorBanner 错误色 + 成功主色区分）。

---

## 3. UsersScreen（用户管理，PanelGroupScreens.kt:398-535）

### ① 用途与入口路由
宫格「运维」页第 9 卡「用户管理」（HubScreens.kt:78）→ Route.Users（Nav.kt:69）→ Nav.kt:194。唯一入口。

### ② 布局骨架
- PageScaffold（:414）+ 说明行与新建 IconButton（:415-424）+ ErrorBanner（:425）+ LazyColumn 用户卡（:430-453）。
- 对话框：新建/编辑 AlertDialog（:458-513）、删除确认（:516-534）。
- 无轮询、无分页（userList 全量，Api.kt:348）、无刷新按钮/下拉刷新——列表仅在增删改成功后通过 load() 刷新（:506、:528）。

### ③ 状态与生命周期
- users 可空区分首载与空列表（:401、:426-428）；LaunchedEffect(Unit) load（:412）；apiGuard 全覆盖（:410、:495、:526）✓。
- busyId（:402）在删除流程置位/清除（:523、:528）但**任何 UI 都没读它**——死状态。

### ④ UI/一致性问题
- StatusPill 状态胶囊使用 ✓（:445）；对话框 FilterChip 角色选择与 AlertsScreen 同款（:478-480）✓。
- ErrorBanner 复用为成功提示：「已保存/已创建/已删除」（:504、:527）渲染在恒红组件里（Components.kt:121-129），成功显示成红色错误条，语义颠倒。

### ⑤ 功能 BUG
- **U1〔代码·中〕对话框内错误不可见**：创建/编辑提交失败时 onError 写 toast（:495）→ 显示在页面层 ErrorBanner（:425）→ 被模态 AlertDialog 的 scrim 完全遮挡。用户视角是「点保存没反应」，无任何错误反馈；新建无本地校验（:499 直接提交 username/password），空表单提交后同样陷入该死循环。
- **U2〔代码·低〕busyId 死状态**：删除进行中列表行仍可点编辑/删除/新建（:447-448、:423），可重复打开对话框。
- 〔低〕编辑对话框对自身角色无前端拦截——文案宣称「禁止修改自身角色/删除自身」（:419-421）但 UI 未按 username 比对当前账号禁用编辑按钮，依赖服务端约束（服务端行为不在本次范围）。

### ⑥ 重构建议
1. 对话框内嵌错误文本（AlertDialog text 顶部加 ErrorBanner）或改用 Snackbar。
2. 新建前本地校验 username/password 非空（+密码强度提示与文案一致）。
3. busyId 接入列表行 enabled；成功提示与 ErrorBanner 分离（主色 Text 或 Toast）。

---

## 4. SettingsScreen（系统设置，SettingsScreen.kt:50-214）

### ① 用途与入口路由
「我的」Tab → GroupCard「系统设置」行（MeScreens.kt:179-181）`Router.push(Route.Settings)` → Route 定义 Nav.kt:70 → 装配 Nav.kt:195。唯一入口。

### ② 布局骨架
- 全库唯一 M3 `Scaffold + TopAppBar + ArrowBack`（:85-93）：返回箭头 Router.pop（:90）。
- `verticalScroll(rememberScrollState())` Column（:95-97），三卡：面板名称（:104-127）/ 修改密码（:130-158）/ 开放 API Token（:161-211）。
- 无轮询、无下拉刷新；LaunchedEffect(Unit) 串行 brandInfo（:75）+ mcpTokenStatus（:79）。

### ③ 状态与生命周期
- 三组 remember 状态（:56-69）；保存期间 savingName/changingPwd/tokenBusy 禁用按钮 ✓（:114、:144、:183、:197）——本批唯一有完整忙态管理的页面。
- `fun toast(s: String?)`（:71）带空值兜底「操作失败，请重试」。

### ④ UI/一致性问题
- `snackbarHost` 命名误导（:53）：实为普通 `State<String?>`，渲染成蓝色 Text（:99-101），并非 SnackbarHost——错误与成功同色不可区分，同 Notify。
- 三张卡用裸 OutlinedTextField（:111、:137-141），与 NotifyScreen 的 LabeledField（带外置 label）是两套表单风格。
- 〔配置〕manifest `android:usesCleartextTraffic="true"`（AndroidManifest.xml:14）与 Token 卡文案「仅经 HTTPS 调用」（:167）直接矛盾——APP 层允许明文 HTTP，承诺不成立（服务器地址由用户扫码/深链注入，无 scheme 校验证据）。

### ⑤ 功能 BUG
- **S1〔代码·低〕「重置后立即失效」是假按钮**（:178）：点击仅弹说明 toast「重置后客户端需更新 Token」，不执行任何重置；操作语气文案 + 无效点击，误导。
- **S2〔代码·低〕密码 8 位未本地校验**：文案声明「新密码至少 8 位」（:133），enabled 只校验非空+一致（:144）；短密码提交由服务器报错，又走蓝色 toast 不可区分。
- **S3〔代码·低，含待证〕panelNameSet 返回 null 时清空输入框且仍提示已保存**（:119-121）：`Api.panelNameSet` 返回 `BrandInfo?`（Api.kt:403-406），若 request 对 200 空 body 返回 null（取决于 ApiClient.request 实现，未核），`panelName = (d?.name ?: "")` 清空输入框且 toast「已保存」。

### ⑥ 重构建议
1. toast 区分 error/主色；重命名 snackbarHost。
2. 「重置后立即失效」接真实 mcpTokenGenerate 或降级为纯文本说明。
3. 本地校验 newPwd.length >= 8。
4. inset 已由 Scaffold 处理 ✓——本页顶栏可作为其余 overlay 页的统一化模板（见 §8）。

---

## 5. CronScreen（补查·交叉组件，CronScreen.kt:56-207）

**交叉引用组件**：ActionChip（定义于 DockerScreen.kt:405-420，非 Components.kt）、ErrorBanner/LoadingView/EmptyView（Components.kt:121/137/103 ✓）、OkGreen/WarnAmber/IdleGray（Theme.kt ✓）、裸 Card 自绘 14dp（:97）。

### ① 用途与入口路由
宫格「运维」页第 1 卡「计划任务」（HubScreens.kt:70）→ Route.Cron（Nav.kt:62）→ Nav.kt:187。

### ② 布局骨架
- Column padding(16)（:82）+ 标题行带刷新（:83-86）+ ActionChip「新建脚本任务」传真实 busy（:88）+ ErrorBanner（:90）+ when 三态（:92-129）。
- 四个对话框：执行日志（:133-163）/ 日志详情（:165-172）/ 新建（:174-193）/ 删除确认（:196-206）。无轮询、无下拉刷新（手动刷新按钮 :85）。

### ③ 状态与生命周期
- `reload` 计数器驱动 `LaunchedEffect(server.host, reload)`（:78-80）；`act()` 全局 busy 互斥（:70-76）防重复提交 ✓。
- act 内每处重新 `clientFor(server)`（:102、:111、:122、:144、:189、:202），未提取共享 client——与 PanelGroup 三页 `val client = clientFor(server)` 风格不一。

### ④ UI/一致性问题
- 列表用裸 `Card(shape = RoundedCornerShape(14.dp))`（:97-98）而非 PanelCard（16dp + shadow 2dp，Components.kt:42-51）——同屏两种卡片圆角。
- 标题行结构与其他功能页一致 ✓；无 inset 处理（同 §8 专项）。

### ⑤ 功能 BUG
- **C1〔代码·高〕act() 绕过 apiGuard，401 不回登录**：act 直接 `catch (e: Exception)` 写 err（:70-76）。taskToggle/taskRun/taskCreate/taskDelete（:111、:122、:189、:202）内部**无 apiGuard** → UnauthorizedException 被 act 吞成普通错误，Session.leave 不触发，令牌过期后停留僵尸页反复报「操作失败」。对比：同文件 taskLogs/taskLogDetail（:102、:144）内嵌了 apiGuard；PanelGroup 三页全走 apiGuard——同 app 两种行为。
- **C2〔代码·中〕看日志也触发全表刷新**：act 成功后一律 `reload++`（:74）→ 点任务名看日志（:100-103）、点日志行看详情（:142-145）都会重新拉取整个任务列表（:78-80），无谓请求；且日志对话框开着时后台刷列表。
- **C3〔代码·中〕执行日志只有前 20 条**：`Api.taskLogs(clientFor(server), t.id)`（:102）不传分页，Api.kt:274 默认 `page=1, size=20`；对话框无翻页/加载更多 → 更早日志不可达。
- 〔低〕新建对话框 onDismiss 清 nName/nCmd 但不清 nSpec（:176），上次输入的表达式残留。

### ⑥ 重构建议
1. act 统一包 apiGuard（或 act 改收 `suspend () -> Unit` 后在内部先走 apiGuard 再 catch 非鉴权异常）。
2. act 增加 `refresh: Boolean = true` 参数，看日志/详情传 false。
3. 日志对话框加「加载更多」或 size 调大 + 总数提示。
4. 列表卡换 PanelCard。

---

## 6. MeScreens.kt（补查·交叉组件：MeScreen :87-277 / DevicesDialog :282-342 / AlertsScreen :345-529）

**交叉引用组件**：GroupCard/SettingsRow/GroupDivider/SectionLabel/HeroChip/IconBadge/PanelBrandBrush（Components.kt 全量复用 ✓——「我的」页是共享组件使用范本）；AlertsScreen 用 PanelCard/LoadingView/EmptyView/ErrorBanner/TabRow ✓；语义色别名层 SkyBlue/Amber/Violet/Emerald/Slate（:79-84，注释自述「历史命名别名」）。

### ① 用途与入口路由
- MeScreen：底部五 Tab 第 5 页（Nav.kt MainScaffold else 分支），非 overlay。
- AlertsScreen 双入口：宫格「运维」第 2 卡「告警策略」（HubScreens.kt:71）与「我的」消息中心（MeScreens.kt:184）；Route.Alerts 是唯一带 onClose 的功能 Route（Nav.kt:55），两处均传 `{ Router.pop() }`。
- DevicesDialog：MeScreen「登录设备」行打开（MeScreens.kt:171），对话框非路由。

### ② 布局骨架
- MeScreen：LazyColumn（:116-235）品牌渐变头卡（:122-157，PanelBrandBrush）+ GroupCard 分组 + 危险区退出按钮（:217-235）。
- AlertsScreen：Column + 标题行（刷新 :368 + 关闭 :369）+ ErrorBanner（:371）+ TabRow（:372-375）+ 两 Tab 列表。无轮询（服务端 30 秒评估仅为文案 :384，客户端无轮询逻辑）；无下拉刷新（手动刷新 :368）。

### ③ 状态与生命周期
- MeScreen `remember(server.host)` 正确按服务器隔离（:89）；LaunchedEffect(server.host) 并发 panelInfo+brandInfo（:97-100）✓。
- DevicesDialog/AlertsScreen 用 reload 计数器驱动（:287-289、:358-362）；AlertsScreen busyId 正确接入 Switch enabled（:411-418）✓（对比 UsersScreen 的死 busyId）。

### ④ UI/一致性问题
- 色别名层（:79-84）与 PanelGroup 直接用语义色（如 :445 OkGreen）并存——同一设计系统两套命名。
- AlertsScreen「关闭」TextButton（:369）vs Audit/Notify/Users 无返回控件 vs Settings 箭头——三种返回形态。
- AlertsScreen ErrorBanner 在 TabRow 上方（:371）vs Audit 在下方（:129）。

### ⑤ 功能 BUG
- **M1〔代码·中〕触发历史只有前 50 条**：`Api.alertEvents(client)`（:361）不传分页，Api.kt:185 默认 `page=1, size=50`；UI 显示「共 N 条」（:434）但无翻页/加载更多 → 超 50 条的更早事件不可达。
- 〔低〕DevicesDialog 踢出会话/退出其他设备 `apiGuard(onError = {})`（:308、:335）——失败静默，reload++ 照常刷新列表，用户误以为已踢出。
- 〔低〕MeScreen 退出登录：`apiGuard { Api.logout(...) }` 无 onError（:221）→ logout 网络失败（非 401）时仍 Session.leave + toast「已退出登录」（:222-223）；本地清 token 策略下可接受，但无失败提示。
- 〔低〕规则编辑校验错误不可见：`if (f.name.isBlank()) { err = "请填写规则名称" }`（:490）写页面 ErrorBanner（:371），被编辑对话框遮挡——同 U1 模式。

### ⑥ 重构建议
1. 事件历史加「加载更多」（alertEvents 已支持 page/size）。
2. 踢出操作 onError 提示（Toast 复用 MeScreen 既有 toast）。
3. 规则校验错误显示在对话框内。

---

## 7. 专项核查

### 7.1 宫格页与 HubScreens 的跳转关系
| 目标页 | Hub 卡片 | push 点 | Route 定义 | 装配 | 返回方式 |
|---|---|---|---|---|---|
| CronScreen | 运维·计划任务 | HubScreens.kt:70→97 | Nav.kt:62 | Nav.kt:187 | 仅系统返回 |
| AlertsScreen | 运维·告警策略（HubScreens.kt:71）/ 我的·消息中心（MeScreens.kt:184） | HubScreens.kt:97 / MeScreens.kt:184 | Nav.kt:55（唯一带 onClose） | Nav.kt:181 | 页内「关闭」+系统返回 |
| AuditScreen | 运维·审计日志 | HubScreens.kt:76→97 | Nav.kt:67 | Nav.kt:192 | 仅系统返回 |
| NotifyScreen | 运维·通知与存储 | HubScreens.kt:77→97 | Nav.kt:68 | Nav.kt:193 | 仅系统返回 |
| UsersScreen | 运维·用户管理 | HubScreens.kt:78→97 | Nav.kt:69 | Nav.kt:194 | 仅系统返回 |
| SettingsScreen | （无宫格卡）我的·系统设置行 | MeScreens.kt:180 | Nav.kt:70 | Nav.kt:195 | 页内箭头+系统返回 |

- 宫格卡片统一 `Router.push(it.route)`（HubScreens.kt:97，卡片高 96dp、shadow 2dp、16dp 圆角、IconBadge 32dp）。
- Route.Audit/Notify/Users 三卡 tints：BrandBlueDeep/InfoSky/BrandBlue（HubScreens.kt:76-78），与 OpsHub 其他卡同色板 ✓。
- 返回兜底：全局 `BackHandler(enabled = overlay != null) { Router.pop() }`（Nav.kt:171）。
- 无深链/扫码直跳这四页（Nav.kt:80-139 handleScan 只产生认证类 Route）。

### 7.2 各页顶栏样式一致性
三种模式并存：
1. **M3 TopAppBar**（仅 SettingsScreen，SettingsScreen.kt:85-93）：返回箭头、inset 由 Scaffold 处理。
2. **PageScaffold 自绘**（Audit/Notify/Users，PanelGroupScreens.kt:69-79）：Spacer(4)+titleLarge Bold+Spacer(10)，无返回、无刷新、无 inset。
3. **裸 Row/Column 自绘**（Cron :82-86、Alerts MeScreens.kt:364-370、Sites/Database/AppStore/Docker/Terminal/Proc/Nodes/Firewall/Certs 等，均 `titleLarge + Bold`，多数带刷新 IconButton）。
- 共同点：字号字重一致（titleLarge+Bold）。差异点：**返回控件三种形态、inset 处理仅 Settings 一家**。
- **〔推断·高置信，需实机验证〕inset 缺失风险**：build.gradle.kts:25 `targetSdk = 35` → Android 15 (API 35) 强制 edge-to-edge；AndroidManifest.xml 无 `windowOptOutEdgeToEdgeEnforcement`；MainActivity.kt（:24-33）无 enableEdgeToEdge 也无任何 WindowInsets/systemBarsPadding；RootApp（Nav.kt:139-141）仅 background Box。→ API 35 设备上，模式 2/3 的标题会顶入状态栏区域（PageScaffold 顶部仅 4dp Spacer）。Tab 内页（Hub/Me/Dashboard/Files）由 MainScaffold 的 Scaffold padding 保护（Nav.kt:231-247）不受影响。

### 7.3 Notify / Users / Audit 轮询与分页
| 页面 | 轮询 | 分页 | 证据 |
|---|---|---|---|
| AuditScreen | **无**（LaunchedEffect(tab,page) 单发；无定时器） | **完整**：page/size=20 显式传参 + 计数行 + 上/下页按钮 | PanelGroupScreens.kt:112/115/122/176-181/222-234；Api.kt:363/370 |
| NotifyScreen | **无**（LaunchedEffect(Unit) 一次性） | 无分页概念（配置全量读写） | PanelGroupScreens.kt:254-263；Api.kt:376/392 |
| UsersScreen | **无**（LaunchedEffect(Unit) 一次性；仅增删改后 load） | **无**（userList 全量返回，无搜索、无刷新按钮） | PanelGroupScreens.kt:409-412；Api.kt:348 |
| （对照）AlertsScreen | 无 | 事件 size=50 截断无翻页 | MeScreens.kt:358-362；Api.kt:185 |
| （对照）CronScreen 日志 | 无 | size=20 截断无翻页 | CronScreen.kt:102；Api.kt:274 |

评估：审计/用户页无轮询符合浏览型页面预期；Users 页用户量大时有性能与可用性隐患（无搜索无分页）；真正的分页缺口是 Cron 日志（C3）与 Alerts 事件（M1）。

---

## 8. 与共享组件 / 设计系统不一致清单

| # | 不一致 | 证据 |
|---|---|---|
| 1 | **StatusPill 与 TagChip 重复造轮子**：同为 10sp/Medium/6dp 圆角胶囊，仅背景 alpha（0.14 vs 0.10）与 maxLines 不同 | PanelGroupScreens.kt:81-89 vs Components.kt:322-333 |
| 2 | **ActionChip 寄生在 DockerScreen**而非 Components.kt，被 PanelGroup/Cron 等多页跨文件依赖 | DockerScreen.kt:405-420 |
| 3 | **表单两套风格**：Notify 的 LabeledField（外置 label）私有实现 vs Settings 裸 OutlinedTextField | PanelGroupScreens.kt:375-392 vs SettingsScreen.kt:111/137-141 |
| 4 | **卡片两种圆角**：CronScreen 裸 Card 14dp vs PanelCard 16dp+shadow | CronScreen.kt:97 vs Components.kt:42-51 |
| 5 | **提示/反馈四种风格**：ErrorBanner（Audit :129 / Users :425 / Alerts :371 / Cron :90）、蓝色 Text（Notify :275 / Settings :99-101）、Android Toast（MeScreen :102）；且 Users 把成功文案塞进红色 ErrorBanner、Notify 错误与成功同蓝色 | 各处；Components.kt:121-129 |
| 6 | **顶栏三模式 + 返回控件三形态**（详见 §7.2） | SettingsScreen.kt:85-93 / PanelGroupScreens.kt:69-79 / MeScreens.kt:364-370 |
| 7 | **语义色别名层**：SkyBlue/Amber/Violet/Emerald/Slate 与直接用 Theme 语义色并存 | MeScreens.kt:79-84 vs PanelGroupScreens.kt:445 |
| 8 | **硬编码字号遍布**（10/11/12/13sp），设计系统未约束列表内排版层级 | PanelGroupScreens.kt:84/179/190-203/216-217 等 |
| 9 | ErrorBanner 与 TabRow 相对顺序两页相反 | PanelGroupScreens.kt:125-129 vs MeScreens.kt:371-375 |
| 10 | 忙态管理三档：Settings 全量禁用 ✓ / CronScreen act 互斥 ✓ / PanelGroup Notify-Users 测试保存按钮 busy=false 硬编码 | SettingsScreen.kt:114/144/183 vs CronScreen.kt:70-76 vs PanelGroupScreens.kt:300-366 |
| 11 | 死 import：PanelGroupScreens（clickable :5、size :15、CircleShape :19、DropdownMenuItem :27、ExposedDropdownMenuBox :28、ExposedDropdownMenuDefaults :29）；SettingsScreen（AlertDialog :17） | — |
| 12 | 死代码：NotifyScreen fun toast（:253）从未调用；UsersScreen busyId（:402/523/528）只写不读；LabeledField singleLine 恒真（:387） | — |

---

## 9. 严重度汇总

**高**
- H1 NotifyScreen 加载失败仍可保存，默认配置覆盖服务器真实 SMTP/Webhook/S3（PanelGroupScreens.kt:255-263、307、333、366）。
- H2 CronScreen act() 绕过 apiGuard，401 不回登录页（CronScreen.kt:70-76、111、122、189、202）。

**中**
- M1 Alerts 事件历史截断前 50 条无翻页（MeScreens.kt:361；Api.kt:185）。
- M2 Cron 执行日志截断前 20 条无翻页（CronScreen.kt:102；Api.kt:274）。
- M3 UsersScreen 对话框错误被遮挡不可见 + 新建无本地校验（PanelGroupScreens.kt:425、495、499）。
- M4 Audit 筛选器泄漏进翻页/换 tab 请求（PanelGroupScreens.kt:112/115/122）。
- M5 NotifyScreen 端口字段不触发重组、非法输入静默回落 465（PanelGroupScreens.kt:289；Models.kt:388）。
- M6 Cron 看日志/详情触发全表刷新（CronScreen.kt:74、100-103、142-145）。
- M7 Audit 并发请求乱序风险（PanelGroupScreens.kt:109、153/165 双触发）。
- M8 manifest 允许明文流量 vs Token「仅经 HTTPS」承诺（AndroidManifest.xml:14 vs SettingsScreen.kt:167）。
- M9〔推断〕targetSdk 35 edge-to-edge 下非 Scaffold 页标题顶入状态栏（build.gradle.kts:25；MainActivity.kt:24-33；需 API 35 实机验证）。

**低**
- L1 UsersScreen 成功提示渲染成红色 ErrorBanner（:425、504、527）。
- L2 SettingsScreen「重置后立即失效」假按钮（:178）；密码 8 位未本地校验（:133 vs :144）。
- L3 Notify 测试按钮先保存后测试的副作用（:303、:362）；busy=false 硬编码可连点（:300-366）。
- L4 DevicesDialog 踢出失败静默（MeScreens.kt:308、335）。
- L5 Alerts 规则名校验错误对话框不可见（MeScreens.kt:490 vs :371）。
- L6 Audit tab 切换 total 不重置（:126-127）、loading 整表替换列表（:168-170）。
- L7 Cron 新建对话框 nSpec 残留（:176）；PanelGroup 死 import/死代码（§8.11-12）。
- L8 UsersScreen busyId 死状态（:402）；自身角色前端无拦截（:419-421）。

## 10. 待证项
1. M9：需在 Android 15 (API 35) 实机/模拟器确认标题是否顶入状态栏（静态证据：targetSdk 35 + 无 opt-out + 无 insets 处理）。
2. S3：ApiClient.request 对「200 + 空 body」的返回值（决定 panelNameSet null 分支是否可达）——建议读 ApiClient.kt 的 request 实现。
3. U1 深度：M3 AlertDialog 是否确用独立窗口遮挡页面 ErrorBanner——M3 AlertDialog 为模态对话框窗口，结论按组件库行为推断，可一行 demo 验证。
4. UsersScreen「禁止修改自身角色/删除自身」是否仅靠服务端约束——需服务端 API 行为佐证（不在本仓库）。

## 11. 建议的下一步
1. 先修 H1（Notify 保存拦截）与 H2（act 包 apiGuard）——都是小改动高收益。
2. 把 StatusPill/ActionChip/LabeledField 收编进 Components.kt，统一提示组件（错误/成功/Toast 三态）。
3. 用 SettingsScreen 的 Scaffold+TopAppBar 作为 overlay 页顶栏统一模板，一次性解决返回控件与 inset 两个问题。
4. 给 taskLogs/alertEvents 加「加载更多」。
