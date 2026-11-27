# UI/逻辑审查报告 —— auth（登录/扫码/授权链路）

审查范围：`ui/AuthScreens.kt`、`ui/BindLoginScreen.kt`、`ui/HubScreens.kt`，并核对 `ui/Nav.kt`、`MainActivity.kt`、`data/Models.kt`、`data/ServerStore.kt`、`AndroidManifest.xml`。
审查日期：2026-11-27。行号均为当前工作区真实行号。

## 结论摘要

- **N22（扫码页相机泄漏）：已修。** `ScannerScreen` 现在用 `cameraProviderRef` 记录已绑定的 `ProcessCameraProvider`，`onDispose` 先关分析线程池、再 `unbindAll()` 解绑相机（AuthScreens.kt:213-218）。相机仍绑定在 `LocalLifecycleOwner`（Activity 级，AuthScreens.kt:201、:255），但离开组合即解绑，泄漏已消除。残留两处小瑕疵见问题 L4/L5。
- **N21（深链 hanyuxin://bind 无确认进 BindLogin）：已修。** 深链入口 `MainActivity.handleDeepLink`（MainActivity.kt:61-64）→ `handleScan(qr)`（MainActivity.kt:64、Nav.kt:110），与扫码**完全同构**；`bindKey` 非空且（host 未知或 bindKey 与已存不一致）时先 push `Route.Confirm` 确认框再进 BindLogin（Nav.kt:115-131；ConfirmDialog 渲染 Nav.kt:176、实现 Nav.kt:260-273）。**"AuthScreens 侧入口"核实结果：AuthScreens/BindLoginScreen 自身不解析深链**，BindLoginScreen 只被动接收 `Route.BindLogin` 参数（Nav.kt:178、BindLoginScreen.kt:38）；确认逻辑全部在 MainActivity/Nav 侧，这是合理的集中式入口。
- 新发现问题按严重度列于下节；最值得修的是 handleScan 的无条件双重 pop（深链场景会误关用户当前页面）与 LoginScreen 自动授权失败被静默吞掉。

## 问题清单（按严重度）

### 中危

- **M1 handleScan 无条件双重 pop，深链场景误关用户当前覆盖层。** `Router.pop()` 是 `dropLast(1)`（Nav.kt:76）。bind 确认分支 onOk 里连续两次 pop（Nav.kt:125-126，注释写"关闭扫码页（若在栈上）"但代码不判断）；bind 已知分支同样无条件 pop（Nav.kt:135）；QrApprove 的 `onDone = { Router.pop(); Router.pop() }`（Nav.kt:141）；login 分支 pop（Nav.kt:145）。深链唤起时栈上没有扫码页：栈 [Terminal] → 深链 → push Confirm → onOk pop 后 [Terminal]，再 pop 后 []，用户正在用的 Terminal 被误关。建议：pop 前判断栈顶是否 Scanner，或改用"pop 到 Scanner 之下"的语义。
- **M2 LoginScreen 自动授权失败静默吞掉且提示误导。** 登录成功带 qrKey 时 `runCatching { Api.qrConfirm }` / `runCatching { Api.qrApprove }`（AuthScreens.kt:378-379），无论成败都显示"已确认，浏览器将自动登录"（AuthScreens.kt:380）——二维码过期/网络失败时浏览器实际未登录，用户被误导。建议失败时改提示并允许仅登录不授权。

### 低危

- **L1 ScannerScreen 在分析线程写 Compose 状态。** `analysis.setAnalyzer` 回调里读写 `result`（AuthScreens.kt:245-249）：`result == null` 读与 `result = qr` 写均发生在 zxing 分析线程，仅 `onQr` 切回主线程（:249）。snapshot 读写线程安全故可工作，但属反模式；建议改用 `MutableStateFlow` 或普通 var + 主线程聚合。
- **L2 ScannerScreen onDispose 先 shutdown 后 unbindAll。** AuthScreens.kt:216-217：线程池 shutdown 到相机解绑之间，CameraX 可能仍向已 shutdown 的 executor 投递分析任务（RejectedExecutionException 日志噪音）。建议调换顺序：先 `unbindAll()` 再 `shutdown()`。
- **L3 `setTargetResolution` 已废弃。** AuthScreens.kt:240 使用 CameraX 1.3+ 起废弃的 API，建议迁移 `ResolutionSelector`（仅编译告警，无功能影响）。
- **L4 相机绑定期（provider 未就绪）离开页面时 unbindAll 落空。** `cameraProviderRef` 在 provider future 完成后才赋值（AuthScreens.kt:229）；若用户在几毫秒窗口内退出，onDispose 时 `cameraProviderRef.value` 仍为 null，且 LaunchedEffect 已取消、`bindToLifecycle` 不会执行（AuthScreens.kt:255），实际无泄漏——但依赖"取消发生在 bind 前"的时序，建议加 `invokeOnCancellation` 或在 bind 前检查协程活跃。
- **L5 BindLoginScreen 协程三层包装冗余。** `runBind()` 是挂起函数但内部又 `scope.launch`（BindLoginScreen.kt:44-45），`LaunchedEffect(Unit) { runBind() }`（:61）与重试 `scope.launch { runBind() }`（:79）各再包一层。取消语义依赖 rememberCoroutineScope（可用），但结构应收敛为：runBind 改普通挂起函数，调用点各包一层。
- **L6 BindLoginScreen 错误态两按钮无间距。** 重试/取消两个 Button 相邻且 Column 无 spacedBy（BindLoginScreen.kt:79-80），视觉贴死。
- **L7 AddServerScreen 校验过弱。** 仅校验 http(s):// 前缀（AuthScreens.kt:179-181）与入口码非空（:183），未校验 host 形态；`http://` 明文 + Manifest `usesCleartextTraffic="true"`（AndroidManifest.xml:15）允许明文传输登录凭据（自建面板场景可理解，建议至少给警告）。
- **L8 bind 码缺 key 时静默降级为登录流程。** `QrData.parse` 对 `hanyuxin://bind?` 无 key 参数时 `bindKey = ""`（Models.kt:344），handleScan 走普通 login 分支（Nav.kt:143-146）：只 upsert 服务器并要求账密登录，不报"绑定码无效"。建议 bind 前缀但缺 key 时明确报错。

### 信息级 / 建议

- **I1 login 深链可静默落库。** `hanyuxin://login?host=X&entrance=Y`（无 token）直接 `ServerStore.upsert` + push Login（Nav.kt:143-146）：任意网页可静默向服务器列表添加条目并弹出登录框（钓鱼面，需用户手输账密才有实害）。bind 路径已有 N21 确认，login 路径无确认，可考虑同样加轻确认或提示"来自网页的链接"。
- **I2 QrApprove 直接用 android.widget.Toast**（AuthScreens.kt:438），项目无统一 Toast 封装，风格与其他页的 ErrorBanner/状态文案不统一。
- **I3 扫码页无取景框绘制**，只有底部文字提示（AuthScreens.kt:274-281），可用性与提示不匹配。
- **I4 扫码页永久拒绝授权后无引导**：`授权相机` 按钮重复 launch 同一 permission（AuthScreens.kt:268），永久拒绝时系统不再弹窗，用户无路可走，建议跳系统设置。
- **I5 BindLoginScreen 成功态 600ms 延迟进面板**（BindLoginScreen.kt:50）与 LoginScreen 800ms 延迟（AuthScreens.kt:381）均为硬编码体验值，可接受。

## 历史问题核对

### N22 扫码页 CameraX 绑定 Activity + onDispose 不解绑 —— **已修**

- 证据链：
  - `cameraProviderRef` 记录 provider：AuthScreens.kt:213（注释自述"N22：记录已绑定的 provider，离开扫码页时解绑相机"）。
  - onDispose 解绑：AuthScreens.kt:214-218 `onDispose { analyzerExecutor.shutdown(); cameraProviderRef.value?.unbindAll() }`。
  - provider 获取后先落 ref：AuthScreens.kt:229。
  - 绑定点仍为 `LocalLifecycleOwner`（Activity 级）：AuthScreens.kt:201、:255 `provider.bindToLifecycle(lifecycleOwner, ...)`——但配合离开即解绑，行为正确。
  - Router 为覆盖式单栈、RootApp 只渲染栈顶 `lastOrNull()`（Nav.kt:152），push 任何页面都会让 ScannerScreen 离开组合触发 onDispose；返回手势由 BackHandler 处理（Nav.kt:164 附近）。解绑时机可靠。
- 残留：L2（shutdown/unbindAll 顺序）、L4（provider 未就绪窗口）。不构成泄漏。

### N21 深链 hanyuxin://bind 无确认进 BindLogin —— **已修（入口在 MainActivity/Nav，不在 AuthScreens）**

- 深链注册：AndroidManifest.xml:29-34（VIEW+BROWSABLE，scheme=hanyuxin :33）。
- 入口分发：MainActivity.kt:61-64 `handleDeepLink` → `QrData.parse`（Models.kt:329-347，bind 前缀识别 :330-331）→ `handleScan(qr)`，与扫码同构（扫码分发在 Nav.kt:212）。
- 确认拦截：Nav.kt:115-131——`qr.bindKey.isNotBlank()` 且（`known == null || known.bindKey != qr.bindKey`）→ push `Route.Confirm`（路由定义 Nav.kt:50）→ 确认后才 upsert + BindLogin（:122-126）。
- Confirm 渲染：Nav.kt:176 → ConfirmDialog（Nav.kt:260-273），AlertDialog 带确认/取消双按钮，onDismissRequest 也走 onCancel。
- 已知同 bindKey 的重放（同一服务器同一密钥）不确认直接 BindLogin（Nav.kt:132-136）——密钥已在本地持久化（ServerStore.kt:74 bindKey 保留逻辑），视为已信任，合理。
- 残余面：I1（login 深链无确认静默落库）、M1（双 pop 深链误关页面）。

## 每屏六节

### 1. ServersScreen（AuthScreens.kt:92-160）

**① 用途与入口路由**：服务器列表，根屏。RootApp 在 overlay==null 且无会话时渲染（Nav.kt:196-213）；非 Route，由 RootApp 直接挂载。回调：onEnter 进面板/BindLogin/Login（Nav.kt:201-208）、onAdd push AddServer（:211）、onScan push Scanner（:212）。
**② 布局骨架**：无 Scaffold/顶栏，单 Column padding 16dp（:95）；列表 LazyColumn weight(1f)（:102-103）；无下拉刷新（列表为本地存储，合理）；底部双按钮行（:130-141）。空态用共享 EmptyView（:101）。
**③ 状态与生命周期**：`servers` collectAsState ServerStore.servers（:93）；`deleting` remember（:94）；列表卡片内 `menu` remember 于 items 作用域（:119，key=host 保证复用正确 :104）。无协程/轮询/监听器，无泄漏面。删除操作直接调 ServerStore.remove（:154），同步持久化。
**④ UI/一致性问题**：卡片 RoundedCornerShape(14.dp)+Row padding 14dp（:106、:109），偏离 PanelCard 16dp 规格（Components.kt:54-56）也未复用它；删除确认用本地 AlertDialog（:150-157）而非统一 Confirm 路由（Nav.kt:50/260），双轨确认样式；其余（EmptyView、色板、字号）一致。
**⑤ 功能 BUG**：无功能性缺陷。`ServerStore.token(s.host)` 在状态行双调用（:113、:116）仅为小冗余。
**⑥ 重构建议**：卡片换 PanelCard；删除确认改 push Confirm 路由；底部按钮改 GroupCard/SettingsRow 风格入口（可选）。

### 2. AddServerScreen（AuthScreens.kt:163-196）

**① 用途与入口路由**：手动添加服务器。Route.AddServer（Nav.kt:47），push 于 ServersScreen onAdd（Nav.kt:211）；onDone 即 Router.pop（Nav.kt:174）。
**② 布局骨架**：无 Scaffold，单 Column padding 16dp spacedBy 12dp（:167）；三个 OutlinedTextField 单行 + ErrorBanner + 保存/取消。
**③ 状态与生命周期**：host/entrance/name/err 均 remember（:164-166）。无协程；保存为同步 ServerStore.upsert（:187）。返回手势由 BackHandler 兜底 pop（Nav.kt:164）。
**④ UI/一致性问题**：整体符合设计系统（ErrorBanner 复用 :186）；标题 headlineSmall 与其他页一致；无明显偏离。
**⑤ 功能 BUG**：L7（校验弱，:179-181）；upsert 对同 host 静默覆盖入口码/备注（ServerStore.kt:65-76，entrance.ifBlank 语义），用户无"已存在"提示——低危 UX。
**⑥ 重构建议**：host 校验补 host:port 形态检查；已存在同 host 时提示"将更新已有配置"。

### 3. ScannerScreen（AuthScreens.kt:199-284）

**① 用途与入口路由**：相机扫码，结果统一交 handleScan 分发（Nav.kt:212）。Route.Scanner（Nav.kt:48），push 于 ServersScreen onScan。
**② 布局骨架**：无 Scaffold，全屏 Box（:221）；有权限时 AndroidView PreviewView 全屏（:222-223）；左上"关闭"OutlinedButton（:271-273）；底部提示胶囊（:274-281）。无下拉刷新/轮询（不适用）。
**③ 状态与生命周期**：权限 `hasPermission` remember + launcher（:202-205），LaunchedEffect(Unit) 首次请求（:206）；previewView/analyzerExecutor remember（:208-209）；`cameraProviderRef` remember（:213）；**N22 修复**：DisposableEffect onDispose 关线程池 + unbindAll（:214-218）。相机启动在 LaunchedEffect(Unit)（:224）：suspendCancellableCoroutine 取 provider（:225-228）→ 构造 preview/reader/analysis（:230-243）→ unbindAll 后 bindToLifecycle（:254-255）→ 中心点连续自动对焦（:257-265）。分析线程单线程 executor + KEEP_ONLY_LATEST（:239-243）；解码四旋转角兼容竖屏（decodeFrame :286-318）。离开页面（push 覆盖或 pop，RootApp 只渲染栈顶 Nav.kt:152）即触发 onDispose 解绑，生命周期正确。
**④ UI/一致性问题**：硬编码 Color.White（:276）与 Color.Black.copy(0.55f)（:279），不在色板（Theme.kt:11-18）；无取景框绘制（I3）；`setTargetResolution` 废弃 API（:240，L3）。
**⑤ 功能 BUG**：L1（分析线程写 snapshot state，:245-249）；L2（dispose 顺序，:216-217）；L4（provider 未就绪窗口，:213/:229）；I4（永久拒绝授权死路，:268）。重复扫码防护正确：result 非空即跳过解码（:245），onQr 每次结果只发一次（:249）。
**⑥ 重构建议**：unbindAll 前置；analyzer 改 MutableStateFlow；补取景框与手电筒按钮；ResolutionSelector 迁移。

### 4. LoginScreen（AuthScreens.kt:329-404）

**① 用途与入口路由**：账密 + 2FA 登录；带 qrKey 时登录成功后自动为浏览器授权。Route.Login（Nav.kt:51），push 于 handleScan login 分支（Nav.kt:146）与 RootApp onEnter 无令牌分支（Nav.kt:208）；onClose=Router.pop（Nav.kt:177）。
**② 布局骨架**：无 Scaffold，Column padding 16dp spacedBy 12dp（:336）；用户名/密码/2FA 输入 + ErrorBanner + 状态行 + 登录/取消按钮。无下拉刷新（不适用）。
**③ 状态与生命周期**：user/pass/code/need2fa/busy/err/status 全 remember（:331-337）；scope = rememberCoroutineScope（:330），登录协程随页面离开自动取消。busy 时按钮禁用（:395）防重复提交。
**④ UI/一致性问题**：2FA 输入框未设 keyboardType 数字/imeAction（:343-345）；其余一致（ErrorBanner :358、色板、字号）。
**⑤ 功能 BUG**：M2（自动授权失败静默，:378-380）；2FA 错误后 err 与 need2fa 并存正常（:371-373）；错误分类 ApiException/其他（:384-387）正确。注意本页未走 apiGuard——登录前无会话，属合理设计；UnauthorizedException 不会在此抛出（Api.login 401 应转 need_2fa 或凭据错误）。
**⑥ 重构建议**：qrConfirm/qrApprove 失败改为可感知提示 + "仅登录"降级；2FA 框加数字键盘。

### 5. QrApproveScreen（AuthScreens.kt:407-446）

**① 用途与入口路由**：已登录服务器为浏览器扫码授权确认。Route.QrApprove（Nav.kt:53），push 于 handleScan 已有令牌分支（Nav.kt:141）；onDone 双 pop（Nav.kt:179）。
**② 布局骨架**：无 Scaffold，居中 Card（:414-415）内 Shield 图标 + 服务器地址 + 说明 + 取消/确认按钮。无滚动容器（内容固定，合理）。
**③ 状态与生命周期**：busy/err remember（:410-412）；scope（:409）；busy 时按钮区换 CircularProgressIndicator（:425-427）。授权成功 Toast（:438）。
**④ UI/一致性问题**：Card RoundedCornerShape(18.dp)（:414）偏离 PanelCard 16dp；直用 android.widget.Toast（:438，I2）；其余（ErrorBanner :422、色板、字号）一致。
**⑤ 功能 BUG**：M1 关联（onDone 双 pop 在深链场景误关页面，Nav.kt:141）；确认/取消按钮在错误后可重试，busy 防重复（:424-441）正确。
**⑥ 重构建议**：Card 改 PanelCard；错误态补"重试"语义（当前需手动再点确认，可接受）；Toast 换统一轻提示。

### 6. BindLoginScreen（BindLoginScreen.kt:38-82）

**① 用途与入口路由**：绑定密钥免密登录执行页。Route.BindLogin（Nav.kt:52），push 于：handleScan 确认 onOk（Nav.kt:126）、handleScan 已知密钥分支（:136）、RootApp 启动自动重连（:167）与 onEnter 密钥分支（:205）；onClose=Router.pop（Nav.kt:178）。
**② 布局骨架**：无 Scaffold，居中 Column padding 24dp（:63-67）；标题 + host + spinner/phase 或 err/重试/取消。
**③ 状态与生命周期**：phase/err/done remember（:40-42）；`runBind` 挂起函数内 scope.launch（:44-45）；LaunchedEffect(Unit) 自动发起（:61）；成功 phase→delay(600)→Session.enter→onClose（:49-52）。scope 为 rememberCoroutineScope，页面离开即取消，无泄漏。done 变量声明后从未使用（:42，死代码）。
**④ UI/一致性问题**：err 用 `Text(color = colorScheme.error)` 直出（:77）未用共享 ErrorBanner（Components.kt:140），与 LoginScreen/QrApproveScreen 不一致；重试/取消按钮无间距（:79-80，L6）；`FontFamily.Monospace` 全限定引用（:70）风格小疵。
**⑤ 功能 BUG**：L5（协程三层包装，:44-45/:61/:79）；重试点击后 err=null 即隐藏按钮、无法双击连发（:79），并发防抖实际安全；bind 失败仅展示 err，未区分密钥失效/网络错误（ApiException.message 直出，:54-56）——可接受。
**⑥ 重构建议**：runBind 去掉内部 launch；错误态换 ErrorBanner + 按钮行 spacedBy(12dp)；删除未用 done。

### 7. ServiceHubScreen（HubScreens.kt:55-63）

**① 用途与入口路由**：「服务」宫格（网站/数据库/软件商店/Docker/终端）。MainScaffold tab==1（Nav.kt:219 附近，MainScaffold 内 when tab）；非 Route。
**② 布局骨架**：Column padding 16dp（HubScreens.kt:89）；标题 titleLarge + LazyVerticalGrid 2 列 spacedBy 10dp（:92-95）。无下拉刷新/轮询（静态入口页，合理）。
**③ 状态与生命周期**：items 为纯静态列表（:56-62）；无状态/协程；点击 Router.push(it.route)（:97）。
**④ UI/一致性问题**：与设计系统高度一致——IconBadge（:101，Components.kt:191）、色板常量（:57-61，Theme.kt:11-18）、16dp 圆角 + 14dp 内边距 + shadow(2dp)（:95-99）同 PanelCard 规格。轻微偏离：卡片固定 height(96.dp)（:97）而非内容自适应；desc 11.sp 为自定义规格（:103）。
**⑤ 功能 BUG**：无。
**⑥ 重构建议**：可保持现状；若卡片内容未来加状态角标，改自适应高度。

### 8. OpsHubScreen（HubScreens.kt:68-80）

**① 用途与入口路由**：「运维」宫格（计划任务/告警/进程/节点/防火墙/SSL/审计/通知/用户，9 项）。MainScaffold tab==2（MainScaffold when tab）；非 Route。
**② 布局骨架**：同 HubGrid（HubScreens.kt:84-105），2 列 9 项 5 行。
**③ 状态与生命周期**：同上，静态；唯一差异：告警项 route 带 `onClose = { Router.pop() }`（:71，Alerts 页返回语义），其他项由目标页自带返回逻辑——不统一但无害。
**④ UI/一致性问题**：同 ServiceHubScreen（固定 96dp、11sp desc）；色板使用一致（WarnAmber/DangerRed 用于防火墙/告警语义正确，:71/:74）。
**⑤ 功能 BUG**：无。
**⑥ 重构建议**：无。

## 与共享组件/设计系统不一致清单

| # | 位置 | 偏离 | 依据 |
|---|------|------|------|
| 1 | AuthScreens.kt:106 | 服务器卡片 14dp 圆角，未用 PanelCard（16dp+shadow2） | Components.kt:54-56 |
| 2 | AuthScreens.kt:150-157 | 删除确认本地 AlertDialog，未用统一 Confirm 路由 | Nav.kt:50/:260 |
| 3 | AuthScreens.kt:414 | QrApprove 卡片 18dp 圆角 | Components.kt:54-56（16dp） |
| 4 | AuthScreens.kt:276/:279 | 硬编码 Color.White / Black.copy(0.55f) | Theme.kt:11-18 色板 |
| 5 | BindLoginScreen.kt:77 | err 直出 Text，未用 ErrorBanner | Components.kt:140-142 |
| 6 | BindLoginScreen.kt:79-80 | 错误态按钮无间距（其他页 spacedBy 12dp） | LoginScreen :336 等惯例 |
| 7 | HubScreens.kt:97/:103 | 卡片固定 height(96.dp)；desc 11.sp 自定义字号 | PanelCard 自适应规格 |
| 8 | AuthScreens.kt:438 | 直用 android.widget.Toast，无统一轻提示组件 | 全项目无封装（I2） |
| 9 | AuthScreens.kt:240 | CameraX setTargetResolution 废弃 API | CameraX 1.3+ 建议 ResolutionSelector |

一致项（正面确认）：EmptyView/AuthScreens.kt:101、ErrorBanner/AuthScreens.kt:186/:358/:422、IconBadge/HubScreens.kt:101、色板常量引用/HubScreens.kt:57-78、GroupCard 体系未被本批页面误用。

## 待证项

- `Api.qrConfirm` / `Api.qrApprove` / `Api.bindLogin` 的服务端语义（data/Api.kt）本报告未展开——M2 的影响面（确认 vs 批准两步哪个可失败）需读 Api 实现确认。
- `LocalLifecycleOwner` 在本项目 Compose 版本下的实际解析（Activity 还是最近宿主）：源码 import 为 `androidx.compose.ui.platform.LocalLifecycleOwner`（AuthScreens.kt:64，新版已迁至 lifecycle-runtime-compose）。单 Activity 架构下两者等价，不影响 N22 结论。

## 建议下一步

1. 修 M1：handleScan 各分支 pop 前校验栈顶是否 Scanner（最省：给 Route.Scanner 的分发处包一个 `popIfScanner()`）。
2. 修 M2：qrConfirm/qrApprove 失败时 status 改错误提示，保留登录成功态。
3. 清理 ScannerScreen dispose 顺序与 bind 前 "若已取消则不 bind" 检查。
4. 统一确认框（ServersScreen 删除走 Confirm 路由）与 BindLoginScreen 的 ErrorBanner。
