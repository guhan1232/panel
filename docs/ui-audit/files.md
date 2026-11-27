# UI 审查报告 —— 文件与终端（key: files）

- 日期：2026-11-27
- 审查对象：`app-android/app/src/main/java/cn/hanyuxin/panel/ui/FilesScreen.kt`（310 行，含 **EditorScreen（256-299 行，Nav.kt:54/180 路由）**）、`ui/TerminalScreen.kt`（189 行）、`ui/PanelGroupScreens.kt`（535 行，AuditScreen / NotifyScreen / UsersScreen 三屏）
- 证据等级：本文所有行号均来自当前工作树一手代码（PowerShell 逐行编号核对）；设计意图引用 docs/APP.md；历史登记引用 docs/REVIEW-FOLLOWUP.md；提交历史经 `git log` 实测。
- 本文行号约定：无前缀 = 本节所述屏所在文件；`TerminalScreen.kt:` / `Nav.kt:` / `Api.kt:` / `Components.kt:` / `HubScreens.kt:` / `filem.go:` / `APP.md:` / `REVIEW-FOLLOWUP.md:` 为跨文件引用。

---

## 0. 结论摘要

1. **N25 已修**（提交 d023dc9a，2026-11-27，"fix(security): 落地 REVIEW-FOLLOWUP 增量审查修复（N1-N25、N27-N28 共 27 项）"）：输出列表上限 + 免每帧 JSON 解析异常均已落地，但有低概率残余（见 P2-5）。原登记在 REVIEW-FOLLOWUP.md:151（当时标注「转述」未复核），本次为一手读码实测确认。
2. **终端 WS 已随页面销毁关闭**：Router 为覆盖式导航、只渲染栈顶路由（Nav.kt:161 `lastOrNull()`、176-195），离开终端页（pop 或被覆盖）即销毁组合并触发 onDispose 关闭 WS（TerminalScreen.kt:117-120）。
3. **文件编辑器「保存前差异确认」不存在，未实现**。设计文档 APP.md:159 明确要求编辑器「带行号与『保存前差异确认』、仅编辑 <2MB 文本文件」——行号、<2MB 限制、差异确认三项在 EditorScreen（256-299）中均无，保存直接 POST 全文（275-284 → Api.kt:127-129）。文档-代码冲突：文档为设计意图，代码现状缺失。

整体置信：高（全部结论有一手 file:line 证据）。

---

## 1. 问题列表（按严重度）

### P1（数据丢失/破坏、设计核心缺失）

| # | 问题 | 位置 |
|---|---|---|
| 1 | **上传文件名错乱**：客户端先把内容拷入缓存临时文件 `up-<时间戳>-<lastPathSegment>` 再 multipart 上传，multipart 文件名 = 临时文件名；服务端按 multipart 文件名落盘，远端得到 `up-173…-xxx` 而非原文件名。且 GetContent 的 `uri.lastPathSegment` 常非真实文件名（如 `image:42`） | FilesScreen.kt:93-98；Api.kt:132-138（`addFormDataPart("file", file.name, …)`）；服务端 filem.go:336,341（`target := filepath.Join(dir, filepath.Base(fh.Filename))`） |
| 2 | **Editor 无 dirty 拦截**：返回箭头 `onClick = onClose` 直接退出，`dirty`（260）不参与判断，未保存修改静默丢失 | FilesScreen.kt:272,260,293 |
| 3 | **Editor 读失败后永久 Loading**：读取失败时 `content` 保持 null、`err` 置位，UI 只显示 ErrorBanner + 无限 spinner，无重试/错误态分支 | FilesScreen.kt:266-268,286-289 |
| 4 | **设计三项缺失**：保存前差异确认、行号显示、<2MB 文件限制全部未实现（APP.md:159 要求）；`readFile`/`saveFile` 无任何体积防护，任意大文件整读进单个 TextField | APP.md:159；Api.kt:122-125,127-129；FilesScreen.kt:275-284,291-296 |

### P2（功能缺陷/资源泄漏/竞态）

| # | 问题 | 位置 |
|---|---|---|
| 5 | **N25 残余**：PTY 输出以 `{` 开头时仍会走一次 JSON 解析并在失败时构造异常（runCatching 吞掉，频率大降但非零）；输出恰为合法 JSON `{"type":"exit"/"connected"/"idle"}` 时被误判为控制帧——吞输出或误报「已断开」，而状态串一变所有输入按钮被禁用（154/163/181），只能退出重进 | TerminalScreen.kt:93-96,97-103,154,163,181 |
| 6 | **写操作绕过会话守卫**：mkdir/rename/delete/upload/download/save 全部用 `runCatching` 捕获异常只更新 err/toast，不经 `apiGuard` → token 过期（UnauthorizedException）时不触发 `Session.leave` 回登录，与列表读取（85/267 走 apiGuard）行为不一致 | FilesScreen.kt:102-103,116-124,207,226,244,279；对照 Nav.kt:98-106 |
| 7 | **下载流泄漏 + 上传临时文件残留**：`openOutputStream(uri)!!.let { … out.close() }` 在 `downloadFile` 抛异常时不关流（let 非 use）；上传 catch 路径不删缓存 tmp | FilesScreen.kt:116-119,99,102-103 |
| 8 | **AuditScreen 查询双请求竞态**：page>1 时点「查询」执行 `page=1; load()`，page 变化又触发 `LaunchedEffect(tab,page)` 再 load 一次，两协程乱序响应可互相覆盖列表 | PanelGroupScreens.kt:153,165,122,107-121 |
| 9 | **死状态→无加载指示/无防重**：`busy`（74）从未置 true；`downloading`（80,112,124）从未被 UI 读取 → 下载全程无任何指示（134 只看 busy/uploading）；UsersScreen `busyId`（402）set 于 523/528 但从未读取 → 删除无防重复点击 | FilesScreen.kt:74,80,112,124,134；PanelGroupScreens.kt:402,523,528 |
| 10 | **Notify「测试」按钮先静默保存**：发送测试邮件/消息/测试 S3 均先 `emailSave/webhookSave/s3Save` 再 `notifyTest/s3Test`，会把用户未确认的表单改动静默写库 | PanelGroupScreens.kt:300-306,326-333,359-366 |
| 11 | **上传同名覆盖无确认**：uploadFile 直接覆盖远端同名文件，无提示；违反 APP.md:160「删除/覆盖/解压均有确认弹窗」（删除 236-252 有，覆盖无） | FilesScreen.kt:88-106；APP.md:160 |
| 12 | **Editor 保存失败后 dirty 悬挂**：保存失败 err 展示但 `dirty` 保持 true、再次点保存仍可继续（可接受），但保存成功后 `content` 与远端可能又已漂移，无重新校验（轻微） | FilesScreen.kt:279-283 |

### P3（健壮性/打磨）

| # | 问题 | 位置 |
|---|---|---|
| 13 | 终端状态机用中文状态串比较 `status == "已连接（本机）"`（3 处），改文案即碎 | TerminalScreen.kt:154,163,181 |
| 14 | 终端 `history` 无上限增长（显示层 takeLast(4) 兜住，内存仍涨） | TerminalScreen.kt:63,129 |
| 15 | 输出每变化一块即 `LaunchedEffect(output.size)` + `animateScrollToItem`（动画滚动），高频输出时动画互相打断 + 4000 项滚动开销；裁剪后 size 4000→3000 亦触发 | TerminalScreen.kt:146-148,83 |
| 16 | 失败无重连：onFailure/onClosed 只改状态文案，无「重连」按钮，须退出重进 | TerminalScreen.kt:109-114 |
| 17 | 文件操作菜单 AlertDialog 四个 TextButton 横排，窄屏/大字号溢出；MoreVert 图标裸 clickable 无 48dp 触控目标；目录无 mode 外权限操作 | FilesScreen.kt:187-192,168-172 |
| 18 | `LabeledField` `singleLine = !isPassword \|\| true` 恒真死表达式；`fun toast` 与 `var toast` 同名（可读性）；`items: List<Any>` + as 强转；`email.port` 非数字输入即回退 465 的中间态 | PanelGroupScreens.kt:387,250,253,97,184-185,208-209,289 |
| 19 | 未用导入：FilesScreen（DropdownMenu/DropdownMenuItem/FontWeight/ApiException = 33,34,52,56）；PanelGroupScreens（clickable/CircleShape/DropdownMenuItem/ExposedDropdownMenuBox/ExposedDropdownMenuDefaults = 5,19,27,28,29） | FilesScreen.kt:33,34,52,56；PanelGroupScreens.kt:5,19,27,28,29 |
| 20 | WS 关闭用 `close(1000)`（优雅关），网络已死时可能发不出 close 帧；建议补 `cancel()` 兜底 | TerminalScreen.kt:117-120 |

---

## 2. 与共享组件 / 设计系统不一致清单

| # | 偏离 | 证据 |
|---|---|---|
| 1 | 文件列表行 Card 自建：`RoundedCornerShape(10.dp)`、无阴影、surface 平铺，非共享 PanelCard（16dp 圆角 + shadow 2dp + 14dp 内边距）。密集列表可接受更轻的行卡，但形状/阴影语言与系统不符 | FilesScreen.kt:147-154 vs Components.kt:54-62 |
| 2 | 终端输出区自建白底 `surface` 12dp 圆角容器，未走 CodeBlock（深色 0xFF16213A 日志块，「浅色主题里保留终端黑底」）；CodeBlock 定高单 Text 结构确实不适配逐块 LazyColumn，属**组件缺口**（缺「可滚动深色输出区」组件），应下沉到 Components 而非就地造 | TerminalScreen.kt:138-140 vs Components.kt:391-401 |
| 3 | `StatusPill` 与共享 `TagChip` 近乎同构（10sp/Medium/tint + alpha 底胶囊），重复造轮子 | PanelGroupScreens.kt:82-89 vs Components.kt:363-372 |
| 4 | 操作反馈三套并存且语义错位：android Toast（FilesScreen.kt:82、EditorScreen.kt:264）；UsersScreen 用 **ErrorBanner（DangerRed）显示成功提示**「已创建/已保存/已删除」（PanelGroupScreens.kt:425,504,527 vs Components.kt:140-147）；NotifyScreen 用 primary 蓝色 Text 显示错误与成功（275） | 同左 |
| 5 | `ActionChip(busy=…)` 全部硬传 `busy = false`（8 处），防重复点击能力被废置（该组件设计即 enabled=!busy） | PanelGroupScreens.kt:153,165,300,307,326,333,359,366 vs DockerScreen.kt:405-407 |
| 6 | 全屏覆盖页返回交互不一致：EditorScreen/AlertsScreen 有返回箭头（onClose 回调），TerminalScreen 与 PanelGroup 三屏（PageScaffold）无任何页内返回，仅靠系统 BackHandler（Nav.kt:169-170） | FilesScreen.kt:272；TerminalScreen.kt:132-136；PanelGroupScreens.kt:70-79；Nav.kt:169-170 |
| 7 | 硬编码字号 11/12/13/14sp 大量绕过 MaterialTheme.typography（三文件 30+ 处）；ErrorBanner 之外的提示样式就地手写 | FilesScreen.kt:133,162,163-166；TerminalScreen.kt:135,143,156,176,178；PanelGroupScreens.kt:84,177-179,190-194,215-217 等 |
| 8 | Audit 筛选区用裸 OutlinedTextField 组合（135-152），未用共享 SearchField；筛选与 Tab 之间无视觉分隔 | PanelGroupScreens.kt:130-167 |
| 9 | 通知/用户/审计三页无下拉刷新、无轮询（符合静态配置页预期），但 Audit 列表刷新也仅靠手动「查询」 | PanelGroupScreens.kt:122,153 |

---

## 3. 分屏审查

### 3.1 FilesScreen（文件 Tab，FilesScreen.kt:67-253）

**① 用途与入口路由**
- 主框架底部第 4 个 Tab「文件」（Nav.kt:249 `3 -> FilesScreen(server)`），由 MainScaffold 承载（Nav.kt:235-254）。非 Route 压栈页。
- 反向：本屏 188 行 push `Route.Editor`；HubScreens.kt:97 是 Terminal 等其他页的 push 点。

**② 布局骨架**
- 无 Scaffold：单 `Column(fillMaxSize, padding 16)`（128）。顶栏为一行工具条 Row（129-138）：上级目录、路径（mono 13sp, maxLines 2）、busy/uploading 小 spinner、刷新、新建目录、上传。
- 滚动容器：`LazyColumn`（145-176），`items key = it.path`（146）。
- **无下拉刷新**，仅手动刷新按钮（135）；无轮询（无 WS/定时）。
- 弹层：文件操作菜单 AlertDialog（181-196）、mkdir（198-215）、重命名（217-234）、删除（236-252）。

**③ 状态与生命周期**
- remember：path（key server.host）、listing（key path）、err、reload、busy、uploading、downloading、4 个弹窗状态（70-80）。
- 加载：`LaunchedEffect(server.host, path, reload)`（84-86）→ apiGuard + listFiles；path 变化时旧协程被取消，无并发加载风险。
- 上传/下载协程用 `rememberCoroutineScope`（69）：页面销毁即取消——上传中离开页面会中断请求（提示语也不会出现），可接受但值得知晓。
- busy（74）恒 false（死状态）；downloading（80）UI 未读（见 P2-9）。

**④ UI/一致性问题**
- 行卡自建 10dp 圆角（147-149）≠ PanelCard；字号硬编码（133,162,165）。
- 图标 tint 用 secondary/onSurfaceVariant 而非设计系统语义色（156-157）。
- MoreVert 触控目标过小（168-172）；菜单四按钮横排溢出风险（187-192）。
- 路径 Text maxLines=2 无省略号策略，超长路径被硬截（133）。

**⑤ 功能 BUG**
- P1-1 上传文件名错乱（93-98 + Api.kt:137 + filem.go:341）。
- P2-6 写操作绕过 apiGuard（102-124,207,226,244）。
- P2-7 下载流泄漏/上传 tmp 残留（116-119,99,102-103）。
- P2-9 busy/downloading 死状态（74,80,134）。
- P2-11 同名覆盖无确认（88-106 vs APP.md:160）。
- 上传中离开页面：scope 取消导致上传中断且无提示（69,91-105）。

**⑥ 重构建议（最小方案）**
- 上传：`GetContent` 后用 `ContentResolver.query` 取 `OpenableColumns.DISPLAY_NAME` 命名 multipart（改 Api.uploadFile 增加 filename 参数），或直接以 `File(name)` 写缓存保原名。
- 列表行：抽 `FileRow` 复用 PanelCard 视觉语言（或加轻量 `ListRowCard` 进 Components）。
- 写操作统一走 apiGuard；下载改 `.use { }`；上传 catch 里删 tmp。
- 加「同名覆盖确认」对话框；busy/downloading 二选一落地到 134 行指示器。

### 3.2 EditorScreen（文本编辑，FilesScreen.kt:256-299；路由 Nav.kt:54,180）

**① 用途与入口路由**
- 由文件操作菜单「编辑」push：`Router.push(Route.Editor(server, e.path) { Router.pop() })`（188）。仅此一处入口。
- Route.Editor 携带 `onClose` 回调（Nav.kt:54），渲染于 Nav.kt:180。

**② 布局骨架**
- 无 Scaffold：`Column(padding 16, spacedBy 8)`（270）。顶行（271-285）：返回箭头、路径 mono 12sp、saving spinner 或保存按钮。正文为全屏 `OutlinedTextField`（291-296）。
- 无行号、无差异视图、无键盘工具条。

**③ 状态与生命周期**
- content/dirty（key path）、saving、err（259-262）；`LaunchedEffect(path)` 读文件走 apiGuard（266-268）。
- 保存协程在 rememberCoroutineScope，页面销毁即取消（278-283）——保存中快速返回可能中断写入（无守卫）。
- dirty 由 onValueChange 置位（293），保存成功复位（280）。

**④ UI/一致性问题**
- 保存按钮文案 `保存*/保存` 用文本星号表达脏状态（284），无颜色语义；与全应用 toast 反馈不一致（用 Toast 而非统一反馈组件）。
- 编辑区 textStyle 手动 copy bodySmall+mono+18sp 行高（295），未沉淀为共享编辑器样式。

**⑤ 功能 BUG**
- **P1-2 返回无 dirty 拦截**（272）：误触返回即丢改动。
- **P1-3 读失败永久 Loading**（286-289）。
- **P1-4/P2-12 设计缺失**：无差异确认/行号/<2MB 防护（APP.md:159）；大文件整读整存。
- **P2-6** 保存 `runCatching` 不走 apiGuard（279）→ 401 不回登录。
- 保存期间可继续编辑并再次点保存（275-284 无 saving 禁用），两协程可乱序。

**⑥ 重构建议（最小方案）**
- 返回前：dirty 时弹「放弃修改？」确认（复用 Route.Confirm，Nav.kt:50）。
- 读文件后校验 `FileEntry.size`（列表已有 size）> 2MB 直接拒绝并提示，满足 APP.md:159。
- 保存前：若实现差异确认成本高，先做「保存确认弹窗（显示字数/行数变化统计）」过渡；后续以文本 diff 库出差异页。
- saving 置位期间禁用保存/返回（BackHandler + enabled）。
- 失败态：c==null && err!=null 时显示 ErrorBanner + 重试按钮替代 LoadingView。

### 3.3 TerminalScreen（终端，TerminalScreen.kt:58-189）

**① 用途与入口路由**
- 服务宫格「终端」HubItem push `Route.Terminal`（HubScreens.kt:61；push 点 HubScreens.kt:97）；渲染于 Nav.kt:186。
- Route.Terminal 无 onClose 参数（Nav.kt:61）——与 Editor/Alerts 的回调式关闭不一致。

**② 布局骨架**
- 无 Scaffold：`Column(padding 16)`（132）。标题行（133-136）：标题 + 状态串。
- 输出区：白底 surface 12dp 圆角 Column 内 LazyColumn（138-145），块粒度渲染。
- 底部：历史命令行（151-159，takeLast(4)）、Ctrl+C 按钮 + 单行输入 + 执行（161-187）。
- 无下拉刷新、无轮询——数据由 WS 推送。

**③ 状态与生命周期**
- output（60，mutableStateListOf）、status（61）、input（62）、history（63）、ws（64）；`DisposableEffect(server.host)`（67-121）持有 WS。
- 连接：Bearer token（ServerStore）+ Cookie wm_entrance（68-73）；client 由缓存池 clientFor newBuilder 派生（74-78；缓存见 ApiClient.kt:92-94），ping 30s、读超时 0。
- **销毁即关 WS**：onDispose `closed=true; socket.close(1000,"bye")`（117-120）。Router 只渲染栈顶（Nav.kt:161,176-195），pop/覆盖都触发销毁 → **历史问题「WS 是否随页面销毁关闭」：已关闭**。残余：close 是优雅关，网络已死时建议补 cancel() 兜底（P3-20）。
- WS 回调在 OkHttp 线程写 snapshot state（82,88,100,110,113）——SnapshotStateList/state 线程安全，合法。

**④ UI/一致性问题**
- 输出区未用 CodeBlock 深色风格（Components.kt:391-401 注释明言终端应黑底）；属组件缺口（见一致清单 #2）。
- 状态机用中文串比较（154,163,181）；字号硬编码；输入无 IME action 绑定「执行」（172-179）；终端标题旁无返回箭头（132-136）。
- history 快捷按钮 `take(16)` 截断无省略提示（156）。

**⑤ 功能 BUG**
- P2-5 JSON 控制帧误判残余 + 误报断开后输入全禁（93-103,154,163,181）。
- P3-13/14/15/16 状态串、history 无上限、滚动动画、无重连（63,129,146-148,109-114）。
- `send()` 在 ws 已断（close 后对象仍在）时静默失败（124 `?: return`），历史命令仍入列（129）——命令看似发出实际未发送，无反馈。

**⑥ 重构建议（最小方案）**
- 状态枚举化（sealed/enum + 派生 enabled），串仅用于显示。
- 控制帧判定改为服务端加显式前缀（如 `\u0000{json}`）或 header 帧类型；短期可要求 JSON 帧带 `"t":"ctl"` 字段再判定。
- 滚动改 `scrollToItem`（非 animate）或按 100ms 节流；history 上限 50。
- 输出区抽 `TerminalOutputView`（深底）进 Components；失败态加「重连」按钮重建 DisposableEffect 内逻辑。

### 3.4 PanelGroupScreens（审计日志 / 通知与存储 / 用户管理，PanelGroupScreens.kt:94-535）

**① 用途与入口路由**
- 三页均由运维宫格 push：HubScreens.kt:76（审计 Route.Audit）、77（通知 Route.Notify）、78（用户 Route.Users）；push 点 HubScreens.kt:97；渲染于 Nav.kt:192-194。

**② 布局骨架**
- 共用私有 `PageScaffold`（70-79）：无 Scaffold、无顶栏返回、标题 titleLarge；内容 LazyColumn（171/270/430），contentPadding 16/8、间隔 10。
- Audit：TabRow 双页签（125-128）+ 筛选行（130-167）+ 分页行（222-234）；**无下拉刷新**，加载靠 LaunchedEffect(tab,page) 与手动查询。
- Notify：无轮询，进页一次性拉取（254-263）；S3/SMTP/Webhook 三卡。
- Users：进页一次拉取（412）；无下拉刷新。

**③ 状态与生命周期**
- Audit：tab/items(List<Any>)/total/page/loading/err/3 筛选（96-104）；load()（107-121）+ `LaunchedEffect(tab, page)`（122）。查询按钮在 page>1 时触发双请求竞态（P2-8）。
- Notify：email/hook/s3 数据类状态 + `fun toast` 与 `var toast` 同名（250,253）；LaunchedEffect(Unit) 一次加载。
- Users：users/busyId(死)/toast/dialog 状态（401-406）。
- 弹窗内 remember（460-463）随对话框组合销毁重建，行为正确但依赖 `createOpen||editTarget` 组合条件（458）——新建按钮与编辑按钮同时置位时以 editTarget 优先（可复现：先编辑 A，再点右上「+」，弹窗仍是 A 的编辑态，createOpen 被吞）——低概率交互 BUG（P3）。

**④ UI/一致性问题**
- StatusPill 重复 TagChip（82-89）；UsersScreen 用 ErrorBanner 显成功提示（425,504,527）；NotifyScreen 错误也走蓝色 Text（275）；ActionChip busy 恒 false（8 处）。
- LabeledField 单行表达式死代码（387）；密码字段 isPassword=true 已核实（296,350，输出层打码系 DLP 所致，`[regex]::Match` 实测 value=true）。
- 筛选区裸字段组合、无 SearchField；TabRow 通栏与 16dp 内容区不对齐（125-128 vs 132）。

**⑤ 功能 BUG**
- P2-8 双请求竞态（153,165,122）；P2-9 busyId 死状态（402,523,528）；P2-10 测试先保存（300-306,326-333,359-366）；P3-18 死表达式/同名/List\<Any\>/port 中间态（387,250,253,97,289）；弹窗互吞（458,423,447）。
- Audit `total==20` 时不显示分页条（222 `total>20`）——语义正确（单页）；但「共 N 条 · 第 X 页」与分页按钮分离在两端（176-181 vs 222-234），滚动后脱节（打磨项）。

**⑥ 重构建议（最小方案）**
- 查询按钮改「仅当 page>1 时 page=1，否则直接 load()」：`if (page == 1) load() else page = 1`，消除双请求。
- UsersScreen 成功提示改 Toast 或统一 FeedbackBar；busyId 落地为删除中禁用行内按钮。
- Notify 测试按钮去掉前置 save（服务端 notifyTest 用已保存配置）或文案改「保存并发送测试」。
- StatusPill 删除、改 TagChip；LabeledField 死表达式清理；弹窗打开时互斥（置位一个前清另一个）。

---

## 4. 历史问题核实（专答）

| 项 | 状态 | 证据 |
|---|---|---|
| **N25 终端输出无上限 + 每帧 JSON 解析构造异常** | **已修**（本次实测，推翻 REVIEW-FOLLOWUP.md:216 的「待复核」标注） | ① 上限：TerminalScreen.kt:80-84 `output.add(s); if (output.size > 4000) output.removeRange(0, 1000)`（注释标注 N25）。② 免异常：90-96 仅 `text.startsWith("{")` 才尝试解析，否则 t=null 直走输出分支（103）。行号对照：原报告 60,87-90,97 → 现 60（output 声明未变）、81-84（appendOut）、93-96（解析守卫）。修复提交 d023dc9a（2026-11-27，git log 实测）。**残余**：{ 开头的非 JSON 输出仍构造一次解析异常（runCatching 吞掉，93-96）；输出恰为 `{"type":"exit"}` 等合法 JSON 时被误判控制帧（97-103），可吞输出/误报断开（见 P2-5） |
| **终端 WS 是否随页面销毁关闭** | **已关闭** | Router 栈只渲染栈顶：Nav.kt:161 `lastOrNull()`、176-195 单 when 分支；离开终端页（系统返回 Nav.kt:169-170 pop，或被新页面覆盖）→ TerminalScreen 离开组合 → `DisposableEffect(server.host)` onDispose 执行 `closed=true; socket.close(1000,"bye")`（TerminalScreen.kt:117-120）。对照 N19（Web 端 Nodes.vue 未关）——Android 端无此问题。残余仅 close/cancel 兜底（P3-20） |
| **文件编辑器保存前差异确认** | **不存在 / 未实现** | EditorScreen 全函数 256-299：保存按钮 275-284 直接 `Api.saveFile`（Api.kt:127-129 POST 全文），无差异计算、无确认弹窗；同时 APP.md:159 要求的行号、<2MB 限制也未实现。文档（意图）与代码（现状）冲突，以代码为准：**缺失** |

---

## 5. 待证项与建议下一步

- **待证 1**：上传文件名在 Web 端是否同样错乱（Web 走 `/api/files/upload` 同一 handler，filem.go:341）。查 web/src 文件上传模块的 multipart 命名即可确认影响面。
- **待证 2**：服务端 `/api/files/read` 是否已有体积上限（本轮只确认客户端无防护）。查 filem.go read handler 的 size 分支。
- **待证 3**：EditorScreen 保存中退出导致的中断是否会造成半写文件（取决于服务端 save 是否原子）。查 filem.go save 实现是否 temp+rename。
- **下一步**：优先级排序建议 ① P1-1 上传文件名（一行修复级）→ ② P1-2/3/4 编辑器三件套 → ③ P2-6 apiGuard 统一 → ④ P2-8/9/10。
