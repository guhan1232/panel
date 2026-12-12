# CluPanel（云枢面板）品牌落地清单

> **执行状态（2026-12-12，全量更名已完成）**：用户决策升级为**全量更名、放弃 hanyuxin 名称**
> （推翻本文档原「A 级标识符不动」口径）。已落地：
> - 全部 A 级标识符改名 clupanel：安装路径 `/opt/clupanel`、systemd 服务 `clupanel`、
>   二进制/产物 `clupanel` / `clupanel-linux-*` / `clupanel-desktop.exe` / `clupanel-agent*`、
>   协议 `clupanel://`、TOTP issuer、桌面数据目录 `%AppData%\CluPanel`、nginx conf/日志
>   `clupanel_*` 与 `log_format clupanel`、审计/防火墙导出文件名、软件商店单元 `clupanel-app-*`、
>   Agent 路径 `/opt/clupanel-agent`、临时文件前缀、`__clu*` JS 标识、i18n 键 `clupanel-locale`。
> - **仅保留清单第三次收紧（2026-12-12 三次决策，panel-v0.42.185 + APP 1.5.8 已发版闭环）**：
>   用户拍板「除了仓库地址和更新源不动以外其他都要动」——旧保留项再削减：
>   `hanyuxin.cn` 域名示例→`example.com`/`clupanel.cn` 中性化（placeholder/注释/测试 fixture）、
>   `digong` 兼容回退删除（restart/restore 仅认 clupanel）、发版邮箱 `git@clupanel.cn`
>   **失败回退 `git@hanyuxin.cn`**（CNB 帐号实名邮箱，pre-receive 校验未注册邮箱拒绝——
>   帐号身份与仓库地址同级保留）、azapp Kotlin 包名 `cn.hanyuxin.panel`→`cn.clupanel.panel`
>   （目录树/namespace/applicationId 全量迁移，老 APP 须卸载重装）、签名密钥文件
>   `clupanel-panel.jks.enc`（git mv 同名迁移；keystore 内部 alias `hanyuxin-panel` 与证书
>   CN=Hanyuxin Panel 为密钥库实名/证书事实，无法变更仅保留）。测试 fixture SAN 改为
>   `[example.org, *.example.com, 1.2.3.4]`（语义同构：精确/泛域/裸域/多级拒绝）。
> - 兼容层已整体移除（2026-12-12 二次决策，panel-v0.42.184 + APP 1.5.7 发版闭环）：
>   用户拍板「不再兼容老的 hanyuxin 设备，重装测试机+发公告让用户焕新」——v0.42.183/1.5.6
>   曾引入的迁移兼容层（install.sh 旧安装搬迁、nginx 旧前缀 conf rename、旧应用单元 rename、
>   旧 Agent 双名单、桌面旧数据目录搬迁、旧 `hanyuxin://` 码解析兼容、升级残留双模式清理、
>   系统源旧备份后缀兼容、APP 旧协议归一化/旧 scheme/存储迁移）已全部删除，
>   仅支持 clupanel 全新安装；老用户须卸载重装焕新（公告由用户发布）。
> - 验证：go vet/test 全仓 EXIT=0、tsc+vitest 全绿、web/dist 已重建、脚本语法检查通过。
> - **azapp 分支同步（2026-12-12）**：APP 文案与显示名（app_name「云枢面板」）、协议
>   `clupanel://`、产物名 `clupanel-panel-*.apk`；1.5.7 起移除旧协议归一化/旧 scheme/存储迁移。
>   **CI 陷阱实录**：① .cnb.yml 是隐藏文件 rg 默认不搜，单独 sed 时保护清单漏了
>   `hanyuxin/panel-secrets` URL 致 pipeline init `GetResourceAccess` 失败——已修复重推（5a8121d9）；
>   ② sed「寒语馨面板」→「云枢面板面板」重复二字已全仓修正；③ 发版回写邮箱改
>   `git@clupanel.cn` 被 pre-receive 拒绝（CNB 帐号实名邮箱，805bddf5 恢复）；
>   ④ 密钥引用改名后未 git mv 实际 .enc 文件致解密 404（443d2896 前置修复——**改文件引用
>   必须同步 git mv 实体文件**）。
>   发版核验：1.5.6 APK 88fd69b8…c23、1.5.7 APK 5998be10…6c81、1.5.8 APK f0461597…d4aa
>   均与 VERSION.json 一致。
> - CNB 平台仓库本身未改名（用户选择仓库不动）。
> - 以下原文的「A 级不动」清单保留作历史参考，**不再代表当前口径**。

> 目标：把对外品牌从「寒语馨面板 / Hanyuxin Panel」切换为「云枢面板 / CluPanel」，
> 主域名 `clupanel.com`，中文域名保护 `clupanel.cn`。
> 原则：**只改对外可见的品牌显示，不动系统内部标识符**——否则老用户升级后服务、数据、APP 绑定会全部失效。
> 本清单基于 `webmblx` 仓库（`https://cnb.cool/hanyuxin/panel`）2026-12-12 的代码实盘扫描。

---

## 零、域名（先做，别拖）

| 事项 | 说明 |
|---|---|
| 注册 `clupanel.com` | whoiscx 复核 `is_available=1`，无注册记录、Wayback 无快照。尽快注册 |
| 注册 `clupanel.cn` | 同样确认可注册，作中文品牌保护，需实名认证 |
| 自动续费 + 隐私保护 | 两个域名都开，避免到期被抢注 |
| DNS | 放 Cloudflare 或 DNSPod，社区/文档/下载用子域 |
| 建议子域 | `bbs.clupanel.com`（社区）、`docs.clupanel.com`（文档）、`dl.clupanel.com`（下载跳 CNB Releases） |

> 注意：`clupanel.com` 的注册商页面才是最终准绳，WHOIS 站点自己也声明"是否可注册请以注册商为准"。

---

## 一、改名分级（最重要，务必按顺序理解）

### A 级：改了会出事，**绝对不动**（系统内部标识符）

这些是协议/兼容标识，散落在代码各处，改一个就破坏已安装用户：

| 类别 | 具体标识符 | 位置 | 改了的后果 |
|---|---|---|---|
| 安装路径 | `/opt/hanyuxin` | `scripts/install.sh` `uninstall.sh` | 老面板配置/数据找不到 |
| systemd 服务名 | `hanyuxin` | `scripts/install.sh`、`deploy/` | `systemctl` 服务失联 |
| 二进制/产物名 | `hanyuxin`、`hanyuxin-linux-amd64`、`hanyuxin-desktop` | install.sh、Makefile、CI、Release | 升级清单校验失败 |
| **APP/桌面绑定协议** | `hanyuxin://`（bind / login） | `internal/auth/qrlogin.go`、`internal/desktop/store.go`、`cmd/desktop/*` | **APP 扫码、免密登录全废** |
| **TOTP  issuer** | `otpauth://totp/hanyuxin:` | `internal/auth/auth.go:775` | **所有老用户二次验证失效** |
| 桌面端数据目录 | `%AppData%\HanyuxinPanel\` | `internal/desktop/store/store.go:104` | 桌面客户端服务器列表丢失 |
| 内置 CA 名称 | `mianbanzjg` / `rootcag` / `frp-classic-ca` | `internal/selfcert/`、README 证书表 | 证书链信任/迁移逻辑错乱 |
| 升级清单 URL | `release/upgrade-manifest.json` 地址 | README、scripts、CI | 在线升级断裂 |
| 仓库地址 | `cnb.cool/hanyuxin/panel`、tag 前缀 `panel-v*` | 全仓库 | 发布协议拒绝、下载失败 |
| 脚本源 | `hanyuxin/jiaoben`（jiaoben 分支） | `internal/modules/appstore/catalog.go` | 软件商店默认源失效 |
| 审计导出文件名 | `hanyuxin-audit.csv` | `internal/audit/audit.go:515` | 低风险但属协议，保持一致 |

> 一句话：**这些留在 `hanyuxin` 不动**。对外叫 CluPanel，内部继续跑 hanyuxin——用户无感，升级不断。

### B 级：零代码即可改（**立即生效，推荐第一步就做**）

面板已经内置"自定义面板名称"能力，管理员在 UI 里直接改：

- 路径：面板 → **系统设置 → 外观 → 面板名称**，填「云枢面板」保存。
- 效果：侧栏左上角 + 登录页显示名立即变为"云枢面板"，影响范围是当前这台面板。
- 机制：`internal/core/db.go:35` 的 `KPanelName` 存库；前端 `web/src/app/stores/brand.ts` 回退默认名。
- 意义：**不用发版、不用改一个字代码，就能让所有新装/在管面板显示新品牌**。先把这一步铺开。

对应要改默认值（需改代码，见 C 级）：`web/src/app/stores/brand.ts:5` 的 `DEFAULT_PANEL_NAME`。

### C 级：对外显示文案（需改代码 + 重新发版，攒一个版本统一做）

代码里"寒语馨"共 **31 个文件**（已排除 dist/node_modules/构建物）。按优先级：

**C1 必改（用户直接看到）**
- `web/index.html:8` — `<title>` 浏览器标签
- `web/src/app/stores/brand.ts:5` — `DEFAULT_PANEL_NAME`（默认显示名）
- `web/src/app/shell/MainLayout.tsx:108` — 侧栏回退名
- `web/src/pages/Login/index.tsx:36,134` — 登录页副标题 `Hanyuxin Panel`、扫码提示
- `web/src/pages/Login/useLoginModel.ts:260` — 登录页品牌名
- `web/src/components/AppBindDialog.tsx:102` — APP 绑定提示
- `web/src/pages/Setting/AppearanceTab.tsx:17,21` — 设置项说明 + placeholder
- `internal/desktop/ui/app.html:6,122` — 桌面客户端标题与 H1
- `cmd/desktop/bridge.go:141,159`、`cmd/desktop/main.go:73` — 桌面窗口标题

**C2 建议改（通知/导出/日志）**
- `internal/modules/alert/alert.go:184` — 告警标题
- `internal/notify/notify.go:320` — 测试通知标题
- `internal/modules/mcp/mcp.go:213-214` — AI Agent 自配置指令
- `internal/modules/vulnscan/inventory.go:170` — 漏洞扫描资产名
- `internal/modules/cert/download.go:28` — 证书导出 README
- `internal/modules/website/website.go:264` — 站点日志格式注释
- `internal/modules/dbmgr/dbmgr.go:1204` — MySQL 配置注释
- `internal/modules/appstore/catalog.go:142` — "寒语馨脚本仓库"显示名
- `internal/modules/appstore/appstore.go:2913` — systemd unit Description
- `internal/modules/website/antimap/ban.sh:2` — 注释
- `scripts/install.sh:2,289,347`、`scripts/uninstall.sh:2` — 脚本头部注释与 systemd Description、完成提示（**只改这些显示行，不改路径/服务名**）

**C3 注释/测试（可改可不改，建议顺手）**
- `cmd/server/main.go:1,63`、`cmd/agent/main.go:1`
- `cmd/desktop/main.go:3`、`cmd/desktop/scripts.go:58`
- `internal/core/db.go:35` 注释、`internal/modules/setting/setting.go:1350` 注释
- `internal/desktop/remote/ssh_test.go:153`
- `README.md:1` — 标题改为 `# 云枢面板 · CluPanel`

> **改前端后必须**：`make build-web` 并把 `web/dist` 一起提交，否则 CI 的嵌入一致性比对会失败。

---

## 二、社区搭建

| 步骤 | 动作 |
|---|---|
| 1 | 选平台：轻量用 Flarum / Discourse；若想零运维，可先用现成方案 + `bbs.clupanel.com` CNAME |
| 2 | DNS 解析 `bbs` 子域到社区服务器，配 HTTPS（Let's Encrypt） |
| 3 | 板块建议：公告 / 使用交流 / 功能建议 / Bug 反馈 / 脚本分享 / 安装求助 |
| 4 | 置顶：一键安装命令（**仍指向 `cnb.cool/hanyuxin/panel` 的 install.sh，不要改**）、文档入口、Releases 下载 |
| 5 | 社区视觉套用 CluPanel 品牌色与新 logo（见下） |

---

## 三、品牌资产（建议一次性做）

- Logo / favicon：CluPanel 字标 + 云枢图形（云 + 中枢节点），主色沿用现有青绿 `#0d9488` 或重新定。
-  slogan：如"单二进制 · 轻量全能的 Linux 服务器管理面板"。
- 同步更新：README 顶部 badge、CNB/GitHub 仓库简介、Release 说明模板、APP 与桌面端启动图。
- APP（`azapp` 分支）内的"寒语馨面板"字样也需单独在那个分支改，别漏。

---

## 四、执行顺序（推荐）

1. **今天**：注册 `clupanel.com` + `clupanel.cn`，开自动续费。
2. **今天**：在面板 UI 把显示名改成"云枢面板"（B 级，零成本铺开）。
3. **本周**：起社区 `bbs.clupanel.com`，官网/文档占位页。
4. **下个版本**：集中做 C1 → C2 → C3 的文案替换，`make build-web` + 提交 dist + 发版。
5. **全程**：A 级标识符一律不动；README 里把新品牌写在最前，仓库地址与安装命令保持 hanyuxin。

---

## 五、风险备忘

- **最大坑**：把 `hanyuxin://`、`otpauth://totp/hanyuxin`、`/opt/hanyuxin`、systemd `hanyuxin` 当成品牌名一起改 → 老用户全面故障。这些必须保留。
- 前端改了不重新构建 `web/dist` → CI 一致性门禁拦截。
- Android APP 在独立 `azapp` 分支，桌面端在 `main`，改品牌要两个分支都覆盖。
- 品牌切换期建议 README/官网注明"CluPanel（原寒语馨面板）"，避免老用户找不到。
