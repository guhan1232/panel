# 寒语馨面板 Android APP · UI 重构与 BUG 修复记录（v1.4.0）

> 日期：2026-11-27。基线：APP v1.3.2（versionCode 10）→ 本轮 v1.4.0（versionCode 11）。
> 依据：8 份逐屏代码审查报告（`docs/ui-audit/auth|dash|appstore|docker|files|ops|me|panelgroup.md`，全部带行号证据）。
> 与 [REVIEW-FOLLOWUP.md](REVIEW-FOLLOWUP.md) 的关系：其 Android 项 N21/N22/N25 已在前批提交修复；本轮处理的是新一轮逐屏审查新发现的问题 + 全局 UI/布局重构。
> 行号以本轮改动后工作区为准，仅供定位参考。
> **委托对账**：本轮共委派 14 个子代理——8 个屏审报告（全部完成，报告已入库）+ 6 个逐屏迁移修复（全部完成，负责的 16 个 Screen 文件均已在提交 b11225af 中落盘）。其中 1 个任务（job 6dGL9XWL）是派发时的空白占位条目（agentId 无效，执行前即失败，未触碰任何文件、不承载任何范围），其对应的真实范围（文件/终端屏）已由另一个子代理（job WbvOq1dc）完成并验证。无未覆盖范围。

---

## 一、设计系统重构（布局重规划）

| 项 | 内容 |
|---|---|
| 统一页骨架 | `Components.kt` 新增 `PageScaffold`：状态栏/导航栏避让 + 返回键 + 标题 + 右侧动作区。全部 12 个 Router 覆盖页迁入，一次解决「三种页头并存」与 targetSdk 35 强制 edge-to-edge 下标题顶入状态栏两个问题 |
| 统一反馈 | 新增 `NoticeBar`（成功绿/失败红 + 4s 自动消失 + 可手动关）。Toast、伪 Snackbar（蓝色常驻 Text）、ErrorBanner 挪用成功提示三套机制收敛：错误仍走 `ErrorBanner`（持久态），操作结果走 `NoticeBar` |
| 统一卡片 | `PanelCard` 支持 `onClick`/`contentPadding`；新增轻量行卡 `ListRowCard`。散落的 10/12/14dp 裸 Card 归一为 16dp 圆角体系 |
| 组件归位 | `ActionChip` 从 DockerScreen.kt 下沉 Components.kt（此前被 10+ 处跨文件引用）；`StatusPill`（PanelGroupScreens 私有）删除改用共享 `TagChip`；`CodeBlock` 支持内容滚动 |
| 色板收编 | MeScreens.kt 的历史别名 SkyBlue/Amber/Violet/Emerald/Slate 全库替换为语义色（InfoSky/WarnAmber/BrandGold/OkGreen/IdleGray）并删除别名定义 |
| Locale 修复 | `pct`/`humanSize` 固定 `Locale.US`，避免小数点逗号区域显示「1,2%」 |

## 二、基础设施与数据层

| # | 问题 | 修复 |
|---|---|---|
| 1 | `BuildVersion.CURRENT="1.3.0"` 与 versionName 1.3.2 失配，更新检查永远误报 | 删除手工常量，改用 `BuildConfig.VERSION_NAME`（build.gradle.kts 唯一事实源，本轮 1.4.0/11） |
| 2 | DEBUG 构建把 token 前 10 位（ApiClient.kt）与完整 token（Nav.kt 卡片点击）写 logcat；Session.enter 无门控日志 | 全部移除；REQ 日志只记 method/url 与 token 有无布尔 |
| 3 | OkHttp 客户端缓存键拼明文 token（F3） | 键改用 token 哈希 |
| 4 | 上传文件 multipart 名用缓存临时名，远端落盘成 `up-<时间戳>-…`（P1） | `Api.uploadFile` 增加 `filename` 参数；FilesScreen 用 ContentResolver 查 `DISPLAY_NAME` 取原文件名 |
| 5 | 自更新 F1：`apk_url` 交外部浏览器、无进度、无校验 | 应用内下载（`Api.downloadApk`：流式写 cacheDir/apk + 进度回调 + 单趟 SHA256），校验通过经 FileProvider（Manifest 已注册 authority `cn.hanyuxin.panel.apk` + `res/xml/file_paths.xml`）拉起 `ACTION_INSTALL_PACKAGE` |
| 6 | 扫码/深链分发 `handleScan` 无条件双重 pop，深链唤起时会误关用户当前页面（M1） | 新增 `popIfScanner()`：仅当栈顶是扫码页才 pop，四个分支统一 |
| 7 | 写操作普遍绕过 `apiGuard`：Firewall/Certs/Cron/Proc/Nodes/Database 的 act、AppStore 写路径、Files 写路径、Nodes 执行分支，401 只报错不回登录 | 全部统一为 `apiGuard(onError){...}` 契约：401 → `Session.leave` 回登录；成功清 err |

## 三、逐屏修复清单

### 登录/扫码/绑定（AuthScreens.kt、BindLoginScreen.kt）
- M2：扫码登录后自动授权（qrConfirm/qrApprove）失败改为可见提示「登录成功，但为浏览器授权失败…请在 Web 端重新扫码」，不再静默误导。
- 相机生命周期：onDispose 先 `unbindAll()` 再 `shutdown()`（消除 RejectedExecutionException 噪音）；provider 绑定前 `ensureActive()`；分析线程不再写 Compose snapshot 状态（改分析闭包局部变量）。
- 手动添加服务器：host 正则校验（含可选结尾斜杠）；`http://` 时提示明文传输风险；2FA 输入框数字键盘。
- 服务器卡片统一 PanelCard；删除确认改统一 `Route.Confirm`；根页补状态栏避让；QrApprove 去 Toast；BindLoginScreen 协程结构收敛、错误态换 ErrorBanner、按钮间距。

### 概览/站点/数据库（DashboardScreen.kt、SitesScreen.kt、DatabaseScreen.kt）
- P1：仪表盘 3s 轮询加生命周期门控（ON_STOP 暂停/ON_START 恢复），App 切后台不再持续请求。
- P1：首屏加载失败渲染 ErrorBanner+重试，不再恒显「加载中…」。
- 磁盘列表 items 加 key；小节标题统一 SectionLabel。
- 数据库页：act 包 apiGuard；建用户密码框掩码+可见切换；引擎切换 FilterChip→Segmented 并清残留状态；三个对话框关闭/取消行为统一；初始三请求并行；列表卡/行卡归一；items 加 key。
- 站点页：ListRowCard；toggle 收尾进 finally；PageScaffold 化。

### 软件商店/Docker（AppStoreScreen.kt、DockerScreen.kt）
- 高危：Docker 删除容器此前零确认直接 `remove?force=1` —— 加确认弹窗；清理悬空镜像加确认。
- 高危：强卸两段式此前任意 ApiException 都进「强制卸载」确认 —— 收窄为面板依赖保护专用（bizCode==400 且文案含 force）。
- 高危：安装表单密码类参数（pass/pwd/secret/token/key）明文 —— 加掩码+可见切换；弹窗内容可滚动。
- busyId 改 `busyIds: Set<Long>` 消跨行竞态；安装/升级/卸载成功后 30s 短轮询让结果可见；实例名本地正则校验；一段卸载确认按钮补危险色；容器状态三分色（running/paused/exited）；日志 tail 提到 500 + 复制 + 截断提示；切 tab 请求拆分、旧列表清空；错误横幅成功后清除。

### 文件/终端（FilesScreen.kt、TerminalScreen.kt）
- 上传：原文件名、同名覆盖确认、临时文件 finally 清理、上传/下载状态接入指示器。
- 下载流 `.use{}` 修泄漏；操作结果 NoticeBar 化。
- 编辑器 P1 三件套：dirty 返回/系统返回双拦截「放弃修改？」、读失败 ErrorBanner+重试（不再永久 Loading）、>2MB 拒绝编辑提示去 Web 端；保存走 apiGuard、saving 禁用重复提交。
- 终端：连接状态枚举化（消灭中文串比较）；输出区换深色终端风格（与 CodeBlock 一致视觉）；history 上限 50；滚动改 scrollToItem；断开/失败加「重连」按钮；未连接发送给出提示。

### 运维五屏（FirewallCertsScreen.kt、CronScreen.kt、ProcNodesScreen.kt）
- 防火墙「同步到系统」加确认（误触可能锁死管理端口）；添加规则失败错误移入弹窗内；协议/动作改 Segmented；规则卡/状态统一组件。
- 证书：剩余天数着色对齐自动续期语义（≤15 红 / ≤30 琥珀 / 其余绿）；补「上传证书」入口（cert/key PEM 粘贴，走既有 `certUpload` API）。
- 计划任务：「立即执行」加确认+触发反馈；看日志不再连带全表刷新（act 加 refresh 参数）；执行日志「加载更多」分页；新建对话框清理统一+弹窗内校验。
- 进程/节点：服务 stop/restart 确认按动作差异化文案+危险色；节点执行脚本前确认（回显节点名）+ 超时文案注明「脚本可能仍在执行」；节点 last_seen 超 10 分钟转「疑似离线」灰色；Tab/排序 Segmented 化；五屏 PageScaffold 化。

### 我的/设置/面板组（MeScreens.kt、SettingsScreen.kt、PanelGroupScreens.kt）
- 高危：通知与存储页加载失败此前仍可保存 —— 会把默认空配置覆盖服务器真实 SMTP/Webhook/S3。现加载失败禁用保存/测试并给重试；端口字段 `copy()` 修不触发重组；测试按钮文案改「保存并发送测试」。
- P1：审计页 `List<Any>` 强转+请求竞态崩溃链 —— 拆双 state、请求序号守卫、查询按钮消双请求、筛选值快照。
- 设置页：保存面板名失败不再清空输入；Token 重置/禁用加确认；新密码本地 ≥8 位校验；伪 Snackbar 换 NoticeBar；Token 生成后默认遮蔽+眼睛切换；假按钮「重置后立即失效」改纯说明；初始请求并行。
- 设备弹窗：失败态+重试（不再永久转圈）；踢出/踢其他设备加确认+per-item busy；「（本机）」TagChip。
- 告警页：规则校验错误显示在对话框内；触发历史「加载更多」分页；数字输入范围校验；TabRow→Segmented。
- 用户页：成功提示不再渲染成红色错误条；删除确认按钮接 busy；新建非空校验+对话框内错误；弹窗互斥。
- 三页 PageScaffold 化；StatusPill 删除；死 import/死表达式清理。

## 四、面板端配套改动

| 项 | 位置 |
|---|---|
| `check-update` 响应新增 `sha256` 字段（读既有设置项 `app_apk_sha256`），供 APP 应用内更新校验 | `internal/auth/qrlogin.go` appCheckUpdate |

## 五、验证

- 面板端：`go build ./...` 通过（GOBUILD_EXIT=0）。
- APP：`gradle --no-daemon assembleDebug assembleRelease` 成功；产物 `app-debug.apk`（19.8MB，调试签名可直接安装验证）与 `app-release-unsigned.apk`（14MB）；已复制到仓库根目录 `hanyuxin-panel-1.4.0-debug.apk` / `hanyuxin-panel-1.4.0-release-unsigned.apk`。
- 编译期仅剩的告警：CameraX `setTargetResolution` 废弃 API（AuthScreens.kt，遗留项 L3，无功能影响）。
- 签名：`app-android/keystore.properties` 不在本机（口令从未入库），release 产物为未签名包；恢复该文件（storeFile/keyAlias/storePassword/keyPassword，jks 在 `keystore/hanyuxin-panel.jks`）后重跑 `assembleRelease` 即出正式签名包。

## 六、遗留项（本轮明确不做）

1. 暗色主题（色板/组件假设浅色，需系统化适配）。
2. Typography token 化（全库裸 sp 收敛进 MaterialTheme.typography）。
3. 列表页下拉刷新（现保留右上角刷新按钮）。
4. Docker 容器详情页（端口全量/环境变量/挂载）。
5. 软件商店任务进度协议（需面板端任务模型配套，本轮用 30s 短轮询过渡）。
6. nodeExec 长脚本异步化（120s 读超时是客户端全局值，需面板端任务化接口配合，本轮仅改文案）。
7. 深链 `hanyuxin://login` 静默落库的轻确认（I1，钓鱼面较低）。
8. 终端控制帧协议显式化（`{"type":"exit"}` 形态 PTY 输出会被吞，需服务端配合改帧格式）。
