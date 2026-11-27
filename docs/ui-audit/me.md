# 「我的」与设置组 UI 审查报告（key: me）

- 审查对象：`ui/MeScreens.kt`（MeScreen / DevicesDialog / AlertsScreen）、`ui/SettingsScreen.kt`（系统设置=面板设置）；另按任务要求覆盖审计/通知/用户页——**这三页实际位于 `ui/PanelGroupScreens.kt`**（MeScreens.kt 中只有告警页，属任务描述与现状的偏差，已在各节标注）。
- 源码根：`app-android/app/src/main/java/cn/hanyuxin/panel/`；日期 2026-11-27，行号为当前快照真实行号。
- 严重度：P1 功能缺陷（崩溃/数据丢失/功能不可用）＞ P2 交互缺陷 ＞ P3 打磨项。
- 行号基准：MeScreens.kt 530 行、SettingsScreen.kt 214 行、PanelGroupScreens.kt 535 行、ApiClient.kt 182 行、Nav.kt 272 行（关键行经字节级复核）。

---

## 0. 历史问题核查结论（F1 / F2 / F3 / 会话列表与设备管理）

### F1 自更新走外部浏览器 + 模型无 sha256 —— **未修**（P2）

| 子项 | 现状 | 证据 |
|---|---|---|
| apk_url 交浏览器下载、无应用内进度 | 未修 | MeScreens.kt:265-269 更新对话框确认按钮 `onClick = { ctx.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(u.apk_url))) }`（:267）——直接交给系统浏览器/外部下载器，APP 无下载进度、无完成回调；关闭对话框后用户失去追踪入口 |
| UpdateInfo 无 sha256 字段 | 未修 | Models.kt:179-185 `UpdateInfo` 仅 `has_update/current/latest/apk_url/notes` 五字段；AppCfg（Models.kt:176）同样无校验和字段。全库 grep `sha256|sha_256|DownloadManager` 均 0 命中 |

注：Api.kt:185-187 `checkUpdate` 为匿名 GET `/api/app/check-update`（不带 token），服务端能返回什么 APP 就显示什么；文件管理器的流式下载能力已存在（Api.kt:156-181 `downloadFile`，带进度回调），自更新完全可以复用。**建议**：服务端 `apk_sha256` + APP 内下载到 cacheDir + `MessageDigest` 校验后转安装 intent；退一步用 `DownloadManager` 也要监听完成广播提示安装。

### F2 logcat 日志 —— **部分修复**（P2）

现行代码无 `AppClient` 类，网络层为 ApiClient.kt 的 `Http`/`PanelClient`。全库 `android.util.Log` 共 4 处：

| 位置 | 门控 | 内容 | 判定 |
|---|---|---|---|
| ApiClient.kt:118-120（拦截器 REQ） | `if (BuildConfig.DEBUG)`（:118） | method + url + **`token?.take(10)`：Bearer 令牌前 10 字符明文**（:119，字节级确认） | DEBUG 下仍泄漏令牌前缀 —— 未修净 |
| ApiClient.kt:122-124（RESP） | `if (BuildConfig.DEBUG)`（:122） | code + url（:123） | 已修（有门控且不含敏感值） |
| Nav.kt:82 `Session.enter` | **无门控** | `"AZAPP" "enter " + host` | release 也打；只含 host，敏感度低但属无门控日志 |
| Nav.kt:200 服务器卡片点击 | `if (BuildConfig.DEBUG)` | **完整 token 明文**：`"card click token=" + (ServerStore.token(s.host) ?: "null") + " host="`（字节级确认） | DEBUG 下完整令牌进 logcat —— 未修净 |

结论：网络层日志已加 DEBUG 门控（若历史问题是"release 打日志"则该项已修）；但 **DEBUG 构建下 token（前 10 字符与完整值）仍进 logcat**，与"日志不含凭据"目标未达成。建议统一接入 `isLoggable`/BuildConfig.DEBUG 封装的 Logger，并彻底移除 token 打印（打印存在性布尔即可）。

### F3 OkHttp 缓存键含令牌 —— **未修**（P3，风险限内存）

- ApiClient.kt:93：`val key = "${server.host}|${token ?: ""}|${ServerStore.pin(server.host) ?: ""}"` —— 客户端复用 map（`ConcurrentHashMap<String, OkHttpClient>`）的键仍拼入 Bearer token。
- 缓解事实：全 builder 链（ApiClient.kt:104-127）**未配置 OkHttp 磁盘 Cache**（grep `\.cache\(` 0 命中），泄漏面仅进程内存；`Http.invalidate`（ApiClient.kt:88-90）在登出（Api.kt:52-53）、登录（Api.kt:40）、绑定登录（Api.kt:69）、`Session.leave(clearToken=true)`（Nav.kt:85-93，:89 调 invalidate）时清空该 host 全部客户端。
- 结论：键含 token 未改；无磁盘缓存故无落盘泄漏；登出有失效路径。维持低危记录。

### 会话列表 / 设备管理交互

API 层三件齐全：`Api.sessions`（Api.kt:45）、`revokeSession(id)`（Api.kt:46，DELETE /api/auth/sessions/$id）、`revokeOthers`（Api.kt:47，POST /api/auth/sessions/revoke-others）。UI 层问题见 §2 DevicesDialog：加载失败永久转圈（DV-1，P1）、踢出/踢其他设备无确认且失败静默（DV-2，P2）、无 per-item busy（DV-3，P3）。

---

## 1. MeScreen（「我的」Tab）—— ui/MeScreens.kt:87-277

### ① 用途与入口路由
底部第五 Tab「我的」：面板信息头卡、生物识别锁开关、设备管理、系统设置/消息中心/检查更新/扫码入口、切换服务器、退出登录。非 Router 路由，由 MainScaffold 底部 Tab 直接组合：Nav.kt:245-250（`else -> MeScreen(server)`，MainScaffold 定义 Nav.kt:220）。自身 push：`Route.Settings`（:180）、`Route.Alerts`（:184）、`Route.Scanner`（:203）。

### ② 布局骨架
无自身 Scaffold（嵌在 MainScaffold 的 Scaffold 内，bottomBar 为 NavigationBar，Nav.kt:225-243）。`LazyColumn(fillMaxSize, contentPadding 16dp, spacedBy 10dp)`（:116-120）；item 顺序：品牌渐变头卡（PanelBrandBrush 20dp 圆角，:122-146）→「安全与设备」GroupCard（:157-174）→「通用」GroupCard（:176-206）→「服务器」GroupCard（:209-214）→ 退出登录 OutlinedButton（:216-234）→ 版本尾注（:236-244）。无下拉刷新、无轮询（数据仅进页拉一次）。

### ③ 状态与生命周期
`info/bio/showDevices/update/checking/panelName` 全 remember（:90-95）。`LaunchedEffect(server.host)` 串行拉 panelInfo + brandInfo（:97-100，apiGuard 默认 onError={}）。`rememberCoroutineScope`（:89）用于检查更新（:195-200）与退出登录（:220-224）。Tab 切换即销毁重组：每次切回「我的」都重新请求两个接口，无 rememberSaveable 缓存。无监听器/轮询，无泄漏点。

### ④ UI/一致性问题
- 头卡自绘 44dp/13dp 徽标 + 硬编码 `Color.White.copy(0.18f/0.8f)`（:131-142）：未复用 IconBadge（Components.kt:191）；深色渐变上浅色容器确需变体，建议给 IconBadge 加 `onDark` 参数而非裸写。
- 头卡 20dp 圆角与 PanelCard/GroupCard 16dp（Components.kt:54/220）不一致——品牌卡特例，建议抽常量。
- 版本尾注 `TextAlign` 用完整限定名 `androidx.compose.ui.text.style.TextAlign.Center`（:242）而非 import，风格噪音。
- 字号全部裸 sp（16/14/11 等），未走 typography 档（全库通病，见 §8-9）。

### ⑤ 功能 BUG
- ME-1（P2）：头卡信息加载失败零反馈——apiGuard 默认吞错（:98-99），`info` 恒 null 时版本徽标永远显示 "…"（:151），用户分不清"慢"与"失败"，无重试。
- ME-2（P3）：退出登录时 `Api.logout` 失败被静默（:221 apiGuard 默认 onError），仍 toast「已退出登录」（:223）。本地登出本身正确（`Session.leave(clearToken=true)` :222 → 清 token + Http.invalidate，Nav.kt:85-93），但服务端会话未吊销，提示文案失真。
- ME-3（P2，即历史 F1）：更新对话框「去下载」交外部浏览器（:267），见 §0-F1。
- 正确项：检查更新行 chevron/加载态处理符合 SettingsRow 契约（:187-193）；生物识别开关先 `BiometricManager.canAuthenticate` 校验（:104-114）；切换服务器 `Session.leave()` 不清 token 支持免密切回（:212）。

### ⑥ 重构建议（最小方案）
`LaunchedEffect` 加 `err` 状态 + `ErrorBanner`（:371 同款）置头卡下方；退出登录失败改文案「本地已退出（服务器登出失败）」；头卡徽标换 IconBadge 变体。

---

## 2. DevicesDialog（登录设备弹窗）—— ui/MeScreens.kt:282-342

### ① 用途与入口路由
查看/踢出在线会话 + 一键踢出其他设备。入口：MeScreen「登录设备」行（:171）→ `showDevices=true` 条件渲染（:247-249），非路由。

### ② 布局骨架
AlertDialog（:291-341）text 区三态：加载 Row（:297）/ 空态 Text（:298）/ `LazyColumn(280dp 固定高)`（:301）。会话卡自绘 Card 10dp + surfaceVariant（:303-305）。confirmButton=「退出其他设备」（:332-339），dismissButton=「关闭」（:340）。

### ③ 状态与生命周期
`sessions/reload` remember（:284-285）；`LaunchedEffect(server.host, reload)` 拉列表（:287-289）；踢出操作 `scope.launch` 后 `reload++` 触发重拉（:307-310、:334-337）。随弹窗销毁，无泄漏。

### ④ UI/一致性问题
- 自绘 Card 非 PanelCard/SettingsRow 体系（弹窗内可接受，但与 GroupCard 行风格脱节）。
- 280dp 固定高（:301）：小屏 + 键盘弹出可能溢出，建议 `heightIn(max=280.dp)`。
- 「（本机）」为裸 Text（:321），可用 TagChip（Components.kt:363）。

### ⑤ 功能 BUG
- DV-1（P1）：加载失败永久转圈。:288 `apiGuard { Api.sessions(...) }` 未给 onError，非 401 异常（超时/5xx）时 `sessions` 保持 null → 三态判定恒走加载分支（:297），无错误提示、无重试，只能关闭重开。
- DV-2（P2）：单击踢出会话（:306-311）与「退出其他设备」（:332-339）均无确认对话框，且 `apiGuard(onError = {})` 静默吞错（:308、:335）——失败仅靠 reload 后列表不变暗示，无 toast。对比：UsersScreen 删除用户有确认框（PanelGroupScreens.kt:516-533）、本项目危险操作惯例是 Confirm（Nav.kt:44）。踢出所有其他端属破坏性操作。
- DV-3（P3）：per-item 无 busy 态，点击后到刷新完成前无反馈，可连点。
- 正确项：本机行禁点（:306 `enabled = !s.current`）；`key = it.id` 稳定（:302）；UA 截断 50 字符（:324）。

### ⑥ 重构建议
加 `err` 状态 + ErrorBanner（弹窗 text 顶部）；踢出与踢其他设备前走 `Router.Route.Confirm`（Nav.kt:44 既有模式）；操作期间禁用对应行并显示进度。

---

## 3. AlertsScreen（消息中心：告警规则/触发历史）—— ui/MeScreens.kt:344-528

### ① 用途与入口路由
告警规则 CRUD（新建/编辑/删除/启停）+ 触发历史查看。双入口：MeScreen「消息中心」（:184 push `Route.Alerts(server){Router.pop()}`）与运维宫格「告警策略」（HubScreens.kt:71）；Nav.kt:181 渲染。

### ② 布局骨架
无 Scaffold；自绘标题行（titleLarge + 刷新 IconButton + 关闭 TextButton，:366-370）→ ErrorBanner（:371）→ TabRow 双 tab（:372-375）→ tab0 规则（提示行+新建 :377-386，LazyColumn :391-423）/ tab1 事件（LazyColumn :430-446）。无下拉刷新，手动刷新按钮（:368），无轮询。

### ③ 状态与生命周期
`tab/rules/events/err/reload/createOpen/editTarget/delTarget/busyId` remember（:348-356）；`LaunchedEffect(server.host, reload)` **一次同时拉 rules + events**（:358-363，即便只看一个 tab）。规则开关用 busyId 防重入（:411-418）。编辑对话框状态 remember 无 key（:453-458），依赖"关闭即销毁组合"保证重置，当前安全但脆弱。

### ④ UI/一致性问题
- TabRow 而非 Segmented——设计系统 Segmented 的文档注释明确「替代 TabRow / FilterChip」（Components.kt:288）。
- 规则卡行尾三控件并排（编辑/删除/Switch，:406-419），小屏易挤压换行。
- 事件卡无严重度/恢复态着色，全部同款式（:436-444）。
- 头部「关闭」按钮 vs SettingsScreen 的 TopAppBar 返回箭头 vs Audit/Notify/Users 的无返回，三种头部并存（§8-1）。

### ⑤ 功能 BUG
- AL-1（P2）：对话框内校验错误显示在对话框外。:490 `err = "请填写规则名称"` 写入主屏 ErrorBanner（:371 渲染），此时 AlertDialog 仍开着，红条被 scrim 遮挡在对话框后面看不见；取消对话框后 `err` 也不清除（仅成功路径 :499 清空），主屏残留误导性红条。
- AL-2（P2）：触发历史只拉第一页。:361 `Api.alertEvents(client)` 用默认 `page=1,size=50`（Api.kt:185-187），API 支持分页但 UI 无翻页/加载更多，total>50 时老事件不可达（total 仅展示，:434）。
- AL-3（P2）：数字输入静默落默认值——threshold 非法→90.0（:485）、duration 非法→3（:486）、cooldown 非法→30（:487），`toDoubleOrNull()/toIntOrNull() ?: 默认`，无提示也无范围校验（负数可提交）。
- P3：开关失败也执行 reload++（:413-415 无条件），列表由服务端状态兜底回滚——结果正确但多一次请求。
- 正确项：删除规则有确认框（:511-527）；`items(key = it.id)` 两列表均稳定 key（:396、:435）；时间格式化 `take(19).replace('T',' ')`（:443）。

### ⑥ 重构建议
对话框内加 inline 错误 Text（或 dialogErr 独立状态，关闭时清）；事件 tab 加「加载更多」（page 递增调用 Api.kt:185 已有分页）；数字输入 `keyboardType = Number` + 提交前范围校验；TabRow→Segmented。

---

## 4. SettingsScreen（系统设置 / 面板设置页）—— ui/SettingsScreen.kt:49-214

### ① 用途与入口路由
面板名称 / 修改管理员密码 / 开放 API Token（生成/重置/禁用）。入口：MeScreen「系统设置」（MeScreens.kt:179-181 push `Route.Settings`）→ Nav.kt:195 渲染。

### ② 布局骨架
`Scaffold + TopAppBar(返回箭头)`（:85-93）——本批唯一用 TopAppBar 的页。`Column + verticalScroll + padding 16`（:95-98）；三张 PanelCard：面板名称（:104-127）、改密（:130-158）、Token（:161-211）。无下拉刷新/轮询。

### ③ 状态与生命周期
`snackbarHost` 伪 Snackbar state（:53）+ 表单状态（:56-69）；`toast()`（:71）仅写字符串 state。`LaunchedEffect(Unit)` **串行**两个初始请求 brandInfo → mcpTokenStatus（:73-83）。无监听器。

### ④ UI/一致性问题
- 伪 Snackbar：成功/失败消息是滚动列顶部的普通 Text（primary 蓝 12sp，:99-101），非 Scaffold snackbarHost：不自动消失、成功与错误同色。与 MeScreen 的 android Toast（MeScreens.kt:102）、NotifyScreen 的列表内 Text（PanelGroupScreens.kt:275）三种反馈方式并存（§8-2）。
- 假按钮：「重置后立即失效」TextButton 点击只弹提示（:178）——提示文案伪装成可点按钮。
- 密码三输入框无可见性切换、无 keyboardType（:137-141）。
- 引用 PanelGroupScreens.kt:82 的 internal StatusPill（:164）——共享组件放错位置（§8-4）。

### ⑤ 功能 BUG
- ST-1（P1）：保存名称失败会清空输入框。:119-120 `val d = Api.panelNameSet(...)` 失败时 apiGuard 返回 null，`panelName = (d?.name ?: "").trim()` 仍执行 → 用户输入被清成 ""，丢失输入且无「保存失败」差异化提示（错误 toast 由 onError 发出，但输入已丢）。
- ST-2（P2）：重置 Token（:183-195）与禁用 Token（:196-209）均无二次确认——重置立即使所有外部脚本失效，属于本 APP 最高危的误触面之一；项目已有 Confirm 模式（Nav.kt:44、207-218）未复用。
- ST-3（P3）：新密码无客户端 ≥8 位校验（文案承诺 :133，enabled 仅查非空+两次一致 :144）。
- ST-4（P3）：初始两请求串行（:73-83），慢网络下首屏时间翻倍。
- P3：Token 生成成功后自动明文展示（`tokenShown=true`，:190）且常驻屏幕——比 Web 端惯例激进，至少提供生成后默认遮蔽。

### ⑥ 重构建议
:120 改为 `d?.let { panelName = it.name.trim() }`（失败保留输入）；挂真 SnackbarHost（自动消失 + 成功绿/失败红）；重置/禁用前 push Confirm；初始请求改 `coroutineScope { launch{}; launch{} }` 并行。

---

## 5. AuditScreen（审计日志）—— ui/PanelGroupScreens.kt:94-233（任务所指"审计页"实际位置）

### ① 用途与入口路由
操作日志 + 终端命令双 tab，方法/路径/操作人过滤，分页 20/页。入口：运维宫格「审计日志」（HubScreens.kt:76）→ `Route.Audit`（Nav.kt:192）。

### ② 布局骨架
PageScaffold（:124；仅标题，无返回按钮、无刷新按钮，组件定义 PanelGroupScreens.kt:70-79）→ TabRow（:125-128）→ ErrorBanner（:129）→ tab0 过滤两行（:133-156）/ tab1 过滤一行（:158-166）→ loading Box（:168-172）→ LazyColumn（:174-221）→ 分页条（:222-231）。无下拉刷新。

### ③ 状态与生命周期
`items: List<Any>`（:97）+ `total/page/loading/err/fMethod/fPath/fUser`（:96-104）。`load()` 为组合内普通函数内嵌 `scope.launch`（:107-120，:112 auditOps / :115 auditTty）；`LaunchedEffect(tab, page)` 触发（:122）；「查询」按钮手动调 load()（:153、:165）。**关键：LaunchedEffect key 变化只能取消外层协程，scope.launch 出去的网络请求不可取消**——这是 AU-1 崩溃链的根源。

### ④ UI/一致性问题
- `List<Any>` + `as AuditItem`/`as TermLogItem` 强转（:184-185、:208-209）——为省一个 state 牺牲类型安全。
- TabRow+FilterChip 组合与设计系统 Segmented 意图相悖（Components.kt:288 注释）。
- 过滤输入 `textStyle = bodySmall`（:135 等三处）与本库其余 OutlinedTextField 默认样式不一。

### ⑤ 功能 BUG
- AU-1（P1，崩溃风险）：items 类型与 tab 错位 → ClassCastException。链路：tab0「查询」在途（:153）→ 切 tab1（:127 只清 items 不取消在途请求）→ tab1 响应先回写入 TermLogItem 列表 → tab0 旧响应后到覆盖 `items`（:112-115 无序写）→ tab==1 分支渲染 `(it as TermLogItem)`（:208）抛类型转换异常闪退。反向同理。另外「查询」在 page>1 时 `page = 1; load()`（:153）同时触发 LaunchedEffect 重载 + 手动 load，双请求加剧竞态。
- AU-2（P3）：切 tab 只清 items 不置 loading（:126-127、:130-131），LaunchedEffect 下一帧才启动 load → 一帧「暂无记录」空态闪烁。
- P3：fMethod/fPath 切到 tab1 后残留且不可见（tab1 只用 fUser，:115），输入框语义随 tab 静默变化。
- 正确项：分页条有边界守卫（:229 `page > 1`、:231 `page * 20 < total`）；ErrorBanner 错误通道正确（:129）。

### ⑥ 重构建议
`items` 拆为 opsItems/ttyItems 两个 state（强转消失）；`load()` 返回 Job 存 remember 引用，切 tab/查询时 `job?.cancel()`；「查询」只赋 page（把过滤值纳入 LaunchedEffect key）；切 tab 时 `loading = true`。

---

## 6. NotifyScreen（通知与存储）—— ui/PanelGroupScreens.kt:243-376

### ① 用途与入口路由
SMTP / IM Webhook / S3 三卡配置与连通性测试。入口：运维宫格「通知与存储」（HubScreens.kt:77）→ `Route.Notify`（Nav.kt:193）。

### ② 布局骨架
PageScaffold（:265）→ loading 全屏（:266-271）→ LazyColumn 三 PanelCard：SMTP（:277-311）、Webhook（:315-345）、S3（:347-373）；toast 文本常驻列表首项（:275）。无下拉刷新。

### ③ 状态与生命周期
`email/toStr/hook/s3/loading/toast` remember（:244-251）；**局部函数 `fun toast(s)` 与同名属性 `var toast` 重名**（:254-255）——能编译但可读性差；`LaunchedEffect(Unit)` 串行 notifyConfig + s3Config（:256-263）。Switch 直接 `copy` 改 state。

### ④ UI/一致性问题
- toast Text primary 蓝常驻（:275）：成功/失败同色、不消失、滚动即不可见（§8-2）。
- 私有 LabeledField（:380-394）自绘 label 在字段上方，而 SettingsScreen/AlertsScreen 直接 `OutlinedTextField(label=...)`——表单两种写法（§8-7）。
- Webhook「类型」自由文本框，7 种合法值写在 label 里（:322）——应为 chip 行或下拉；文件已 import `ExposedDropdownMenuBox/DropdownMenuItem`（:37-39）却未使用（死 import）。
- 死表达式：LabeledField `singleLine = !isPassword || true`（:387）恒 true。
- 「测试」按钮实为「保存并测试」：emailSave→notifyTest（:302）、webhookSave→notifyTest（:329）、s3Save→s3Test（:361 附近）——用户只想测试也会把当前表单落库，按钮文案未说明。

### ⑤ 功能 BUG
- NO-1（P2）：反馈通道失效——`toast` 永不自动消失且错误/成功同为 primary 蓝（:275；错误写入点 :257、:301、:329、:362 等），「已保存」与「SMTP 密码错误」视觉无差别。
- NO-2（P3）：端口 `toIntOrNull() ?: 465` 静默回退（:289），URL/主机名/收件人无格式校验（:307 收件人 split 后直接提交）。
- P3：notifyConfig 失败时 `loading=false` 后展示全默认空表单（:256-264 无 err 分流），用户在空表单上点「保存」会把默认配置覆盖服务端（emailSave 全字段 PUT，Api.kt:378-388）——**实际是 P2 隐患**：加载失败 + 误点保存 = 覆盖线上配置。

### ⑥ 重构建议
toast 状态带 isError + `LaunchedEffect` 延时清除或全局 SnackbarHost；加载失败时禁用保存/测试按钮（err 非空即禁用）并给重试；类型改 FilterChip 行；删死 import 与死表达式。

---

## 7. UsersScreen（用户管理）—— ui/PanelGroupScreens.kt:399-535

### ① 用途与入口路由
用户列表 + 新建/编辑（角色/重置密码/禁用）/ 删除。入口：运维宫格「用户管理」（HubScreens.kt:78）→ `Route.Users`（Nav.kt:194）。

### ② 布局骨架
PageScaffold（:414）→ 提示行+新建 IconButton（:415-424）→ ErrorBanner(toast)（:425）→ loading Box（:427-429）→ LazyColumn 用户卡（:431-457）→ 新建/编辑 AlertDialog（:458-514）→ 删除确认 AlertDialog（:516-533）。无下拉刷新。

### ③ 状态与生命周期
`users/busyId/toast/createOpen/editTarget/delTarget`（:401-406）；`LaunchedEffect(Unit){load()}`（:412），load() 为 scope.launch 拉列表（:408-410）；增删改成功后 `load()` 刷新。busyId 仅删除流程置位（:523、:528）。

### ④ UI/一致性问题
- StatusPill 状态胶囊（:445）——组件本身定义在本文件（:82-89），未进 Components.kt，与 TagChip 功能重复（§8-4）。
- 用户卡裸 Row+PanelCard，无 SettingsRow/IconBadge（列表页可接受，但与「我的」页设置行风格不一致）。
- 编辑/删除 IconButton 无 per-row busy/禁用。

### ⑤ 功能 BUG
- US-1（P2）：成功消息显示为红色错误条——`ErrorBanner(toast)`（:425）+ `toast = "已保存"/"已创建"`（:504）/"已删除"（:527）；ErrorBanner 固定 DangerRed（Components.kt:140-149），成功与错误语义混在一根红横幅里。
- US-2（P3）：busyId 死状态——置位（:523、:528）后从未绑定任何 `enabled`，删除确认期间按钮可连点（删除对话框确认按钮无 busy 守卫）。
- US-3（P3）：新建用户无客户端校验，用户名/密码为空可直接提交 `Api.userCreate`（:499），报错走 `toast` 显示在对话框外的 ErrorBanner（:425，对话框仍开着看不见——同 AL-1 模式）。
- P3：「禁止修改自身角色/删除自身」仅服务端约束（文案 :419-421），APP 不调 `Api.me`（Api.kt:44）识别当前用户，对自己的卡片也显示删除键，点了只能靠服务端报错。
- 正确项：删除有确认框（:516-533）；编辑时密码留空不改（`password.takeIf { it.isNotBlank() }`，:497）；role/disabled 差量提交（:497）。

### ⑥ 重构建议
toast 带成功/失败标志分流（成功绿色 Text/TagChip，失败 ErrorBanner）；删除确认按钮 `enabled = busyId != u.id`；新建对话框 inline 校验 + 错误显示在对话框内；进入时调 `Api.me` 缓存当前用户名，隐藏自身删除键。

---

## 8. 与共享组件 / 设计系统不一致清单

| # | 不一致 | 证据 | 建议 |
|---|---|---|---|
| 1 | 三种页面头部并存：TopAppBar 返回箭头 / 自绘标题行+关闭 / PageScaffold 裸标题（无返回） | SettingsScreen.kt:85-93；MeScreens.kt:366-370；PanelGroupScreens.kt:70-79 | 全部统一为 PageScaffold 加可选返回（或全 TopAppBar） |
| 2 | 三种反馈机制并存且都偏离组件体系：android Toast / 常驻 Text 伪 Snackbar / ErrorBanner 挪用成功提示 | MeScreens.kt:102、108、112、223；SettingsScreen.kt:99-101；PanelGroupScreens.kt:275、425 | Components.kt 增加 `ToastHost`/`NoticeBanner(success, error)`，全组替换 |
| 3 | TabRow+FilterChip 使用于二选一场景，设计系统 Segmented 注释明言「替代 TabRow / FilterChip」 | MeScreens.kt:372-375、467-474；PanelGroupScreens.kt:125-128；Components.kt:288 | 二/三选项统一 Segmented |
| 4 | StatusPill 定义在业务文件（internal）且与 TagChip 重复实现；SettingsScreen 跨文件引用 | PanelGroupScreens.kt:82-89；SettingsScreen.kt:164；Components.kt:363 | StatusPill 合并入 TagChip（或上移 Components.kt） |
| 5 | 表单字段两种写法：手绘 label 的 LabeledField vs OutlinedTextField 自带 label | PanelGroupScreens.kt:380-394（:387 死表达式）；SettingsScreen.kt:111/137-141；MeScreens.kt:464-478 | 统一一种；LabeledField 上移或废除 |
| 6 | DevicesDialog 会话卡裸 Card 10dp + surfaceVariant，脱离 PanelCard/GroupCard 行体系 | MeScreens.kt:303-305 | 弹窗列表行抽 `SessionRow` 复用 SettingsRow 骨架 |
| 7 | MeScreen 头卡裸写 Color.White/alpha 与 44dp 徽标，未用 IconBadge | MeScreens.kt:131-142 | IconBadge 增加深色底变体参数 |
| 8 | 版本徽标用 HeroChip 正确，但消息中心标题行按钮布局与「我的」分组行不对称（同类入口两种点击面） | MeScreens.kt:151-153 vs 183-185 | 低优先，统一入口交互 |
| 9 | 全库字号裸 sp 无 Typography 档位（Theme.kt 只定义 LightScheme 未定义 Typography） | Theme.kt:20-44；各屏 11.sp/12.sp/13.sp 遍布 | Theme.kt 补 Typography，分批替换 |
| 10 | 告警对话框校验错误显示在对话框外（ErrorBanner 主屏），违反"错误就地显示" | MeScreens.kt:490 vs 371 | 对话框内 inline 错误 |

---

## 9. 待证项与建议下一步

- **服务端契约**：`/api/app/check-update` 是否已在服务端返回 sha256/文件大小（APP 模型未声明不代表服务端没有，`ignoreUnknownKeys=true` 会静默丢弃，ApiClient.kt:87）。查 `docs/API.md` 或面板后端路由即可定论；若服务端已有，F1 的模型侧修复只是加字段。
- **`/api/setting/api-token` GET 返回明文 token**（Api.kt:432-435 `mcpTokenStatus` 直接取 `d["token"]`）：GET 明文回传全量 token 属服务端设计，APP 侧只能遮蔽展示；是否改为"仅生成时一次性返回"需查 docs/API.md。
- **AU-1 崩溃链需真机复现**：竞态窗口小，建议构造慢代理延迟 auditOps 响应验证；代码层证据（:97 强转 + :107 scope.launch 不可取消 + :112/:115 双通道写同一 state）已充分。
- NotifyScreen "空表单覆盖线上配置"（§6-P2）依赖服务端 emailSave 行为（空 host 是否被拒），查面板后端 /api/notify/email 校验逻辑可升级/降级该结论。

## 10. 问题总索引（按严重度）

- P1：AU-1 审计页类型强转崩溃链（PanelGroupScreens.kt:97/184/208/112-115）；DV-1 设备弹窗加载失败永久转圈（MeScreens.kt:288/297）；ST-1 保存面板名称失败清空输入（SettingsScreen.kt:120）。
- P2：AL-1 对话框错误被遮挡且残留（MeScreens.kt:490/371）；AL-2 触发历史无分页（:361/Api.kt:185）；AL-3 数字静默落默认（:485-487）；DV-2 踢出无确认+静默失败（:306-311/332-339）；ST-2 Token 重置/禁用无确认（:183-209）；NO-1/NO-2 反馈失效与空表单覆盖隐患（PanelGroupScreens.kt:275/256-264）；US-1 成功走红色 ErrorBanner（:425/504/527）；ME-1 头卡加载失败零反馈（MeScreens.kt:97-100）；F1 未修（:267/Models.kt:179）；F2 部分未修（ApiClient.kt:119、Nav.kt:200 DEBUG 明文 token，Nav.kt:82 无门控）。
- P3：ME-2 退出登录文案失真（:221-223）；DV-3 无 per-item busy；AU-2 空态闪烁；NO 死 import/死表达式/测试即保存（PanelGroupScreens.kt:37-39/387/302）；ST-3/ST-4/ST-5（:133/:73-83/:178）；US-2/US-3 busyId 死状态与无校验（:523/:499）；F3 未修但限内存（ApiClient.kt:93）。
