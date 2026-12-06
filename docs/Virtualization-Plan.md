# 寒语馨面板虚拟化功能规划：LXC、KVM、Incus 三入口

> 状态：规划稿，需求与口径已定案（2026-12-06）｜范围：面板本体（Go 后端与 `web/`）｜不含：Android APP（azapp 分支，放 P4 另行评估）、桌面客户端
>
> 尚未动工：仓库里没有任何虚拟化代码。§3.1 是用户确认的规则，§12 的十二项细节已经定案，全文按定案口径写。
> 数字节里标「估算」的没有实测依据，真机验证后可以调整。外部事实分两级：标「已核对」的打开过原始页面，标「搜索」的只见于搜索结果，动手前要在真机验证（见 §11）。

---

## 0. 结论先行

| 项目 | 结论 |
| --- | --- |
| 可行性 | 技术上可行，面板架构没有硬伤 |
| 三个入口 | LXC（容器）、KVM（虚拟机）、Incus（容器和虚拟机） |
| 最大的现实阻碍 | KVM 要求宿主机有 `/dev/kvm`，云主机的普通实例普遍没有，门槛再高也绕不过去 |
| 最容易出事故的地方 | 网络：三个引擎和 Docker、面板防火墙都在写 iptables/nftables |
| 引擎选型 | KVM 用 libvirt，LXC 用 lxc 官方工具链，Incus 用它的 REST 接口 |
| 规模（估算） | Go 侧 7–8 千行，前端 4–5 千行。参照：`website` 模块约 2 千行，`appstore` 约 1.3 万行 |
| 顺序 | 环境检测页，然后 LXC、Incus、KVM |
| 菜单 | 单独一个分组「虚拟化」，不并入现有分组 |
| 已定案的细节 | 同装分档含等于、门槛可在设置里调整、端口转发分两步等，见 §12 |

---

## 1. 背景、目标与非目标

### 1.1 对标对象

1Panel 虚拟机模块的做法（官方文档，已核对）：

- 把 KVM/libvirt 的常用管理操作封装进面板。
- 功能分五块：虚拟机（创建、编辑、启停、重启、重命名、删除、控制台、同步）、ISO 镜像（宿主机目录、本地上传、远程 URL）、模板、网络（NAT、桥接、Macvtap）、存储池（默认目录型）。
- 首次进入要做虚拟化环境检查。硬件虚拟化未开启或内核模块不可用时，必须先在宿主机或固件层解决。
- 桥接网络只能选择宿主机已有的网桥，面板不替用户改物理网卡。
- 按版本限量：社区版 1 台、专业版 5 台、企业版不限。
- 官方的风险提示：虚拟机占用宿主机的 CPU、内存、磁盘和网络，过量分配、错误桥接或删除虚拟磁盘都可能影响宿主机和业务。

本规划沿用它的三个原则：先做环境检查、默认 NAT、不自动建网桥。

### 1.2 目标

在面板里创建和管理与宿主机隔离的运行环境，并且保证后开的入口和实例不影响服务器正常运行。

### 1.3 非目标（第一版不做）

- 热迁移、高可用、集群。
- 自动把物理网卡改成网桥。
- LXC 和 KVM 的端口转发（要写 DNAT 规则、会动防火墙）：放 P4，见 §12 第 8 条。
- 多节点：在远程节点上创建实例。Agent 通道（`ExecOnNode`）能执行命令，但控制台要新增消息类型，放到后续。
- 按用户隔离实例：见 §12 第 6 条。
- Android APP 页面：放 P4，只读列表加启停，见 §12 第 12 条。
- Windows 客户机的引导（UEFI、TPM、VirtIO 驱动盘）：保证能装，不做向导。

---

## 2. 术语

| 术语 | 含义 |
| --- | --- |
| 宿主机 | 运行面板的那台服务器 |
| 入口 | 面板里可选装的一套虚拟化能力，共三个：LXC、KVM、Incus |
| 引擎 | 入口背后真正干活的外部软件：libvirt、lxc、Incus |
| 门槛 | 宿主机配置至少要多高，这个入口才允许安装 |
| 单台上限 | 一台实例最多能分配多少 CPU、内存、磁盘 |
| 同装分档 | 按宿主机配置，一共允许安装几个入口 |
| 预留 | 宿主机里留给系统、面板和引擎本身，不分配给实例的内存 |
| KVM | Linux 内核的完整虚拟化。客户机有自己的内核，能跑 Windows |
| LXC | 系统容器。与宿主机共享内核，只能跑 Linux，比虚拟机轻 |
| Incus | LXD 的社区分支，一套接口同时管理容器和虚拟机 |
| libvirt | 管理 KVM 虚拟机的标准服务，命令行工具是 `virsh` |
| 云镜像 | 预装好系统的磁盘镜像，配合 cloud-init 注入账号后直接可用，不用装系统 |
| VNC / noVNC | 虚拟机的图形控制台协议，以及它在浏览器里的客户端 |
| NAT / 网桥 / macvtap | 实例联网的三种方式，见 §6.9 |

---

## 3. 需求规则

### 3.1 已定规则（用户确认）

| # | 规则 | 内容 |
| --- | --- | --- |
| 1 | KVM 门槛 | 宿主机至少 8 核、16G 内存、200G 硬盘 |
| 2 | LXC 门槛 | 宿主机至少 8 核、6G 内存、100G 硬盘 |
| 3 | Incus 展示条件 | 只在「官方有维护」的发行版版本上展示：Debian 13 起、Ubuntu 24.04 起的官方稳定源，见 §4.3 |
| 4 | 单台上限 | 本机配置的一半，CPU、内存、磁盘都是；三个入口通用；不可调整 |
| 5 | 同装分档 | 默认只能装 1 个入口；16 核 32G 可装 2 个；24 核 48G 可装 3 个；含等于，见 §12 第 1 条；配置越高装得越多 |
| 6 | 稳定性 | 后开的入口必须保证服务器能正常运行 |
| 7 | 自定义配置 | 门槛可在设置里调整，见 §6.12 |
| 8 | 菜单 | 单独一个分组，不并入现有分组，见 §6.5 |

### 3.2 口径（已定案）

| 项 | 口径 | 理由 |
| --- | --- | --- |
| 「核」怎么数 | 按逻辑 CPU 数 | 云主机标称的「8 核」就是 8 个 vCPU |
| 「内存」怎么算 | 门槛按总内存 | 简单、可预期；分配时另有预留规则（§6.10） |
| 「硬盘」怎么算 | 门槛按存储目录所在分区的剩余空间；单台磁盘上限按分区总容量的一半 | 200G 的盘用了 150G 不该通过；按剩余空间算上限，会随别的实例占用而缩水 |
| 「大于」还是「大于等于」 | 大于等于 | 16 核 32G、24 核 48G 是常见的云规格（如 AWS c5.4xlarge、c5.6xlarge），按字面的「大于」它们反而要少装一个 |
| 分档公式 | 每多一个入口多 8 核 16G，见 §6.3 | 正好复现两个已知点，以后入口再多也能延伸 |
| LXC 的那组数字 | 读作宿主机门槛 | 单台上限已经统一成「一半」，不需要另一组上限 |
| Incus 的门槛 | 按实例类型走：安装入口按 LXC 门槛；入口内创建虚拟机按 KVM 门槛，并要求 `/dev/kvm` | Incus 同时提供两种实例，一个数字管不了 |
| 门槛只是必要条件 | 上面再叠能力检测：KVM 要能打开 `/dev/kvm`，LXC 要内核支持用户命名空间和 cgroup | 8 核 16G 的云主机会大量出现「过了门槛但开不了 KVM」 |
| 门槛下调的下限 | 默认值的一半，见 §6.12 | 避免把服务器拖垮，又保留调整空间 |
| 预留的默认值 | 基础预留加每个入口的固定开销，见 §6.10 | 「后开的入口必须保证服务器正常运行」的落点 |

### 3.3 算例

按 §3.1 和 §3.2：

| 宿主机 | KVM | LXC | Incus | 可装入口数 | 单台上限 |
| --- | --- | --- | --- | --- | --- |
| 8 核 8G 100G（云主机） | 不达标（内存），且通常没有 `/dev/kvm` | 可用 | 视系统版本，只能开容器 | 1 | 4 核 4G 50G |
| 8 核 16G 200G | 有 `/dev/kvm` 才可用 | 可用 | 视系统版本 | 1 | 4 核 8G 100G |
| 16 核 32G 500G（裸金属） | 可用 | 可用 | 视系统版本 | 2 | 8 核 16G 250G |
| 24 核 48G 1T（裸金属） | 可用 | 可用 | 视系统版本 | 3 | 12 核 24G 500G |

---

## 4. 三个入口的分工与选型

### 4.1 分工

| 入口 | 能开什么 | 出现条件 | 控制台 | 能用的系统 |
| --- | --- | --- | --- | --- |
| LXC | 容器 | Debian/Ubuntu，达到 LXC 门槛 | 文本控制台 | Debian、Ubuntu |
| KVM | 虚拟机，含用 ISO 装 Windows | Debian/Ubuntu/RHEL 系，达到 KVM 门槛且有 `/dev/kvm` | VNC 和串口 | Debian、Ubuntu、RHEL 系 |
| Incus | 容器和虚拟机，都从镜像创建 | Debian 13 起、Ubuntu 24.04 起，达到 LXC 门槛 | 文本和串口 | Debian 13 起、Ubuntu 24.04 起 |

LXC 的适用面最大，普通云主机就能用。KVM 只适用于物理机、裸金属，或少数开放嵌套虚拟化的云。

### 4.2 引擎选型

| 引擎 | 面板怎么调它 | 依赖从哪来 | 好处 | 代价 |
| --- | --- | --- | --- | --- |
| libvirt（KVM） | 包装 `virsh`、`virt-install`、`qemu-img` 命令行 | 各发行版自带 | 浏览器图形控制台成熟（VNC 配 noVNC）；能做 ISO 安装；可调项最全 | 命令行拿不到事件，状态要轮询；要解析 XML |
| lxc 工具链（LXC） | 包装 `lxc-create`、`lxc-start` 等命令行 | Debian/Ubuntu 自带 | 很轻，只多一个 dnsmasq | 镜像、磁盘配额、快照都要自己写 |
| Incus | REST 接口，走本机 unix socket | Debian 13、Ubuntu 24.04 起的官方源 | 镜像仓库、配额、快照、事件流、按项目隔离、端口转发都是现成的；纯 Go 就能调 | 守护进程更重；虚拟机图形控制台没有浏览器方案 |

三个入口各用各的引擎，不整体换成 Incus。理由：

- libvirt 和 lxc 都是发行版自带包，安装可以走软件商店现有的 apt/dnf 链路，符合面板轻量的定位。
- 面板现在接 Docker 就是直接调 `docker` 命令行，做法一致。
- 浏览器控制台只有 libvirt 这条路成熟。Incus 官方文档写明虚拟机的图形控制台需要 SPICE 客户端（`remote-viewer` 或 `spicy`），没有给出浏览器方案（已核对）。

Incus 入口的边界：只做从镜像创建，加上文本和串口控制台。ISO 安装和图形控制台走 KVM 入口。

### 4.3 Incus 的展示条件

- **展示**：按发行版白名单，Debian 13 起、Ubuntu 24.04 起，用「大于等于」比较，新版本自动通过。RHEL 系和更老的系统不显示。白名单不可调整，它取决于事实而不是偏好。
- **安装**：安装时再确认官方源里确实有这个包，而且候选包来自当前系统代号的稳定套件。
- **按代号判断，不按仓库地址**：国内用户用的是镜像站，地址不是官方的，内容是官方仓库的镜像。
- **backports 不算。**
- **「官方有维护」按「发行版官方稳定源自带」算**（§12 第 4 条）。Ubuntu 的 Incus 在 universe 组件里，普通 Ubuntu 的 universe 包没有 Canonical 提供的安全更新，Ubuntu Pro 才有，维护来自上游，6.0 LTS 上游支持 5 年（已核对，来源见附录）。这一点写在入口卡片上。

---

## 5. 面板现状盘点

以下为 2026-12-06 读代码所得。

### 5.1 可以直接复用

| 能力 | 位置 | 对虚拟化的意义 |
| --- | --- | --- |
| 命令执行层 | `internal/execx` | 固定 argv、超时、进程组终止、日志脱敏。包 `virsh` 和现在包 `docker` 是同一种做法 |
| 运行身份 | `deploy/hanyuxin.service`、`scripts/install.sh` | 以 root 运行，直接用系统级 libvirt，不用额外配权限 |
| WebSocket 终端桥 | `internal/modules/term` | 同源校验，握手处限角色，输入留痕。文本控制台可以照搬 |
| 终端执行权限 | `internal/auth/apitoken.go` 的 `RequireExecution` | admin 或 operator，且凭据不是只读。控制台直接复用 |
| 模块套路 | `New`、`Start`、`Register(protected, protectedRW, protectedAdmin)` | 新模块照抄，权限分组自动获得 |
| 审计 | `internal/audit` | 写操作自动留痕 |
| 设置项 | `internal/core/db.go` 的 `KXxx` 常量 | 自定义门槛存一条 JSON 设置即可 |
| 发行版识别 | `internal/modules/appstore/systemsource.go` 的 `osInfo` | 返回发行版 ID 和版本号，Incus 白名单直接用 |
| 主机指标 | `internal/modules/dashboard` | 已在用 gopsutil，核数、内存、磁盘余量各一个调用 |
| 软件安装链路 | `internal/modules/appstore` | apt/dnf 安装、镜像源、dpkg 锁处理都是现成的 |
| 大文件上传 | `internal/modules/filem` 的分片上传 | ISO 上传可以借用 |
| 异步任务先例 | `internal/modules/vulnscan/fix.go` | 内存状态加日志文件，可照此做长任务 |
| 导航与功能开关 | `web/src/app/shell/nav.ts`、`web/src/pages/Setting/AccountTab.tsx` | 新增分组会自动进入「侧边栏功能开关」，不需要另外登记 |
| 前端 | React 19 + HeroUI v3，懒加载路由，`t()` 多语言，kit 封装层 | 新增一页的路径清晰 |

### 5.2 约束

| 约束 | 位置 | 影响 |
| --- | --- | --- |
| 纯 Go 构建，`CGO_ENABLED=0` | `Makefile` | 用不了 libvirt 的 Go 绑定，只能包命令行 |
| 命令输出上限 64KB，超时杀整个进程组 | `internal/execx` | `virsh` 的输出够用；ISO 下载这类长任务必须另走异步 |
| 面板进程 `GOMEMLIMIT=64MiB` | `scripts/install.sh` | ISO 下载、上传、VNC 转发必须流式处理，不能进内存 |
| 禁止被嵌套 | `cmd/server/main.go` 的 `securityHeaders` | 下发 `X-Frame-Options: DENY` 和 `frame-ancestors 'none'`，嵌不了 Cockpit 之类的现成控制台，VNC 客户端必须自带 |
| 审计只记写操作 | `internal/audit` | 控制台是 GET 握手，不在审计里，会话要单独记日志 |
| Agent 协议只有 JSON 文本帧 | `internal/modules/node`、`cmd/agent` | 远程节点的图形控制台要新增消息类型 |
| 防火墙模块 | `internal/modules/firewall` | 规则模型是「宿主机端口放行」，表达不了转发给实例的端口；firewalld 后端每改一条规则就 `firewall-cmd --reload` |
| 没有通用任务框架 | 各模块各写各的 | 长任务要自己做异步和进度 |
| React 迁移 S7 未完成 | `docs/HeroUI-React-Migration-Plan.md` | 迁移规划自己写了「迁移期间暂停大块 UI 新功能」 |

---

## 6. 总体设计

### 6.1 模块与目录

```text
internal/modules/virt/
  virt.go          Module：New / Start / Register
  gate.go          环境检测：门槛、能力、同装分档；核心是纯函数，便于单测
  quota.go         单台上限、预留、可分配内存
  engine.go        引擎接口定义
  engine_kvm.go    libvirt：virsh / virt-install / qemu-img
  engine_lxc.go    lxc 工具链
  engine_incus.go  Incus REST
  images.go        ISO、云镜像、模板
  network.go       端口转发
  tasks.go         异步任务与进度
  console.go       WebSocket：文本控制台、VNC 转发

web/src/pages/Virtualization/
  useVirtualizationModel.ts
  index.tsx
  EngineCards.tsx / CreateDialog.tsx / ConsoleDrawer.tsx
```

引擎接口草案。三个引擎各自实现，页面和 API 只面对这个接口：

```go
type Engine interface {
    Kind() string                                 // lxc | kvm | incus
    Capabilities() Caps                           // 能否开容器、虚拟机，有无图形控制台，能否端口转发
    Check() (Report, error)                       // 门槛与能力检测
    Install(ctx context.Context, t *Task) error   // 安装依赖
    Uninstall(ctx context.Context, t *Task) error
    List(ctx context.Context) ([]Instance, error) // 从引擎同步实例
    Create(ctx context.Context, spec Spec, t *Task) (Instance, error)
    Power(ctx context.Context, name, action string) error
    Remove(ctx context.Context, name string, disks bool) error
    ConsoleTarget(name string) (Target, error)    // 文本控制台命令，或 VNC 端口
}
```

### 6.2 数据模型

| 模型 | 关键字段 | 说明 |
| --- | --- | --- |
| `VirtEngine` | `kind`、`state`、`version`、`installed_at` | 已安装的入口。状态含未装、安装中、已装、失败 |
| `VirtInstance` | `engine`、`type`、`name`、`uuid`、`vcpu`、`memory_mb`、`disk_gb`、`status`、`ips`、`os` | 实例。三个入口的实例合并成一张表、一个列表 |
| `VirtForward` | `instance_id`、`listen_port`、`target_port`、`protocol` | 端口转发（仅 Incus 入口） |
| `VirtImage` | `kind`（iso、云镜像、模板）、`os`、`arch`、`size`、`path`、`sha256`、`source` | 镜像 |
| `VirtTask` | `action`、`target`、`state`、`progress`、`log_path`、`error` | 安装、创建、下载等长任务 |
| 设置项 `virt_cfg_json` | 各入口门槛、同装分档、预留、存储目录 | 见 §6.12 |

### 6.3 环境检测与门槛

- **输入**：逻辑 CPU 数、总内存、存储目录所在分区的总容量和剩余空间、发行版 ID 与版本号、架构。
- **能力检测**：
  - KVM：以读写方式打开 `/dev/kvm`。
  - LXC：用户命名空间可用、cgroup 已挂载、`/etc/subuid` 与 `/etc/subgid` 存在。
  - Incus：发行版在白名单内，且官方源里有候选包。
- **同装分档**：`min(3, 核数÷8 向下取整, 内存G÷16 向下取整)`。结果为 0 但达到 LXC 门槛时记为 1。式子里的 8 和 16 取自设置，见 §6.12。
- **三处落地**：
  1. 检测接口返回逐项的通过或失败，前端据此显示或隐藏入口，并说明哪一项不达标。
  2. 模块路由组挂中间件，不达标直接拒绝，防止绕过前端。
  3. 安装第二个、第三个入口之前，再做一次预留检查（§6.10）。
- **时机**：每次打开页面时重算并短缓存。云主机可以升配后重启，不能只在面板启动时算一次。

### 6.4 API 草案

| 方法与路径 | 权限组 | 说明 |
| --- | --- | --- |
| `GET /api/virt/check` | protected | 环境检测报告：三个入口的门槛、能力、可装数量、已装数量 |
| `POST /api/virt/engines/:kind/install`、`/uninstall` | protectedAdmin | 安装、卸载入口 |
| `POST /api/virt/sync` | protectedRW | 从引擎同步实例状态 |
| `GET /api/virt/instances` | protected | 实例列表，可按入口筛选 |
| `POST /api/virt/instances` | protectedRW | 创建，服务端校验单台上限 |
| `POST /api/virt/instances/:id/start`、`/stop`、`/restart`、`/force-stop`、`/resize` | protectedRW | 电源操作与调整规格 |
| `DELETE /api/virt/instances/:id` | protectedAdmin | 删除，带「是否删磁盘」，两段确认 |
| `GET /api/virt/instances/:id/metrics` | protected | CPU、内存、磁盘、网络 |
| `GET`、`POST`、`DELETE /api/virt/instances/:id/forwards` | protected、protectedRW、protectedRW | 端口转发（P2，仅 Incus 入口） |
| `GET /api/virt/images` | protected | 镜像列表 |
| `POST /api/virt/images` | protectedRW | 上传，或从 URL 拉取 |
| `DELETE /api/virt/images/:id` | protectedAdmin | 删除镜像 |
| `GET /api/virt/tasks/:id`、`/log` | protected | 任务进度与日志 |
| `GET`、`PUT /api/virt/config` | protected、protectedAdmin | 自定义门槛 |
| `GET /api/ws/virt/console/:id` | 终端执行权限 | 文本控制台 |
| `GET /api/ws/virt/vnc/:id` | 终端执行权限 | VNC 控制台 |

两个 WebSocket 握手都是 GET，要像节点终端那样显式限角色。

### 6.5 前端页面

- **菜单单独成一个分组**（用户指定）。在 `web/src/app/shell/nav.ts` 的 `allNavGroups` 里新增一组：

  | 项 | 值 |
  | --- | --- |
  | 分组名 | 虚拟化（英文 `Virtualization`） |
  | 第一个页面 | 虚拟机与容器（英文 `VMs & Containers`） |
  | 路径 | `/virtualization` |
  | 位置 | 「站点与服务」之后、「系统运维」之前 |

  分组下以后可以再放「镜像」「网络」等页面，所以页面名不与分组名重复。
- **功能开关**：「侧边栏功能开关」的列表直接取自 `allNavGroups`，新页面自动出现在里面，后端存路由路径（`ui_nav_hidden_json`）。页面被隐藏时，`filterNav` 会丢掉空分组，整个分组随之消失。
- **手机端导航**：`mobileNavItems` 是固定清单，不放虚拟化。
- **页面结构**：
  1. 顶部摘要：当前配置、可装入口数、已装入口数、已分配与物理容量。
  2. 入口卡片三张：各自的门槛与能力检测结果、安装或卸载按钮。不满足条件的入口灰显，并写明差在哪。
  3. 实例列表：三个入口合并，一列标明入口和类型。
  4. 设置入口：门槛调整放在页内的「设置」弹窗，不占菜单。
- **页面范式**：沿用现有约定。`useVirtualizationModel.ts` 管状态与动作，`index.tsx` 只渲染；弹窗和表格用 kit 的 `Dialog`、`DataTable`、`FormField`、`NumberField`。
- **创建向导**：HeroUI 免费版没有 Stepper，用 `Segmented` 自己拼步骤。
- **角色可见性**：分组对三种角色都显示。viewer 只读；创建和电源操作要 operator；安装、卸载、删除实例、改门槛要 admin；控制台要终端执行权限。
- **控制台代码**：noVNC 打包成独立的懒加载 chunk，不进首屏。
- **文案**：全部经 `t()`，英文词典同步补。

### 6.6 创建流程（按入口）

| 入口 | 步骤 | 特点 |
| --- | --- | --- |
| LXC | `lxc-create -t download` 拉发行版模板；写入 cgroup 上限；挂到 lxc-net 的网桥，或已有的网桥 | 不用装系统，分钟级。模板支持换镜像源（搜索） |
| KVM（云镜像） | `qemu-img` 建磁盘；生成 cloud-init 种子盘注入账号；`virt-install --import` | 不需要 ISO 和 VNC |
| KVM（ISO） | `virt-install --cdrom`，从 VNC 控制台装系统 | 装 Windows 走这条路 |
| Incus | `POST /1.0/instances`，类型选容器或虚拟机，规格写在 `limits.cpu`、`limits.memory` 和根盘的 `size` | 接口自带配额 |

- **参数校验**：实例名、路径、磁盘大小都过白名单；命令一律走固定 argv，不经 shell。
- **长任务**：创建和 ISO 下载都走任务表，前端轮询进度。
- **面板重启不影响实例**：KVM 的 qemu 进程由 libvirtd 托管，LXC 容器由 lxc 自己守护，Incus 实例由 incusd 托管，都不是面板的子进程。

### 6.7 控制台

- **文本控制台**：KVM 用 `virsh console`，LXC 用 `lxc-console`，Incus 用它的控制台 WebSocket。复用 term 模块的桥接方式，输入留痕。
- **VNC**：libvirt 的图形设备只监听 `127.0.0.1`。面板用 `virsh vncdisplay` 取端口，在浏览器 WebSocket 和本机 VNC 端口之间转发。
- **安全**：控制台等同于物理接触机器，权限与终端同级。会话的开始、结束、来源 IP 单独记日志。画面是像素流，不记录输入。
- **VNC 不设密码**：只监听本机，访问受面板会话控制。

### 6.8 磁盘与存储

- **存储目录可配置**：云主机常见「小系统盘 + 大数据盘」，门槛和容量都按存储目录所在的分区算。三个引擎各有自己的存储位置设置，由面板的一个设置项统一下发。
- **单台磁盘上限**：
  - KVM：qcow2 磁盘文件，虚拟大小就是上限，薄分配。
  - LXC：纯目录型的根文件系统没有配额，100G 的上限落不了地。每台容器用一个镜像文件做根盘（LXC 支持 `loop:` 后端，稀疏文件不预占空间，搜索）。
  - Incus：取决于存储池后端。btrfs、zfs、lvm 天然支持配额；目录型后端对容器的配额支持有限，待核实。
- **薄分配的风险**：所有实例的虚拟容量加起来可能超过物理容量，写满会连带宿主机。页面显示「已分配 / 物理容量」，并建议存储目录放在独立的数据盘上。

### 6.9 网络

- **默认 NAT**：三个引擎各带一张默认网桥。libvirt 是 192.168.122.0/24，lxc-net 是 10.0.3.0/24，Incus 自动在 10.x.x.x 里挑一个网段。实例能出网，外部默认进不来。
- **端口转发分两步**（§12 第 8 条）：
  - Incus 入口在 P2 就做，用它自带的 proxy 设备。由 incusd 自己监听宿主机端口再转进实例，不写防火墙规则。
  - LXC 和 KVM 要写 DNAT 规则，会动防火墙，放 P4，并以 §9 的 R2 在真机上测过为前提。面板防火墙的规则模型是「宿主机端口放行」，转发流量走的是另一条链，到时候要新增一种规则。
- **没有端口转发时的三条路**：HTTP 服务走面板的网站反代；SSH 走面板的 SSH 终端（宿主机能直接访问 NAT 实例）；有现成网桥的机器，把实例直接挂到网桥或 macvtap 上。
- **网桥**：只让用户选择宿主机已有的网桥，不自动创建。把物理网卡改成网桥配错，就是服务器失联。
- **macvtap**：KVM 可选。实例直接拿到局域网 IP，但宿主机自己访问不到它。
- **同装多个入口的代价**：每多一个入口，就多一套网络、一个 dnsmasq、一方在写 iptables。页面上要明确提示，建议只装一个。

### 6.10 预留与总和

「一半」只管住了单台，没管住总和：16G 的宿主机上建四台 8G 的虚拟机，每台都合规，加起来是 32G。

- **预留内存 = 基础预留 + 每个已装入口的固定开销**。
  - 基础预留 = `max(4G, 总内存的 10%)`，向上取整到整 GB。覆盖系统、面板、面板托管的常规服务，以及 Docker 守护进程本身。
  - 入口固定开销（估算）：libvirt 0.5G，lxc 0.25G，Incus 1G。Incus 守护进程比另外两个重。
  - 可分配内存 = 总内存 − 预留。例：16G 的宿主机只装 KVM，预留 4.5G，可分配 11.5G，一台 8G 的虚拟机能启动，两台不能。
- **Docker 里跑的应用**不受本功能约束，占用由用户自己负责。
- **装入口之前**：从第二个入口起，装上之后预留之外至少还要剩 2G 可分配，否则拒绝安装，并说明差多少。第一个入口不做这条检查，门槛已经管住了。这是「后开的入口必须保证服务器正常运行」的落点。
- **启动实例时**：KVM 和 Incus 虚拟机的内存是实占的，运行中虚拟机的内存之和超过可分配部分就拒绝启动。LXC 和 Incus 容器的内存只是上限、不预占，只提示。
- **CPU 和磁盘**：允许超分，页面提示。

### 6.11 异步任务与状态同步

- **任务**：照漏洞修复任务的做法，内存状态加日志文件，保留最近若干个。
- **ISO 下载**：流式写盘、断点续传、可取消。
- **状态同步**：
  - KVM：轮询 `virsh list --all`，另给手动「同步」按钮。实例在内部自己关机，面板不会立刻知道。
  - LXC：轮询 `lxc-info`。
  - Incus：订阅事件流，状态实时。

### 6.12 自定义配置

「自定义配置」指定的是门槛可在设置里调整。实例规格自选是创建向导本来就有的。

- **存放**：设置项 `virt_cfg_json`，仅 admin 可改，带「恢复默认」。入口在页内的「设置」弹窗。
- **默认值与下限**：

  | 项 | 默认 | 下限 |
  | --- | --- | --- |
  | KVM 门槛 | 8 核、16G、200G | 4 核、8G、100G |
  | LXC 门槛 | 8 核、6G、100G | 4 核、3G、50G |
  | 每个入口占用（同装分档） | 8 核、16G | 4 核、8G |
  | 基础预留的固定部分 | 4G | 2G |
  | 入口固定开销 | libvirt 0.5G、lxc 0.25G、Incus 1G | 0 |

- **下限的规则**：门槛类是默认值的一半。门槛类可以调高也可以调低到下限；固定开销放在高级设置里。
- **不可调整**：单台上限「一半」；Incus 的发行版白名单。
- **调低之后**：已经超出的部分只提示，不拦截。
- **调高之后**：已装的入口和已有的实例不受影响，新的安装和创建按新门槛执行。
- **保存时校验**：不低于下限，数值合法。

---

## 7. 实施阶段

| 阶段 | 范围 | 验收 |
| --- | --- | --- |
| P0 环境检测页 | 只读。新分组下的第一页：三张入口卡片（门槛、能力、可装数量）；设置弹窗里的门槛调整 | 门槛、分档、预留的单测全绿；在一台云主机和一台物理机上结果符合预期 |
| P1 LXC | 安装入口；创建、启停、重启、删除；单台上限；文本控制台；同步；网络默认 NAT，可选已有网桥 | 8 核 6G 的机器上建容器并从控制台登录；规格超过一半被拒 |
| P2 Incus | 容器与虚拟机从镜像创建；控制台；事件同步；端口转发（proxy 设备） | Debian 13 或 Ubuntu 24.04 上各建一台容器和一台虚拟机；从宿主机端口访问到容器里的服务 |
| P3 KVM | 云镜像创建；串口和 VNC 控制台；ISO 上传与 URL 拉取；ISO 安装；可选已有网桥或 macvtap | 装一台 Linux 和一台 Windows；面板重启后虚拟机仍在运行 |
| P4 后续 | LXC 和 KVM 的端口转发、快照与备份、模板克隆、多节点、APP 只读页 | 另行规划 |

每个阶段独立发版。P0 很小，却直接回答「我的机器哪些能用」，所以放在最前。

**开工时机**（§12 第 11 条）：P0 只读、改动小，可以随时做；P1 起等 React 迁移 S7 回归完成。实际动工以指令为准。

---

## 8. 测试与验收

### 8.1 单测

- **门槛与分档**：表驱动，覆盖 §3.3 的四种机器，再加上每种资源的边界值（7 核、8 核、15G、16G、16 核 32G、24 核 48G）。
- **单台上限**：奇数核、非整数 GB、降配后上限变化。
- **预留与总和**：基础预留的取整、固定开销的累加、装第二个入口被拒、启动虚拟机被拒、容器只提示。
- **自定义配置**：保存低于下限的值被拒；调低后已有超额只提示；恢复默认。
- **前端**：用 `renderHook` 测 model hook，沿用 `docs/HeroUI-React-Migration-Plan.md` §7 的约定。另测页面被功能开关隐藏后分组消失。

### 8.2 真机矩阵

| 维度 | 取值 |
| --- | --- |
| 系统 | Debian 12、Debian 13、Ubuntu 22.04、Ubuntu 24.04，RHEL 系至少一种 |
| 防火墙 | ufw、firewalld |
| 宿主机类型 | 一台普通云主机（预期 KVM 不可用），一台物理机或裸金属 |
| 入口组合 | 单装三种各一次；LXC 加 Incus；三个同装 |
| 端口转发 | Incus 的 proxy 设备（P2）；LXC 和 KVM 的 DNAT 版本（P4） |

### 8.3 不变量清单

- [ ] 门槛不足时后端拒绝，改前端参数也绕不过
- [ ] 不满足条件的入口不显示；显示的入口写明每一项检测结果
- [ ] 任何实例的规格都不超过宿主机的一半
- [ ] 运行中虚拟机的内存之和不超过「总内存减预留」
- [ ] 面板重启、停止、崩溃都不影响运行中的实例
- [ ] 所有长任务都能在页面上看到进度，失败有完整日志
- [ ] 控制台会话有日志；viewer 打不开任何控制台
- [ ] 删除实例必须两段确认，「是否删磁盘」默认不删
- [ ] 入口里还有实例时不允许卸载入口
- [ ] ISO 下载、上传、VNC 转发期间，面板进程内存不随文件大小增长
- [ ] 门槛改不到下限以下；单台上限「一半」和 Incus 白名单改不了
- [ ] 菜单是独立分组，页面被功能开关隐藏后分组消失
- [ ] 新增文案全部过 `t()`，英文词典同步

---

## 9. 风险登记

| # | 风险 | 应对 |
| --- | --- | --- |
| R1 | KVM 的适用面小：云主机普遍没有 `/dev/kvm` | 环境检测说清楚原因；LXC 入口覆盖普通云主机 |
| R2 | 防火墙：面板改规则时的 `firewall-cmd --reload` 可能冲掉 Docker、libvirt、lxc-net、Incus 的转发规则 | 放开第二个入口之前，必须在 firewalld 真机上测过；必要时调整防火墙模块的 reload 策略。LXC 和 KVM 的端口转发以此为前提 |
| R3 | LXC 磁盘上限落不了地 | 镜像文件做根盘；P1 开工前先在真机验证 |
| R4 | 网络配错导致服务器失联 | 只选已有网桥，不自动创建；默认 NAT |
| R5 | 引擎版本差异：各发行版的 libvirt 版本不同，LXC 5.x 与 6.x 的命令形态可能不同（搜索） | 每个引擎写版本探测；矩阵覆盖最老和最新的系统 |
| R6 | dnsmasq 冲突：libvirt、lxc-net 各带一个，可能与宿主机已有的 dnsmasq 或云 VPC 的 DNS 冲突 | 安装前检测 53 端口和网段占用 |
| R7 | 面板内存上限 64MiB，大文件进了内存就会失控 | 下载、上传、转发一律流式；写进不变量清单 |
| R8 | 控制台等同于物理接触机器 | 与终端同级权限；会话记日志 |
| R9 | ISO 很大，下载慢，国内可达性差 | 断点续传、可取消、接镜像站 |
| R10 | 宿主机降配后已装入口超额 | 不自动卸载，只禁止新建并提示 |
| R11 | 三个引擎同装互相干扰 | 同装分档已经限制了数量；页面提示建议只装一个 |
| R12 | 与 React 迁移 S7 回归互相踩 | P1 等 S7 完成后开工；P0 只读不受影响 |
| R13 | LXC 与 Incus 在 RHEL 系没有官方包 | 两个入口在 RHEL 系不显示 |
| R14 | Windows 客户机依赖图形控制台和 VirtIO 驱动 | 归入 P3 的 KVM 入口，不做引导，只保证能用 |
| R15 | 预留的固定开销是估算值，与实际占用有出入 | 真机实测后调整；放在高级设置里可改 |

---

## 10. 实现注意事项（面板既有约定）

来自代码和以往的经验，写代码时容易踩：

- gin 同一路径位置的参数名必须一致，`:id` 与 `:kind` 混用会 panic。
- admin 组的前缀是 `/api` 而不是 `/api/admin`，在 admin 组注册路由要带完整路径。
- 所有外部命令走 `execx`，固定 argv，不经 shell；实例名、路径先过正则白名单。
- 调 `virsh` 显式带 `-c qemu:///system`，不要依赖环境变量。
- `virt-install` 加 `--noautoconsole` 立即返回，不要让安装过程成为面板的常驻子进程。
- WebSocket 握手是 GET，中间件不会自动限角色，要在注册处显式加。
- 结构体加 json tag，否则下划线字段绑定不上。
- 新导航分组只加在 `allNavGroups` 里；仪表盘与系统设置不可隐藏由后端强制，新页面不在这条规则内。
- 提交前确认 `git config user.email` 为 `git@hanyuxin.cn`。发版后 tag 流水线会往 main 推 release 提交，推送前先 fetch 再 rebase。
- 不要并行开多个后台代理，这个账号会触发限流。

---

## 11. 动手前必须核实的外部事实

以下几条只见于搜索结果或凭印象，没能打开原始页面：

1. Debian 13 官方源自带 Incus 6.0 LTS。
2. RHEL 系没有官方支持的 LXC 包和 Incus 包。
3. LXC 的 `loop:` 根盘后端的写法和限制。
4. LXC 下载模板的 `--server` 换源选项，以及清华、中科大镜像的实际路径。
5. LXC 5.x 与 6.x 的命令形态差异。
6. Incus 目录型存储池对容器的配额支持。
7. Incus 控制台 WebSocket 的帧格式。
8. Incus 的 proxy 设备的用法与限制（监听地址、性能、对虚拟机的要求）。
9. 各引擎守护进程的实际内存占用，用来校准 §6.10 的固定开销。

第 3、4、5 条在 P1 开工第一天验证；第 6、7、8 条在 P2 开工时验证；第 9 条在 P0 的真机验收时顺便测。

---

## 12. 已定案的决策

原先的十二项待确认问题，除第 10 项的菜单位置由你指定外，其余十一项按你的授权定案如下。

1. **同装分档的边界：包含等于**。16 核 32G 可装 2 个，24 核 48G 可装 3 个。它们是常见的云规格，按字面的「大于」反而要少装一个。
2. **「自定义配置」指门槛可在设置里调整**。实例规格自选是创建向导本来就有的。可调项和下限见 §6.12。
3. **Incus 的门槛按实例类型走**。安装 Incus 入口按 LXC 门槛；入口内创建虚拟机再按 KVM 门槛逐项检查，并要求 `/dev/kvm`。
4. **「官方有维护」按「发行版官方稳定源自带」算**。Debian 13 起、Ubuntu 24.04 起都算。Ubuntu 的 Incus 在 universe 组件、普通 Ubuntu 没有 Canonical 的安全更新，这一点在入口卡片上写明。排除 Ubuntu 的话，Incus 基本只剩 Debian 13 能用。
5. **LXC 的「8 核 6G 100G」是宿主机门槛**。单台上限已经统一成「一半」，不需要另一组上限。
6. **「分配」按自己划分资源开机器算**。第一版不做按用户隔离实例。以后需要的话，Incus 自带按项目隔离的功能，是成本最低的入口。
7. **预留的默认值**（估算，可调）：
   - 基础预留 = `max(4G, 总内存的 10%)`，向上取整到整 GB。
   - 每个已装入口的固定开销：libvirt 0.5G，lxc 0.25G，Incus 1G。
   - 从第二个入口起，装上之后预留之外至少还要剩 2G 可分配，否则拒绝安装。
   - 门槛下调的下限是默认值的一半，见 §6.12。
8. **端口转发分两步**。Incus 入口在 P2 就做，用它自带的 proxy 设备，不写防火墙规则。LXC 和 KVM 的端口转发要写 DNAT 规则、会动防火墙，放 P4，并以 §9 的 R2 在真机上测过为前提。
9. **入口数量上限固定为 3**，有新入口再放开。
10. **菜单单独成一个分组**（你指定）。分组名「虚拟化」，第一个页面叫「虚拟机与容器」，路径 `/virtualization`，位置在「站点与服务」之后、「系统运维」之前。细节见 §6.5。
11. **开工时机**。P0 只读、改动小，可以随时做；P1 起等 React 迁移 S7 回归完成。实际动工以指令为准。
12. **APP 放到 P4**。范围是只读的实例列表加启停，不含控制台。

---

## 附：参考来源

- 1Panel 官方文档，虚拟机：https://docs.fit2cloud.com/1panel/user_manual/enterprise/vm
- 1Panel 虚拟机管理产品页：https://1panel.cn/virtual-machine.html
- Incus 官方文档，访问实例控制台：https://linuxcontainers.org/incus/docs/main/howto/instances_console
- Incus and Ubuntu 24.04 LTS（Stéphane Graber）：https://stgraber.org/2024/04/29/incus-and-ubuntu-24-04-lts/
- Debian 13 的 incus 包：https://packages.debian.org/source/trixie/incus
- Ubuntu 24.04 的 incus 包：https://launchpad.net/ubuntu/noble/amd64/incus
- Incus 社区讨论，RHEL 有无安装包：https://discuss.linuxcontainers.org/t/is-there-an-incus-package-for-rhel-or-amazon-linux/19125
- RHEL 8.0 发行说明，容器的显著变化：https://docs.redhat.com/en/documentation/red_hat_enterprise_linux/8/html/8.0_release_notes/notable_changes_to_containers
- LXC 官方手册，lxc.container.conf：https://linuxcontainers.org/lxc/manpages/man5/lxc.container.conf.5.html
- lxc-create 手册：https://manpages.ubuntu.com/manpages/bionic/man1/lxc-create.1.html
- LXC 镜像站：https://images.linuxcontainers.org

## 附：宿主机自查命令

在目标服务器上执行，只读，几秒出结果：

```bash
systemd-detect-virt; (exec 3<>/dev/kvm) && echo KVM_OK || echo KVM_UNAVAILABLE; grep -Ec '(vmx|svm)' /proc/cpuinfo; free -h; df -h /var/lib
```

- 第一行是宿主机自身的虚拟化类型。`none` 表示物理机；`lxc` 或 `openvz` 表示是容器，KVM 肯定用不了，LXC 多半也不行，以检测结果为准；`kvm` 说明本身就在云虚拟机里，能否嵌套看下一项。
- `KVM_UNAVAILABLE` 就是做不了 KVM。云主机里 CPU 标志可能存在但设备仍不可用，以设备能否打开为准。
