# 寒语馨面板 增量审查（REVIEW 之后）

> 依据：工作目录 `webmblx`，HEAD `9f345dc3`（panel v0.42.21），2026-11-26。
> 与 [REVIEW.md](REVIEW.md)（2026-11-25）的关系：那份列的问题已有四批修复提交。本文只写两类内容——**REVIEW 未覆盖区域的新发现**，以及**REVIEW 旧条目的修复状态复核**。
> 本次未修改任何源码。

## 核实方式标记

每条结论都标注了它靠什么成立：

| 标记 | 含义 |
|---|---|
| **读码** | 本人打开文件逐行读过关键代码 |
| **实测** | 实际执行了命令或程序复现 |
| **转述** | 子代理读码后报告，本人只核实了其中一部分（括号内写明核实了哪部分） |

---

## 一、最该先处理的 8 件事

| # | 问题 | 影响 | 核实 | 改动量 |
|---|---|---|---|---|
| 1 | **一键安装当前失败**（两个架构） | 新用户按 README 执行直接报错 | 实测 | 约 10 行 |
| 2 | **上传证书时私钥解析失败**（RSA、PKCS#8 均失败，仅 EC SEC1 可用） | 「上传证书」功能对主流格式不可用 | 实测 | 3 行 |
| 3 | **PHP 版本号未校验即拼入 shell** | `runtimes` 范围的 API Token 可执行任意 root 命令 | 读码 | 约 5 行 |
| 4 | **viewer 可经 GET 读到应用明文密码** | 只读角色/`apps` 范围 Token 绕过掩码 | 读码（结构体与列表接口） | 约 20 行 |
| 5 | **备份恢复「先删后解」**，含符号链接的备份无法恢复 | 在线数据被删且无法在面板内回滚 | 读码 | 约 30 行 |
| 6 | **原生应用升级失败会删掉现有安装目录** | 升级一次失败，应用即不可用 | 读码 | 约 10 行 |
| 7 | **隧道卸载的 unit 名可路径穿越** | 可删除面板自身或任意 `.service` 文件 | 读码 | 3 行 |
| 8 | **仓库跟踪了 213 MB 发布二进制** | `.git` 476 MB，每次发版继续膨胀 | 实测 | 流水线 + 历史清理 |

---

## 二、新发现（REVIEW 未覆盖）

### 高

#### N1 一键安装下载链路失效 —— 实测

`scripts/install.sh` 的取包过程逐步重放（`curl` UA，与脚本一致）：

| 步骤 | 脚本位置 | 地址 | 实测结果 |
|---|---|---|---|
| 读清单 | `install.sh:79` | `/-/raw/main/upgrade.json` | **200 text/html**（131 KB 网页，不是 JSON） |
| 清单解析失败 → 回退直链 | `install.sh:101-103` | `/-/raw/main/release/<ARTIFACT>` | amd64、arm64 均返回 **HTML 网页** |
| ELF 校验 | `install.sh:106` | — | `head -c 4` 非 `ELF` → `die` |

另外两点：
- 仓库根 `upgrade.json` 本身是陈旧文件：`version: 0.31.0`、`sha256: ""`（**读码**）。
- 即使清单读到了，它指向的 `/-/git/raw/main/release/hanyuxin-linux-amd64` 真实 GET 返回 **413**（超过 git raw 的 100 MiB 限额，`.cnb.yml:5` 的注释自己也写了这一点）。

CI 维护的 `release/upgrade-manifest.json` 是好的：经 `/-/git/raw/` 可取到，内含两个架构的 **Release 下载地址与 sha256**（`/-/releases/download/panel-v0.42.21/...`）。

**修复**：`install.sh` 改读 `release/upgrade-manifest.json`（走 `-/git/raw/`），按架构取 `arch.<arch>.url/sha256`；无哈希即失败。删除根目录 `upgrade.json`。

#### N2 证书上传的私钥解析分支写反 —— 实测

`internal/modules/cert/cert.go:571-575`：

```go
case strings.Contains(keyBlock.Type, "PRIVATE KEY"):
    priv, err = x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
    if err == nil {
        priv, err = x509.ParsePKCS1PrivateKey(keyBlock.Bytes)   // PKCS#8 成功后被 PKCS#1 覆盖成错误
    }
default: // RSA PRIVATE KEY —— 该分支不可达
```

用同一段逻辑实际运行的结果：

```
FAIL  RSA PKCS#1  (BEGIN RSA PRIVATE KEY)
FAIL  RSA PKCS#8  (BEGIN PRIVATE KEY, acme/openssl 默认)
FAIL  EC  PKCS#8  (BEGIN PRIVATE KEY)
OK    EC  SEC1    (BEGIN EC PRIVATE KEY)
```

`RSA PRIVATE KEY` 同样命中第二个 case（它也包含 `PRIVATE KEY` 子串），PKCS#8 解析失败后直接报错，`default` 分支永远走不到。引入于提交 `7957f548e`（2026-11-07）。

**修复**：按 PEM 类型精确分派——`"RSA PRIVATE KEY"` → PKCS#1，`"EC PRIVATE KEY"` → EC，其余 `PRIVATE KEY` → PKCS#8。

#### N3 PHP 版本号未校验即拼入 shell —— 读码

`POST /api/runtimes/php/install` 的 `version` 只做了 `binding:"required"`（`runtime.go:655-663`），随后 `installRuntime` 对带 `InstallOverride` 的语言直接放行（`:786-788`），进入 `installPHP`：

```go
"dnf module enable php:remi-"+version+" -y"                                  // :1265
"DEBIAN_FRONTEND=noninteractive apt-get ... install -y " + strings.Join(pkgs, " ")  // pkgs = "php"+version+"-fpm", …  :1240, :1272
execx.RunShell("runtime:php", 30*time.Minute, installCmd)                     // :1283
```

卸载路径同样拼接（`:1314`）。版本号会入库，所以注入的串在卸载时再执行一次。

**影响边界**：viewer 被非 GET 拦截（`auth.go:432-441`）；operator 本身有终端权限，不算提权。真正越界的是**仅授予 `runtimes` 范围的开放 API Token / MCP `install_runtime`**——文档承诺的「按模块授权」被绕过。

**修复**：入口校验 `^[0-9]{1,2}\.[0-9]{1,2}$`；包名走参数数组（`execx.Run("env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "install", "-y", pkgs...)`），不经 `RunShell`。

#### N4 viewer 可经 GET 读取应用明文凭据 —— 读码（结构体与列表接口）；其余端点为转述

`AppInst`（`appstore.go:97-114`）的 `Params` 与 `LoginPass` 都是普通 `json` 字段，`list`（`:2024-2033`）把整行原样放进 `"app": r` 返回。viewer 只拦非 GET，`GET /api/apps` 挂在 `protected` 组。

转述部分（子代理读码，本人未逐个复核）：`Params` 含安装参数原文与 `preset` 段（`wp_pass`、`db_pass` 等），所以 `credentials.go` 的 `reveal` 掩码可被绕过；同类 GET 还包括 `docker/credentials?reveal=1`、`docker/backups/:file/download`、`docker/compose?name=`、`tunnel/config`、`tunnel/retunnel/overview`（改密前返回 `admin_one_time_password`）。

**修复**：对外输出改用 DTO，剔除 `params` / `login_pass`；凭据、备份下载、配置读取类 GET 归入 `RequireAdmin`。根治仍是 REVIEW 提出的「路由默认拒绝」。

#### N5 备份恢复先删后解；含符号链接的备份无法恢复 —— 读码

`backup.go:261-279`：

```go
if err := archive.TarGzAt(ctx, "/", []string{absDir}, rollback); err != nil {
    slog.Warn("恢复前回滚点留存失败（继续恢复）", ...)     // 回滚点失败仍继续
    rollback = ""
}
if err := os.RemoveAll(dir); err != nil { ... }             // 先删在线数据
if err := archive.UnTarGz(src, tmpUnpack); err != nil { ... // 后解包，失败则数据已丢
```

而打包侧 `tar.FileInfoHeader(info, "")`（`archive.go:49`）会把符号链接写成 `TypeSymlink` 条目，解包侧 `archive.go:188-191` 一律拒绝链接条目。实例目录只要含一个软链，恢复必然在 `RemoveAll` 之后失败；回滚点里也有同一个链接，同样解不开。

**修复**：先解到临时目录并校验，再原子交换目录；回滚点失败应中止；打包时跳过链接或安全还原链接目标。

### 中

| # | 问题 | 位置 | 证据与后果 | 核实 |
|---|---|---|---|---|
| N6 | 原生应用升级失败会删掉现有安装 | `appstore.go:2574` → `:2311-2316` | `installNative` 的 `fail()` 对 `nativeDir(name)`（现有安装目录）执行 `os.RemoveAll`。升级时下载失败或服务未进 active，即抹掉正在用的二进制与数据，单元文件仍指向已删除路径 | 读码 |
| N7 | 隧道卸载 unit 名可路径穿越 | `tunnel.go:736-739`、`:150-159`、`:761-773`；`retunnel.go:103-109` | `ident` 取自 `id` 冒号后的部分，只要求子串含工具关键字；`Service: ident`；随后 `os.Remove(filepath.Join("/etc/systemd/system", unit))`。`id=system:frpc/../../systemd/system/hanyuxin.service` 通过 `HasPrefix(unit,"hanyuxin")` 检查并删掉面板自身单元 | 读码（`loadUnitDetails` 是否容忍 `systemctl cat` 失败未读） |
| N8 | `rtSafePurgeDir` 保护是精确相等 | `retunnel.go:53-83`、`:117-121`、`:207-229` | 只拒绝 `/opt/hanyuxin` 与 `/opt/hanyuxin/data` 两个值；`data_dir` 取自实例配置文件且允许绝对路径。`/opt/hanyuxin/data/certs-managed`、`/var/lib/docker`、`/home/<user>` 都能通过并在「卸载并清理」时 `RemoveAll` | 读码（`data_dir` 能否经 `tunnelConfigSave` 写入为转述） |
| N9 | host 网络模式注释掉 volumes / environment 列表项 | `advanced.go:86-94` | `svcDepth == 1` 时把服务下所有以 `- ` 开头的行都注释，包括 `volumes:`、`environment:` 的子项。数据落进匿名卷，容器重建后丢失 | 读码 |
| N10 | 执行层 64 KB 上限使「全量日志下载」与软件清单被截断 | `execx.go:16`；`docker.go:163` | `dockerContainerLogsDownload` 经 `execx.Run`，输出只保留前 64 KB。`dpkg-query -W` / `rpm -qa` 超限时同样截断，漏洞盘点漏报 | 读码（上限与调用处）；清单超限属推断 |
| N11 | 口令进入命令行，执行层日志未掩码 | `docker.go:679`；`credentials.go:261,268,445`；`execx.go:54-55` | `docker login -u … -p <密码>`、`mysql -uroot -p<pwd>`、`--data <含管理员密码的表单>`。`cmdSecretRe` 不识别 `-p 值` 与 `--data` 形态 | 转述 |
| N12 | 恶意备份包可借恢复流程以 root 写任意路径 | `backup.go:291-356` | 卷名目录取自包内容后拼进 `docker run -v <name>:/target`，包内目录名拼进 `sh -c "cp -a …"`。前提是攻击者能向备份目录放文件 | 转述 |
| N13 | IP 证书每 6 小时重签，失败通知不去重 | `cert.go:892-903` | 阈值固定 `DaysLeft < 30`；shortlived 证书约 6 天，签完即满足。失败分支每次 `notify.Send`（到期提醒分支有 7 天去重） | 读码 |
| N14 | 运行时版本号 `..` 可使失败回滚删掉整个 `runtimes` 目录 | `runtime.go:643`、`:799-808` | `dirSanitizer` 保留 `.`；只拒绝 `""` 与 `"."`，`".."` 通过 → `dir = <dataDir>/runtimes/nodejs/..` → 下载失败时 `RemoveAll(<dataDir>/runtimes)` | 读码（目录推导已确认；各语言 `Resolve` 是否接受 `".."` 未读） |
| N15 | 运行时卸载误删默认版本软链 | `runtime.go:727-733` | 卸载任意版本都 `os.Remove(/usr/local/bin/<link>)`，软链名与版本无关 | 转述 |
| N16 | 系统换源在 DEB822 格式系统上空操作却报成功 | `systemsource.go:127-136,249-285`；`mirrors.go:209` | 只改写 `deb ` 行；Ubuntu 24.04 / Debian 12 默认是 `*.sources`（`URIs:`）。`mirrorRoot` 无 `huawei` | 转述 |
| N17 | `uninstall.sh` 默认删除全部应用数据 | `scripts/uninstall.sh:17-20` | `rm -rf /opt/hanyuxin`，应用数据在其 `data/apps/` 下；容器、`hanyuxin-app-*.service`、运行时软链、swap 遗留 | 读码（脚本）；数据目录位置依据 [ARCHITECTURE.md](ARCHITECTURE.md) §5.5 |
| N18 | viewer 可导出全部审计日志 | `audit.go:333-337` | `GET /audit/export` 挂在 `protected`，处理函数内无角色判断（REVIEW 附录 A 已列，仍未修） | 读码 |
| N19 | 节点终端 WS 在组件卸载时不关闭 | `Nodes.vue:368-371` vs `:484` | `onBeforeUnmount` 只 dispose 两个图表；抽屉打开时经浏览器后退离开，节点 root shell 通道残留到服务端 15 分钟空闲断开 | 读码 |
| N20 | 终端页挂载竞态 | `Terminal.vue:433-452` | `onMounted` 是 async，`await loadHosts()` 返回前卸载，之后仍会 `openHostTab` → `connect()`，无人销毁 | 读码 |
| N21 | Android 深链无确认即添加服务器并免密登录 | `AndroidManifest.xml:29-34`；`Nav.kt:106-115` | `handleScan` 对带 `bindKey` 的二维码直接 `upsert` 并进入 `BindLogin`。任意网页可借 `hanyuxin://bind?host=<攻击者>` 让 APP 切到钓鱼面板 | 读码（`handleScan`）；深链入口到它的路径为转述 |
| N22 | Android 扫码页离开后相机不解绑 | `AuthScreens.kt:208-246` | `bindToLifecycle` 绑定到 Activity；`onDispose` 只 `analyzerExecutor.shutdown()`。全仓库 `unbindAll` 仅 `:245` 一处（进入时） | 读码 + 检索 |

### 低

| # | 问题 | 位置 | 说明 | 核实 |
|---|---|---|---|---|
| N23 | 面板升级等待期间每 3 秒弹一次错误 | `Setting.vue:723-731` | 重启中 `/setting/brand` 失败，拦截器每次弹 error，最多 40 次；循环不随卸载停止 | 读码（循环）；弹窗行为依据 `api/index.ts` 拦截器 |
| N24 | release 构建仍把 Token 前 10 位与安全入口写入 logcat | `ApiClient.kt:118,120` | 无 `BuildConfig.DEBUG` 判断（REVIEW F2，仍未修） | 读码 |
| N25 | Android 终端输出列表无上限，每帧都做 JSON 解析 | `TerminalScreen.kt:60,87-90,97` | 长会话内存持续增长；PTY 文本帧每帧构造一次异常 | 转述 |
| N26 | `app.use(Antd)` 全量注册 | `web/src/main.ts`；`vendor-antd` 1.47 MB | 模板实际只用 41 个 `a-*` 组件；占 dist 总体积 48% | 转述（体积数字与 dist 文件一致） |
| N27 | 应用源读改写无互斥；ReTunnel 控制台会话缓存无上限 | `catalog.go:138-176`；`retunnel.go:575-618` | 后台刷新与增删改并发时后写覆盖先写；缓存 key 含口令且永不淘汰 | 转述 |
| N28 | 证书上传目录名取自 `leaf.DNSNames[0]` 未校验 | `cert.go:614-615` | x509 的 dNSName 可含 `/`，可在任意目录创建三个固定文件名的文件 | 转述 |

---

## 三、REVIEW 旧条目修复状态

对 18 项逐条复核（子代理读码，关键项本人抽查了 `trusted=yes`、`exec.Command`、审计导出、会话明文、Android 日志与 `FLAG_SECURE`）。

**已修复（6）**：G4（`/api/dns` 范围已补）、D7（会话查库已缓存）、D8（共享客户端带超时）、升级检查改 POST、会话列表仅返回当前用户、dummy bcrypt。

**部分修复（6）**

| 条目 | 已修 | 仍缺 |
|---|---|---|
| E3 脚本地址 | 服务端强制 HTTPS、前端二次确认 | 后端 `runCustomScript` 无确认参数，直接调 API 即以 root 执行 |
| E4 安装脚本 | 清单改用 python3/jq 解析 | 缺 sha256 仍降级安装（见 N1）；有哈希但系统无 `sha256sum` 时两个分支都不进 |
| E5 Agent 哈希 | 远端比对 SHA256 | 期望值是面板现下载现算，不是清单下发的固定值；预取失败则跳过 |
| D4 审计列表 | 目录取配置值 | 仍 `readAll()` 后分页，全程持 `dataMu` |
| D5 节点指标 | 删节点时清理 `NodeMetric` | 未清理 `NodeMetricHourly`（`node.go:413-418`）；每条上报仍两次写库 |
| B6 令牌哈希 | API / MCP Token、绑定密钥只存哈希 | `core.Session.Token` 仍是明文主键（`core/db.go:92`） |
| C10 登录防护 | dummy bcrypt、计数定期清理、双维度 | 锁定状态仍只在内存，重启清零 |
| 桌面 `srvOpen` | 加了幂等守卫 | `w.Init` 仍每次追加含凭据的脚本 |

**未修复（6）**

| 条目 | 现状 |
|---|---|
| E1 | `dbmgr.go:262` 仍为 `deb [trusted=yes]` |
| E2 | `runtime.go` 下载运行时不校验哈希（go.dev 清单的 `SHA256` 字段解析后未使用） |
| G3 | `setting.go` 已清零；其余 9 处直接 `exec.Command`：`appstore/systemsource.go:283,306,321,343`、`appstore/scripts.go:206`、`appstore/docker.go:299`、`platform/platform_unix.go:25,36`、`cmd/agent/main.go:387`（后三处为交互式 shell，属合理例外但未注明） |
| D1 | 仪表盘仍每 3 秒轮询且无 `visibilitychange`；后端每次请求遍历全部进程取 Top N |
| F1–F4 | 自更新仍把 `apk_url` 交给浏览器、模型里没有 `sha256` 字段；logcat 日志；OkHttp 缓存键含令牌；无 `FLAG_SECURE` |
| 桌面 SSH | `remote/ssh.go` 仍 `InsecureIgnoreHostKey()`；`known_hosts.json` 不含指纹，无不一致拒绝。提交 `4328b64d` 标题中的「B3 SSH 指纹 TOFU」未覆盖此处 |

**测试**：Go 侧 11 个 `_test.go`、43 个 `func Test`；`web/` 与 `app-android/` 无任何测试，`build.gradle.kts` 无 `testImplementation`。

---

## 四、仓库与流水线

| 项 | 现状 | 核实 |
|---|---|---|
| 发布二进制入库 | `release/hanyuxin-linux-{amd64,arm64}` 共 213 MB 被跟踪；`git count-objects` → `size-pack` 476 MiB；`release/` 历史提交 36 次 | 实测 |
| 流水线里的清理 | `.cnb.yml:129` 的 `git rm --cached` 只在下次打 `panel-v*` tag 时执行，且不清理历史对象 | 读码 |
| `web/dist` 入库 | 49 个文件；`.gitignore:4` 注明是有意为之（供 `go:embed`） | 实测 |
| tag 流水线 | 不构建前端（发布包内嵌的是提交的 `web/dist`）、不跑 `go vet` / `go test`；无 Go module / npm 缓存 | 转述 |
| Makefile | `.PHONY` 漏 3 个目标；`clean` 用 `rm -rf`；`CGO_ENABLED=0 go build` 前缀写法在 Windows 不可用；`release` 依赖 4 个都带 `build-web` 的目标，`-j` 时并发写 `web/dist`；不注入版本号 | 转述 |

---

## 五、修复顺序

1. **N1、N2**：两处都是用户可见的功能失效，改动小。
2. **N3、N4、N7、N8、N18**：权限与注入类。N3/N7 各 3–5 行校验；N4 需要 DTO；做完后把 REVIEW 的「路由默认拒绝」落地，这类遗漏才会停止出现。
3. **N5、N6**：数据丢失类。两处都是「失败路径上的清理删多了」。
4. N9–N14、N19–N22。
5. 仓库：下次发版前把 `install.sh` 的地址改掉（否则 `.cnb.yml:129` 执行后回退直链 404），随后清理历史。

---

## 附：本人未复核的结论

以下来自子代理读码，正文已标「转述」，动手前请先自行确认：N11、N12、N15、N16、N25、N26、N27、N28；N4 中的具体端点清单；N8 中 `data_dir` 的写入路径；N14 中 `Resolve` 对 `".."` 的处理；N21 的深链入口；tag 流水线与 Makefile 的细节。
