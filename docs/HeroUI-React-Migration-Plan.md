# 寒语馨面板 Web UI 重构规划：Vue 3 → React 19 + HeroUI v3

> 状态：规划稿（2026-12-05）｜范围：`web/`（main 分支）｜不含：Go 后端、API、Android APP（azapp 分支）、桌面客户端 Go 代码
>
> 文中所有数字均为 2026-12-05 在本仓库与官方文档/npmmirror 实测，标注「估算」的除外。

---

## 0. 结论先行

| 项目 | 结论 |
| --- | --- |
| 目标栈 | React 19 + TypeScript + Vite 8 + **HeroUI v3**（`@heroui/react` + `@heroui/styles`）+ Tailwind CSS v4 + react-router |
| 迁移方式 | **绞杀者模式**：Vue 做外壳，React 页面以「岛」的形式逐页接入，在 main 上持续发版；外壳最后切换，不开长生命周期分支 |
| 要重写的量 | 31 个页面/业务组件 `.vue` 共 21,217 行；另有 50 个自研 Kit 组件（3,679 行）由 HeroUI + 薄封装层替代。约 1,500 行纯 TS 逻辑可原样复用 |
| 测试 | 15 个与 Vue 强耦合的回归测试，按「模型 Hook + renderHook」重写；**新测试不过，旧页面不许删** |
| 前置动作 | **Vite 必须先从 5 升到 8**（React 插件与 Vitest 当前版本均已不支持 Vite 5） |
| 工期（估算） | 约 35–55 人日，全职 7–11 周；若借机重新设计视觉，再加约 30% |
| 需要你拍板 | 图标库、路由库、视觉方向、数据层、功能冻结窗口——见 [§12](#12-待确认的决策) |

---

## 1. 现状盘点

### 1.1 技术栈与规模

| 项 | 现状 | 对重构的意义 |
| --- | --- | --- |
| 框架 | Vue 3.5 + Pinia 2 + vue-router 4 + axios | HeroUI 只支持 React，属于换框架而非换组件库 |
| 构建 | Vite 5.4.11 + TS 5.7（`strict: false`）+ `vue-tsc` | 需升级 Vite；React 代码应单独开 strict |
| 源码 | 110 个文件 / 28,552 行：`.vue` 82 个 24,899 行，`.ts` 25 个 2,658 行，`.css` 3 个 995 行 | — |
| 自研 Kit `src/ui` | 50 个组件、5,581 行；**组件内零 scoped 样式**，样式全在 `tokens.css` / `ui.css` / `shell.css` | 被替换而非移植 |
| 视图层 | `views` + `components` + `layouts` 共 22,572 行 | 移植主体 |
| 可原样复用 | `views/term-session.ts`、`components/files/editor/{languages,tokenize,theme,types}.ts`、`utils.ts`，共约 1,500 行纯 TS | 终端与编辑器核心逻辑不用重写 |
| 视图 scoped 样式 | 19 个文件共约 1,117 行 | 改写为 Tailwind 工具类或 CSS Modules |

最大的页面：`Setting` 2,115、`DockerStore` 2,052、`Website` 1,795、`Files` 1,662、`SoftStore` 1,529、`VscEditor` 1,367、`Tunnel` 959、`McServer` 894。

### 1.2 Kit 使用面（决定替代层怎么设计）

| Kit 组件 | 用量 | Kit 组件 | 用量 |
| --- | --- | --- | --- |
| `UiButton` | 447 | `UiTable` / `UiColumn` | 57 / 279 |
| `UiFormItem` | 263 | `UiModal` / `UiDrawer` | 51 / 25 |
| `UiInput`（含 Password/Search） | 171 | `UiDropdown` / `UiMenuItem` | 15 / 45 |
| `UiPanel` | 131 | `UiStatCard` / `UiChip` | 42 / 29 |
| `UiStatusPill` | 129 | `UiSwitch` | 33 |
| `UiAlert` | 75 | `UiTextarea` / `UiEmpty` / `UiCodeBlock` | 21 / 22 / 18 |
| `UiSelect` | 65 | `v-loading` 指令 | 17 |

`v-model` 437 处；`onMounted` 65、`onBeforeUnmount` 45、`watch` 42、`nextTick` 28。`provide/inject` 只出现在 Kit 内部（Form、RadioGroup、CheckboxGroup），`defineExpose` 2 处（`AppBindDialog`、`FileTree`）。

### 1.3 必须保护的既有机制

| 机制 | 位置 | 约束 |
| --- | --- | --- |
| 路由 | `web/src/router/index.ts` | 20 个页面路径 + 4 个重定向（`/cron`→`/tasks`、`/alerts`→`/tasks?tab=alerts`、`/firewall`→`/security?tab=firewall`、`/appstore`→`/softstore`）；源码注释明确写着「受保护契约」 |
| 路由守卫 | 同上 | 未登录跳 `/login`；`meta.admin` 非 admin 跳 `/dashboard` |
| API 层 | `web/src/api/index.ts` | `code/data` 信封、`silent` 选项、401 跳登录；全仓 389 处调用、298 个不同端点 |
| 回归测试 | `web/tests/frontend-regressions.test.mjs`（327 行）+ `component-harness.mjs`（148 行） | 15 个用例（M18–M23），覆盖 Cron 2、Files 3、Website 3、Tunnel 3、McServer 4；harness 直接编译 SFC 并调用 `setup()` |
| 质量门禁 | `scripts/ci-gate.mjs` | `npm ci` → `typecheck` → `test` → `build` → 与入库 `web/dist` 做 SHA256 比对（不一致时采用干净重建） |
| 嵌入与缓存 | `embed.go`、`cmd/server/main.go` | `//go:embed all:web/dist`；`assets/` 前缀长缓存；`index.html` 禁缓存；`web/dist` 入库（90 个文件） |
| CSP | `cmd/server/main.go` `securityHeaders` | `style-src 'self' 'unsafe-inline'`（内联样式可用）；无外部字体实际引用 |
| 桌面端 | `cmd/desktop/scripts.go` | 注入脚本依赖登录页的 `input[autocomplete="username"]` 与 `input[autocomplete="current-password"]` |
| 本地存储键 | 全仓 | `wm_theme`、`wm_panel_name`、`wm_rail_mini`、`hanyuxin-locale`、`term_keys`、`term_theme`、`wm_acme_email` |
| 主题 | `stores/theme.ts`、`index.html` | `<html class="dark">` + 首屏内联预载脚本防闪烁 |

Android APP 在 `azapp` 分支是原生 Kotlin（`app/src/main/java/cn/hanyuxin/panel/ui/BankUi.kt`），与 `web/` 无共享代码，本次重构不影响它。

### 1.4 构建产物基线

JS 72 个文件 621 KB（gzip）：echarts 202、xterm 74、入口 55、`vendor-vue` 44。CSS 17 个文件 18.7 KB（gzip）。

---

## 2. HeroUI v3 关键事实（已核对）

- **版本**：v3 于 2026-03 转稳定，当前 3.2.8，Apache-2.0。它是相对 v2 的彻底重写，网上的 v2 资料不适用。
- **运行要求**：`@heroui/react` 的 peer 依赖为 React / React DOM ≥ 19、`react-aria` ^3.53、`react-aria-components` ^1.22、`@react-aria/ssr`、`@react-aria/utils`、`@internationalized/date`、Tailwind CSS ≥ 4。
- **样式与行为分离**：样式在独立的 `@heroui/styles`（只依赖 Tailwind ≥ 4），行为在 `@heroui/react`（基于 React Aria Components）。
- **主题机制**：CSS 变量（OKLCH）+ BEM 类名，无 Provider；暗色用 `.dark` 类或 `data-theme="dark"`——与现有 `html.dark` 方案一致。
- **动画**：全部为 CSS 过渡，没有 Framer Motion。
- **体积**：全量样式 456 KB（gzip 42 KB），86 个组件样式文件共 290 KB，支持按组件选择性引入。
- **默认外观偏「消费级」**：按钮 `rounded-3xl` 胶囊形、高度 40/36px、表单默认无边框（`--field-border-width: 0px`）、圆角 8px。服务器面板需要一层「密度覆写」。
- **免费版没有的组件**（均为 Pro）：Tree / FileTree、DropZone、EmptyState、Navbar、Sidebar、AppLayout、Segment、Stepper、CodeBlock、DataGrid、KPI、图表。这部分必须自研。
- **关键 API 形态**：
  - `Modal`：`Modal > Modal.Backdrop > Modal.Container > Modal.Dialog > Header / Body / Footer`，受控用 `isOpen` / `onOpenChange`，另有 `useOverlayState`。
  - `Dropdown`：`Dropdown > Trigger / Popover > Menu > Item`，`placement` 在 `Popover` 上。
  - `Toast`：必须在根部挂 `<Toast.Provider />`，命令式 `toast()`、`toast.success/info/warning/danger`、`toast.promise`。
  - `Table`：`Table > ScrollContainer > Content > Header/Column + Body/Row/Cell`，支持排序、多选、列宽拖拽、`Virtualizer` 虚拟滚动、`renderEmptyState`。
- **无障碍文本语言**：需在根部件挂 `<I18nProvider locale="zh-CN">`，否则 React Aria 的内置文案是英文。
- **浏览器门槛**（来自 Tailwind v4）：Chrome 111 / Safari 16.4 / Firefox 128 及以上。

工具链现状：Vite 8.4.1（Node ≥ 20.19 或 ≥ 22.12，CI 的 Node 22.23.5 满足）；`@vitejs/plugin-react` 6.3.1 要求 Vite ^8；`@vitejs/plugin-vue` 6.1.1 支持 Vite 5–8；Vitest 5.1.2 要求 Vite ≥ 6.4。

---

## 3. 目标架构

### 3.1 选型

| 层 | 选型 | 说明 |
| --- | --- | --- |
| UI 组件 | `@heroui/react` + `@heroui/styles` 3.2.x | **精确锁版本，不加 `^`**（v3 的 minor 版本出过破坏性变更） |
| 样式 | Tailwind CSS v4（`@tailwindcss/vite`） | 页面布局用工具类；应用级组件封装布局 |
| 路由 | react-router 8.x（声明式用法） | 路径、meta、守卫逻辑保持不变 |
| 全局状态 | 自写约 40 行的 observable store | 只有 auth / theme / brand / locale 四个全局状态，不值得引库 |
| 页面数据 | `useState` + `useEffect`，**等价直译**现有加载函数 | 迁移期不引入 TanStack Query，避免与竞态守卫互相干扰 |
| 构建 | Vite 8 + `@vitejs/plugin-react`；共存期保留 `@vitejs/plugin-vue` | — |
| 测试 | Vitest 5 + happy-dom + `@testing-library/react` | 见 [§7](#7-测试策略) |
| 图标 | `lucide-react`，经门面文件重新映射 | `@ant-design/icons-react` 只声明支持 React 16，不能干净地用于 React 19 |
| 二维码 | `qrcode.react` | 替换 `vue-qrcode` |
| 图表 / 终端 | echarts / xterm 不变 | 只重写挂载它们的 React 组件 |

### 3.2 页面范式：模型与视图分离

每个页面拆成两个文件，这是整套迁移能被验证的前提：

```text
src/pages/McServer/
  useMcServerModel.ts   // 状态、动作、副作用、竞态守卫。不 import 任何 HeroUI 组件
  index.tsx             // 只负责渲染：调用 useMcServerModel()，用 HeroUI 画出来
```

现有 15 个回归测试本质上就是在测「setup 返回的 state 和 actions」，从不渲染模板。沿用同样的切分后，React 版可以用 `renderHook` 以几乎相同的断言重写。

### 3.3 应用级组件层（替代自研 Kit）

直接在页面里写 HeroUI 组合组件会非常啰嗦（一个带确定/取消的弹窗要写 8 行）。因此建一层薄封装，**保持现有 Kit 的调用形态**，让 447 处 `UiButton`、263 处 `UiFormItem`、57 处 `UiTable` 的页面代码几乎原样平移：

| 封装 | 承接的原 Kit 用法 | 内部 |
| --- | --- | --- |
| `DataTable` | `UiTable` + `UiColumn`（57 / 279） | HeroUI `Table` + `Virtualizer`；columns 数组 + 单元格渲染函数 |
| `Dialog` | `UiModal`（51） | HeroUI `Modal` 组合；props 仍是 `open / title / okText / cancelText / confirmLoading / showFooter` |
| `SelectField` | `UiSelect`（65） | HeroUI `Select` / `Autocomplete`；仍接受 `options` 数组、`filterable`、`multiple` |
| `FormField` | `UiForm` + `UiFormItem`（63 / 263） | `Label` / `Description` / `FieldError` + 栅格布局 |
| `DropdownMenu` | `UiDropdown` + `UiMenu(Item/Divider/Label)` | HeroUI `Dropdown` |
| `StatusPill` | `UiStatusPill`（129） | 自研，基于 `Chip` 与语义色令牌 |
| `StatCard` / `Descriptions` / `EmptyState` / `CodeBlock` / `PageHeader` / `Segmented` / `LoadingMask` | 对应 Kit 组件 | 自研（HeroUI 免费版没有或形态不符） |
| `FileTree` / `FileIcon` / `VscEditor` / `UploadButton` | 现有 `components/` | 自研业务组件，移植为 TSX |

### 3.4 目录结构

```text
web/src/
  app/            React 应用层：App.tsx、providers.tsx、router.tsx（S6 才启用）、page.tsx、nav.ts、icons.ts
  app/stores/     auth、theme、brand、locale（框架无关 observable store）
  pages/          React 页面，每页一个目录（model hook + index.tsx + 子组件）
  components/kit/ 应用级封装层（§3.3）
  components/     业务组件（files/、certs/ …）
  feedback/       toast / confirmBox / promptBox（React 宿主，签名不变）
  styles/         theme.css（令牌映射 + 密度覆写）
  islands/        共存期桥接：ReactIsland.vue、reactPage.ts、mountReact.tsx   ← S6 删除
  views/ layouts/ ui/ stores/ composables/   旧 Vue 代码                      ← 逐页删除
```

边界规则（由脚本强制执行）：`app/`、`pages/`、`components/kit/`、`feedback/` 不得 import `vue`、`vue-router`、`pinia`、`src/ui/*`、`src/views/*`、`src/stores/*`，不得使用 `ui-` 类名。唯一例外是 `islands/` 和 §5.4 的 i18n 桥接。

---

## 4. 迁移策略

### 4.1 三种做法对比

| 做法 | 优点 | 问题 | 结论 |
| --- | --- | --- | --- |
| 长分支整体重写，最后切换 | 目录干净，没有桥接代码 | 7–11 周内 main 上的每个 UI 修复都要手工同步到分支；期间无法发版；切换当天风险集中 | 不采用 |
| **Vue 外壳 + React 岛，逐页替换** | 每页迁完即可发版；未迁页面照常修 bug；回滚粒度是单页 | 需要约 300 行桥接代码（最终删除）；双运行时共存 | **采用** |
| 新目录并行开发 | 同上第一种 | 同上第一种 | 不采用 |

选择 islands 的直接理由是发版节奏：一周内版本号从 v0.42.25（11-28）推进到 v0.42.89（12-05），最近 5 个提交里就有 2 个发版提交，长分支撑不住这种节奏。

### 4.2 共存期的四座桥

**① 挂载桥**：路由表里把某条路由的 `component` 换成 `reactPage(() => import('../pages/Proc'))`。Vue 仍负责路由、守卫、外壳、`meta` 面包屑；React 页面 chunk 与 React 运行时按需加载，没访问的页面不下载。

```ts
// src/islands/reactPage.ts（示意）
export function reactPage(loader: () => Promise<{ default: ComponentType<PageProps> }>) {
  const Page = defineAsyncComponent(loader)
  return defineComponent({
    setup() {
      const route = useRoute(); const router = useRouter()
      const pageProps = computed<PageProps>(() => ({
        route: { path: route.path, query: route.query, params: route.params },
        navigate: to => router.push(to),
        replaceQuery: query => router.replace({ query }),
      }))
      return () => h(ReactIsland, { page: Page, pageProps: pageProps.value })
    },
  })
}
```

`ReactIsland.vue` 在 `onMounted` 时 `createRoot().render()`，`pageProps` 变化时重渲染，`onBeforeUnmount` 时 `root.unmount()`——后者会触发 React 的 effect 清理，语义与 Vue 的卸载清理一致。

**② 路由桥**：React 页面不直接依赖任何路由库，统一通过 `usePage()` 拿 `{ route, navigate, replaceQuery }`。共存期由 Vue 提供；S6 切换外壳后改由 react-router 提供，页面代码不动。

**③ 状态桥**：`createStore()` 暴露 `get / set / subscribe`。React 侧 `useSyncExternalStore`，Vue 侧一个基于 `shallowRef` 的 `useStoreRef()`。`auth`、`theme`、`brand` 在 S0 就迁过去并删除 Pinia，React 代码从此不依赖 Vue 响应式。

**④ 反馈桥**：`toast` / `confirmBox` / `promptBox` 在 S0 就改为 React 宿主实现（一个常驻的 React root 挂 `Toast.Provider` 与 `AlertDialog`），**函数签名完全不变**。旧 Vue 页面和新 React 页面调用同一套，整套面板的提示风格从 S0 起就统一为 HeroUI。`v-loading` 指令是纯 DOM 实现，拆出来留给 Vue 页面用到 S6。

### 4.3 样式共存

- **共存期不引入 Tailwind preflight**。它会全局重置 margin/padding 并把 `svg` 变成块级元素，会波及尚未迁移的 Vue 页面。只引入 `theme` + `utilities` + HeroUI 的各层。
- 已核实的安全点：旧 CSS 中没有省略颜色的 `border: 1px solid`，HeroUI base 的边框色继承不会造成偏色；两套类名只有 1 处真冲突（`Security.vue` 的 `class="toolbar"` 会命中 HeroUI 的 `.toolbar`，迁移该页时改掉即可）。
- S6 删除 Vue 后再开启 preflight，并做一次全量走查收口。

---

## 5. 阶段计划

> 工期为估算：1 名熟悉本仓库的开发者 + AI 辅助、全职投入。

| 阶段 | 内容 | 页面行数 | 估算 |
| --- | --- | --- | --- |
| S0 | 基建与解耦（页面仍 100% 是 Vue） | — | 3–4 人日 |
| S1 | 登录页 + 应用级封装层 | 569 | 3–4 人日 |
| S2 | 6 个简单页面 | 3,043 | 4–6 人日 |
| S3 | 5 个中等页面 + 付费证书面板 | 3,369 | 5–7 人日 |
| S4 | 运维类复杂页面 | 7,995 | 10–14 人日 |
| S5 | 商店与配置类复杂页面 | 5,975 | 7–10 人日 |
| S6 | 外壳切换、删除 Vue | 266 | 2–3 人日 |
| S7 | 回归加固与发版 | — | 3–5 人日 |
| **合计** | | **21,217** | **35–53 人日** |

建议按三个里程碑发版：M1 = S0–S2（新基建 + 登录页 + 简单页），M2 = S3–S5（全部页面 React 化），M3 = S6–S7（切换外壳、移除 Vue）。

### S0 基建与解耦

目标：所有后续阶段依赖的东西一次就位，且面板对用户没有任何行为变化。

| # | 任务 | 验收 |
| --- | --- | --- |
| 0.1 | ✅ **已完成（2026-12-05）**：纯 Vue 状态下把 Vite 从 5 升到 8，`@vitejs/plugin-vue` 升到 6.x | `frontendGate` 通过（Windows 直接命令受现有 `spawn('npm')` 兼容问题影响，使用 shell 适配执行同一门禁）；核对 `features.componentIdGenerator: 'filepath'` 仍生效；Vite 8 chunk 拆分改用 `codeSplitting.groups` |
| 0.2 | ✅ **已完成（2026-12-05）**：引入 Tailwind v4（无 preflight）+ `@heroui/styles`（锁 3.2.8）；写 `styles/theme.css`（令牌映射 + 密度覆写，见 §8） | 三个代表页面（Login、Dashboard、Files）在亮/暗色下截图与升级前一致 |
| 0.3 | ✅ **已完成（2026-12-05）**：反馈层 React 化（§4.2 ④）；`api/index.ts` 去掉对 vue-router 的依赖，改调 `app/nav.ts` | 所有旧页面的提示与确认框正常；`confirmBox` 取消时仍 reject `'cancel'` |
| 0.4 | ✅ **已完成（2026-12-05）**：`createStore` + auth / theme / brand 迁移，删除 Pinia | 路由守卫、顶栏用户名、主题切换、品牌名正常；localStorage 键不变 |
| 0.5 | ✅ **已完成（2026-12-05）**：挂载桥 + 路由桥 + providers（`I18nProvider locale="zh-CN"`） | 用一个 Hello 页面验证：能挂载、能读 `route.query`、能 `navigate` |
| 0.6 | ✅ **已完成（2026-12-05）**：Vitest + happy-dom + Testing Library；`tsconfig.react.json`（`strict: true`） | 空测试可跑；两条 typecheck 都能跑 |
| 0.7 | ✅ **已完成（2026-12-05）**：边界检查脚本 + ESLint（含 `react-hooks` 规则） | 违规 import 直接报错 |
| 0.8 | ✅ **已完成（2026-12-05）**：Kit 用量统计脚本 `scripts/kit-usage.mjs`；开发用组件画廊页 `/dev/kit`（生产构建剔除） | 能随时列出每个 `UiXxx` 的剩余引用数；画廊页覆盖用到的全部 HeroUI 组件 × 亮/暗 |

需要在这一步验证的两个假设（不成立则调整方案）：

1. 不加载 preflight 时 HeroUI 组件渲染是否与官方一致（`box-sizing` 由现有 `tokens.css` 的全局规则兜底）。
2. 命令式 `toast` 是否能跨 React root 工作——`Toast.Provider` 只挂在反馈宿主这一个常驻 root 上，页面岛不重复挂载。

`package.json` 脚本变为：

```json
"typecheck": "node scripts/check-react-boundary.mjs && vue-tsc --noEmit && tsc -p tsconfig.react.json",
"test": "node --test tests/*.test.mjs && vitest run"
```

Vitest 的 `include` 限定为 `tests/react/**`，避免它误跑基于 `node:test` 的旧用例。

### S1 登录页 + 应用级封装层 ✅ 已完成（2026-12-05）

- 封装层（§3.3）全部写出，并用画廊页逐个对照旧 Kit 的外观。
- `pages/Login`：账密登录、两因素验证码（改用 `InputOTP`）、第三方 OAuth 绑定流程（`oauth_bind` / `p` / `u` / `oauth_err` 四个 query 的处理与回跳后清理）、二维码、品牌名与自定义背景、双语。
- **必须保留** `autocomplete="username"`、`autocomplete="current-password"`、`autocomplete="one-time-code"` 三个属性，桌面客户端的自动填充与免密登录靠它们定位。
- 验收：桌面客户端（WebView2）登录联调通过；亮/暗色；移动端 390px 宽度；OAuth 全流程。

为什么先做登录页：它在外壳之外、依赖最少、每个用户必经，能在最小的面上把「岛」这条链路跑通。

### S2 简单页面 ✅ 已完成（2026-12-05）

`Proc`、`Audit`、`Notify`、`Users`、`TasksAlerts`（含 `Cron`、`Alerts`）、`SecurityHub`（含 `Security`、`Firewall`）。

- `Cron` 有 2 个回归测试（M18：远程任务改名时保留 `node_id`；节点被删时阻止保存而不是静默选本地），**先写 React 版测试**。
- 两个合并视图（`TasksAlerts`、`SecurityHub`）的 `?tab=` 同步逻辑迁到 `usePage().replaceQuery`。
- 完成后即可删除 `UiPagination`、`UiAvatar`、`UiCollapse*` 等已归零的 Kit 组件。

### S3 中等页面 ✅ 已完成（2026-12-05）

`Certs`（+ `PaidCertPanel`）、`Dns`、`Databases`、`Nodes`、`Dashboard`。

- [x] **Certs 已完成（2026-12-05）**：免费证书列表、到期状态、ACME 申请（CA/EAB/挑战方式/IP 证书约束）、上传、部署与删除；路由已切换 React 岛，旧 `Certs.vue` 删除。
- [x] 通用组件 `EChart` 已实现：初始化、`ResizeObserver` 自适应、主题切换重取 `chartPalette()`、卸载时 `dispose()`；另补充 `Drawer`、`NumberField`、`RadioGroup` 封装。
- [x] **Dns 已完成（2026-12-05）**：解析账户/记录/日志三页签、动态服务商凭据、账户测试与切换、记录增删改、日志清空、CDN 密钥保存/验证/清除；路由已切换 React 岛，旧 `Dns.vue` 删除。
- [x] **Databases 已完成（2026-12-05）**：MySQL/PostgreSQL 连接配置、服务探测、安装/卸载（含二次确认）、建库删库、用户/角色与授权、备份列表/下载/删除；保留最长 25 分钟安装与 20 分钟备份超时；路由已切换 React 岛，旧 `Databases.vue` 删除。
- [x] **Nodes 已完成（2026-12-05）**：Agent 接入命令/Token、admin SSH 安装与删除、viewer 远程操作限制、1 小时/30 天指标图、远程命令、文件浏览/上传/下载/删除；`NodeTerminal` 独立封装 xterm + WebSocket，关闭抽屉、离开页面及 StrictMode 重挂载均清理连接与实例；路由已切换 React 岛，旧 `Nodes.vue` 删除。
- [x] **Dashboard 已完成（2026-12-05）**：本机/远程节点切换、3 秒轮询（请求互斥与过期响应保护）、健康阈值、CPU/内存/网络图、磁盘与 Top 进程；新增 React `AppBindDialog`（二维码/密钥/2 秒状态轮询/解绑/重绑），旧 Vue 弹窗暂供 Setting 与外壳使用，S5/S6 迁移后删除；路由已切换 React 岛，旧 `Dashboard.vue` 删除。
- [x] **PaidCertPanel 已完成（2026-12-05）**：余额、订单同步/导入/下载/取消/删除、产品分页、询价与下单、OV/EV 企业信息校验、DNS/文件/邮箱验证及验证方式切换；Blob 下载错误识别、挑战记录/邮箱递归提取均保留；接入 Certs，并在导入后刷新上方证书列表（补齐旧版遗漏）；旧 `PaidCertPanel.vue` 删除。
- [x] **S3 验证通过（2026-12-05）**：`npm run typecheck`（含 React 边界检查）、`npm run lint`（零错误零警告）、`npm test`（旧回归 13 项 + React 11 项）、`npm run build` 均通过；新增 `tests/react/s3-models.test.tsx` 覆盖 Dashboard StrictMode 轮询清理、IP 证书约束与付费订单解析。构建仅有 ECharts vendor chunk 超过 500 kB 的体积提示，不影响构建成功。

### S4 运维类复杂页面 ✅ 已完成（2026-12-05）

- [x] **Terminal 已完成（2026-12-05）**：复用并迁移 `term-session.ts`，支持本机/SSH/快速连接/Docker 容器终端、多标签常驻、主机收藏与排序、主题/字号/全屏、自定义快捷键、idle 确认与 `?container=` 清理；WebSocket 回调与 xterm 实例销毁均为幂等，StrictMode 下延迟挂载避免重复连接；路由已切换 React 岛，旧 `Terminal.vue` 与原 `views/term-session.ts` 删除。
- [x] **Files 已完成（2026-12-05）**：目录导航/深链、列表与图标视图、筛选排序、批量操作快照、目录序号守卫、搜索定位、编辑/保存/关闭、预览、权限、回收站、拖拽与 5MB 分片上传；`FileTree` 改为 `ref` 刷新，`VscEditor` 复用纯 TS 分词/语言/主题并以 `dangerouslySetInnerHTML` 高亮；M19 ×3 React 回归通过，路由已切换，旧页面与 Vue 子组件删除。
- [x] **Website 已完成（2026-12-05）**：站点分类与 Nginx 管理、创建/编辑/启停/删除、DNS 直连与 CDN 接入、SSL 自动签发/绑定/边缘推送、日志、配置文件、站点备份/恢复、流量统计与来源 IP；保存工作流在首个 await 前冻结站点/DNS/CDN/证书上下文，旧流程不能关闭或覆盖新编辑器；M20 ×3 React 回归通过，路由已切换，旧 `Website.vue` 删除。
- [x] **Tunnel 已完成（2026-12-05）**：实例扫描与来源筛选、ReTunnel 安装面板（按安装状态门控）、配置编辑（反向读取 AbortController、加载完成前禁止保存、read_only 覆盖行状态）、多文件选择、按来源区分的卸载确认、重启；服务端/客户端管理抽屉（概览、探活、签发客户端、配对包导入、客户端/隧道列表、Web 控制台改密与重置密码二次确认）；M21 ×3 React 回归通过，路由已切换，旧 `Tunnel.vue` 删除。顺带修复共享 `DataTable` 未传 `loading` 时 LoadingMask 恒渲染的缺陷（影响 Dashboard/Security/Terminal/Website 等 10 处表格）。
- [x] **McServer 已完成（2026-12-05）**：实例概览与计数徽标、安装进度弹窗（2s/8s 自适应轮询、终态不递归刷新）、新建实例（核心→版本级联、bds 端口/Java 推荐、EULA 校验）、编辑/备份/反代弹窗、两步删除确认、WebSocket 控制台（命令发送、断线重连、代次守卫丢弃旧事件）、Java 环境表；跨 await 读当前值统一用 useRefState（ref+state 成对更新），挂载引导走 `setTimeout(0)` 避免 StrictMode 双挂载竞态（修复了首屏 8 秒空数据）；M22/M23 ×4 React 回归通过，路由已切换，旧 `McServer.vue` 删除。至此 `frontend-regressions.test.mjs`（M18–M23）全部迁完，连同 `component-harness.mjs` 一并删除；顺带修复 kit 级缺陷两处：`DropdownMenu` 触发器 button 嵌套 button（4 页受益）、`FormField` 可见 label 与控件自动 `aria-labelledby` 关联（消除全部 react-aria 无名控件警告）、外壳页头对 React 岛页隐藏避免标题重复（13 页受益）。
- [x] **S4 验证通过（2026-12-05）**：`npm run typecheck`、`npm run lint`、`npm test`（React 24 项）、`npm run build` 均通过；vite dev + 本地 mock API（含完整 WebSocket 协议实现）浏览器实测走查通过——刷新即渲染、安装进度、控制台日志流与命令回显、新建/编辑/删除全流程、亮/暗色、console 零错误零警告。

| 页面 | 行数 | 难点 | 回归测试 |
| --- | --- | --- | --- |
| `Terminal` | 744 | `term-session.ts` 原样复用；xterm 挂载、`FitAddon` 自适应、`?container=` 进入容器后清 query | — |
| `Files` + `FileTree` / `FileIcon` / `RecyclePanel` / `VscEditor` | 3,603 | 编辑器用 `dangerouslySetInnerHTML` 渲染词法高亮结果；`FileTree` 的 `defineExpose({ refresh })` 改为回调或 ref | M19 ×3（切目录清空选择、批量确认保留快照、反向目录响应不回填） |
| `Website` | 1,795 | 切换站点时的「冻结上下文」保护 | M20 ×3 |
| `Tunnel` | 959 | 配置文件编辑器的竞态：反向加载、读失败/关闭/卸载后保持不可保存、保存用打开时的快照 | M21 ×3 |
| `McServer` | 894 | WebSocket 控制台、重连、切实例时丢弃旧事件；安装任务轮询不递归刷新 | M22 / M23 ×4 |

这一阶段开始前建议先花半天到一天做 `Files` 的 spike，它是全仓交互最密的页面，能校准后面的估算。

### S5 商店与配置类复杂页面 ✅ 已完成（2026-12-05）

`SoftStore`（1,529）、`DockerStore`（2,052）、`Setting`（2,115）、`AppBindDialog`（279）。

- [x] **SoftStore 已完成（2026-12-05）**：应用商店 5 页签（应用商店/运行中/运行时/应用源/备份还原）、nginx/node 等模板安装弹窗（options 动态版本、镜像源选择）、运行实例启停/重装/参数改配、Node.js 与 Java 运行时抽屉（LTS 过滤、已安装清单）、应用源坏源展示、备份还原；路由已切换 React 岛，旧 `SoftStore.vue` 删除。
- [x] **DockerStore 已完成（2026-12-05）**：总览（引擎信息、stats 资源快照、compose 拓扑）、容器列表（启停/重启/日志/删除）、容器详情抽屉 7 分区（状态/详情/存储卷/实时监控/日志/反代创建/终端）、镜像列表与 Docker Hub 搜索拉取、编排实例（compose 编辑保存即 up -d、检查更新、备份、历史、凭证）、网络（成员查看/创建/删除）、存储卷（详情/删除）、镜像仓库登录、daemon.json 镜像源配置（常用源快捷填入）；部署抽屉支持模板参数与资源限额；路由已切换 React 岛，旧 `DockerStore.vue` 删除。
- [x] **Setting 已完成（2026-12-05）**：4 页签拆为 Account/Access/Network/Ops 四个子组件 + 单一 model hook（56 端点全保留）；账号资料/改密/面板品牌与背景（背景上传本地复刻 `ui-has-bg`）、会话管理与策略、API/MCP 双 Token（权限表单 + 19 项 scope）、OAuth 提供商与账号绑定、TLS/ACME/内置 CA/HTTP 日志、面板反代、运行参数/软件源/在线升级（轮询恢复后自动刷新）/备份恢复；绑定 APP 弹窗直接用 React 版 `AppBindDialog`；路由已切换 React 岛，旧 `Setting.vue` 删除。
- [x] **AppBindDialog 桥已完成（2026-12-05）**：新增 `AppBindDialogBridge.vue` 薄桥（`createRoot` 挂载 React 版，`v-model:open` 对外契约与旧组件一致），`MainLayout` 改用桥；旧 `AppBindDialog.vue` 随 `Setting.vue` 删除后已无 Vue 消费者，一并删除（S6 外壳切换后桥亦可拆）。
- [x] **kit 级修复两处（2026-12-05）**：`DataTable` 的 aria-label 移至 `Table.Content`（HeroUI Table 根为纯 div，react-aria useGrid 在真 RAC Table 上校验可访问名）；`SelectField` 的 aria-label/labelledby 上移到 `Select` 根（HeroUI Select 经 useField 校验，Trigger 上的不够）——消除 Setting 108 条 react-aria 警告，全部已迁页面受益。
- [x] **S5 验证通过（2026-12-05）**：`npm run typecheck`、`npm run lint`（零错误零警告）、`npm test`（React 24 项）、`npm run build` 均通过；vite dev + mock API 浏览器实测走查通过——Setting 4 页签 + 5 弹窗 + 升级检查自启、SoftStore 5 页签 + 安装/运行时抽屉、DockerStore 全部页签 + 详情抽屉 7 分区 + 部署全流程、亮/暗色，console 零错误零警告。

- `Setting` 有 56 处 API 调用和大量 Tab 表单，建议按 Tab 拆成子组件，每个 Tab 一个 model hook。
- `DockerStore` → `Terminal` 的跳转带 `?container=`，走 `usePage().navigate`。
- `AppBindDialog` 被外壳使用，迁移后先以 Vue 组件包一层 React 岛给 `MainLayout` 用，S6 再拆掉这层包装。

### S6 外壳切换与清理 ✅ 已完成（2026-12-05）

- [x] **MainLayout → React（2026-12-05）**：`app/shell/MainLayout.tsx`——桌面侧栏（折叠持久化 `wm_rail_mini`）、顶栏（面包屑、安全标识、暗色切换、绑定 APP、用户菜单）、移动端汉堡抽屉与底栏快捷导航、「侧边栏功能开关」过滤（`filterNav`）与按角色隐藏入口；`useIsMobile` 断点 900px 与旧外壳一致，drawer 关闭改用渲染期守卫调整（locationKey / prevIsMobile）替代 effect 内 setState。
- [x] **启用 react-router（2026-12-05）**：`app/router.tsx` 全量对照 vue-router——21 条业务路由 + 重定向（/cron→/tasks、/alerts→/tasks?tab=alerts、/firewall→/security?tab=firewall、/appstore→/softstore、双重 catch-all→/）、懒加载 + Suspense、`RequireAuth`/`RequireAdmin` 守卫、`NavigatorBridge`（api 层 401 全局导航）；`RoutedPage` 组装 PageProps 并以 `PageProvider` 下发（走查实测：漏包会让页面抛 `usePage must be used inside PageProvider`，由 ErrorBoundary 捕获）。
- [x] **入口与根级错误回调（2026-12-05）**：`index.html` 入口改 `/src/main.tsx`、`theme-color` 换新主色 `#2563eb`；`main.tsx` 用 React 19 `createRoot(container, { onUncaughtError, onCaughtError })`，外层 `ErrorBoundary` 兜底。
- [x] **删除 Vue（2026-12-05）**：`views/`、`layouts/`、`ui/`、`stores/`、`composables/`、`islands/`、`App.vue`、`vue-qrcode.d.ts` 全部删除；依赖 `vue`、`pinia`、`vue-router`、`vue-qrcode`、`@ant-design/icons-vue`、`@vitejs/plugin-vue`、`vue-tsc` 已卸载，`package.json` 无 vue/pinia 残留。
- [x] **基建收尾（2026-12-05）**：i18n 改 `app/i18n.ts` 字典实现（nav.ts / Login 消费）；开启 `@import "tailwindcss/preflight.css" layer(base)`；`typecheck` = react-boundary 检查 + 单一 `tsc --noEmit`；构建拆 chunk 去 `vendor-vue` 加 `vendor-react`（react 系/echarts/xterm 三组，登录页不再加载图表与终端）。
- [x] **`ui-` 类名清零（2026-12-05）**：全仓 src 确认无 `ui-` 类名引用（仅保留 `--ui-*` CSS token 与 brand 背景的 `wm-has-bg`）。
- [x] **走查修复：HeroUI Switch 用法错误（19 处 / 10 文件，2026-12-05）**：组件漏渲染 `Switch.Content`（即 react-aria `SwitchButton`——唯一交互元素，aria-label 经 context 从字段根下传）。9 处开关完全不渲染（Cron/Alerts/Security/Certs/Firewall/SoftStore，DOM 无 `role=switch`），10 处只剩文字可点、轨道点击无效（Website/Notify/Users/Proc）。统一改为示范结构 `<Switch><Content><Control><Thumb/></Control></Content></Switch>`；实测 toggle 链路（POST /tasks/:id/toggle → 重载）与 `role=switch` 可访问名正常。
- [x] **S6 验证通过（2026-12-05）**：`typecheck`、`lint`（0 错误、1 处既有 exhaustive-deps 警告）、`vitest`（9 文件 24 项，含 cron 合同）、`build` 全绿；浏览器走查——桌面外壳（侧栏折叠/分组导航）与移动外壳（510px：汉堡抽屉、底栏、跳转自动关抽屉）、亮/暗主题、21 路由 + 3 重定向全部正常，console 错误全程为零。

### 视觉重规划与回归修复（2026-12-05）

- [x] **全局按钮无底色回归修复（@layer 顺序错误，2026-12-05）**：改数据库页时发现所有按钮变纯文本——`.button--primary` 的 `--button-bg` 正确解析但 `background-color` 仍透明。根因：`main.tsx` 先 import `app/root`（连带 kit.css）后 import theme.css，kit.css 把 `@layer components` 声明在 preflight 的 `base` 层之前，base 反过来盖掉 components（preflight `background-color:transparent` 胜出）。修复：①main.tsx 把两个 CSS import 提到应用模块之前；②theme.css 顶部加 `@layer theme, base, components, utilities;` 预声明锁序（构建期会被 lightningcss 优化掉，但 theme.css 先注入后块序即正确）。dev 与生产 dist 双验证层序 `theme<base<components<utilities`、按钮蓝底白字恢复。教训：**CSS @layer 顺序取决于文档中首次声明位置，入口 CSS 必须先于一切应用模块注入**。
- [x] **数据库页重做（2026-12-05）**：用户报头部杂乱（页签+长状态徽标挤在右上角）且「服务未运行」是一块扁平橙色 Alert。①头部只留 Segmented 页签（与域名解析页一致）；②状态徽标移入语境——就绪态进「连接配置」面板头（保存/测试按钮旁），备份页签进面板头（「N 个备份文件」）；③「未运行」改居中空态卡片（warning-soft 图标盒 + 标题 + 探测说明 + 安装按钮组 + 脚注）。顺带修复 useDatabasesModel **stale closure**：初始化/安装/卸载链里 `loadStatus()` 后同链 `loadData` 读到的仍是挂载时旧 `dbStatus`（空对象），导致真实服务器上首次进页面必然显示「未运行」、切页签才恢复——`loadStatus` 改为返回本次状态、`loadData` 接受显式 status 参数。mock 补齐 `/dbmgr/*` 端点（status/config/mysql/pg/backup，形状对齐模型类型）并给所有响应加 `Cache-Control: no-store`（无缓存头的 200 会被启发式缓存，mock 改数据后页面拿旧响应）。三页签（MySQL/PostgreSQL/备份）+ 未运行态结构走查零 console 错误；门禁全绿。
- [x] **Web 终端 SSH 主机面板挤（2026-12-05）**：面板 flush 模式下表格卡与面板头零间距粘连、主机列两行内容行距仅 4px。去掉 flush（内容 p-3.5、表格卡与面板头隔 14px）、主机列 260→320 + 行距 gap-1→1.5 + 副标题 truncate；操作列按钮随 @layer 修复恢复胶囊底色。DOM 实测 gap 14px、行高 53px；typecheck/lint/vitest(24) 全绿。
- [x] **留白收紧 + 顶栏右簇重做（2026-12-05）**：用户报面板头留白过大、顶栏右上角杂乱。①密度体系：内容区 `p-5/gap-4`→`p-4/gap-3`（移动 `pb-[72px]` 避底栏）；Panel 头部 `px-3.5 py-2`（dense `px-3 py-1.5`）、图标盒 `size-6 rounded-lg`、内容 `p-3.5`、footer `py-2`；PageHeader h1 收到 `text-lg`、描述 `text-[13px]`；StatCard `p-3.5`、数值 `text-2xl tabular-nums`；表格行高 `--ui-row-h` 36→34px、表头/单元格 padding-block 6px。②顶栏右簇（h-12 内统一 28px 触达）：「明文/安全连接」改 pill（`h-6 rounded-full bg-success-soft/warning-soft + 呼吸点`，移动端 `max-[900px]:hidden`）；绑定 APP/主题按钮统一 `size-7 rounded-lg`；用户菜单 pill 化——kit `DropdownMenu` 新增 `triggerClassName` 透传（HeroUI `dropdown__trigger` 默认无 chrome），avatar `size-5` + 用户名 + ChevronDown。门禁四件套全绿；/dns、/dashboard 截图与顶栏 pill DOM 类名、console 零错误验证通过（桌面视口效果待用户浏览器确认）。
- [x] **全局字体体系重做（2026-12-05）**：用户报 DNS/数据库页字体难看——canvas 实测根因是字体栈头部的 HarmonyOS Sans SC / PingFang SC 在机器上并不存在（`document.fonts.check` 对本地字体误报，不可信），实际全部回退微软雅黑，13px 灰度大、中英混排发糊。方案：自带字体——`misans` 包的 MiSans VF（中英文全覆盖、150–700 可变字重，cn-font-split 按 unicode-range 切 57 个 woff2 分包共 4.5MB，浏览器按需拉取，首屏实测仅下载约 15 包）+ `@fontsource/jetbrains-mono` 400/500/700（Latin 子集，日期/IP/代码全平台一致）；`--font-sans` 首位放 MiSans VF、`--font-mono` 补 `MiSans VF` 兜底（修掉等宽场景中文落宋体）。表头/单元格层级拆分：表头 12px 中灰 medium、单元格 13px 主色。依赖均入 devDependencies（构建期资产拷贝）；dist +4.5MB（Go 二进制同步增大，换全设备观感一致）。结构走查 dns/databases/website/tasks/audit/proc 零 console 错误；typecheck/build 全绿。
- [x] **全站视觉重规划（软云风格）**：token 双体系重写——`styles/theme.css`（HeroUI 系：浅底 `#f5f7fa`、无边框白卡 + `--card-shadow` 微阴影、`--radius` 10px、状态色实底 soft 化）与 `ui/tokens.css`（外壳系 `--ui-*`：圆角阶梯 + 新增 `--ui-r-pill`/`--ui-card-shadow`）；外壳胶囊导航（`.ui-nav-item.is-active` 纯浅蓝底、用户触发器 pill 形）；kit 卡片去描边（Panel/StatCard/DataTable/Segmented/PageHeader）；`theme.css` base 层补 `button { border: 0 solid var(--border) }`（无 preflight 时 UA 默认按钮边框会漏出）；页面级 `border-border` 清零。亮/暗、窄/宽视口截图走查通过（website/dockerstore/databases/login/setting）。
- [x] **Dashboard 白屏修复（echarts 6 缺 yAxis 崩溃）**：`lineChartOption` 未声明 yAxis，echarts 6.1.0 不再自动补默认轴，`setOption` 直接抛 `yAxis "0" not found`（Nodes 页同源）；补 `yAxis: { type: 'value' }` 与 networkChartOption 一致。另修 mock 缺 `/nodes`、`/dashboard/summary`、`/nodes/:id/metrics` 端点兜底返回 `{}` 导致的 `nodes.filter is not a function` 二级崩溃（mock 未知路径一律 200 `{}`，形状错配会掩盖为渲染崩溃）。Dashboard 本机/远程节点切换、双图表渲染、StrictMode 下 console 零错误零警告。
- [x] **Nodes 页 button 嵌套修复**：`DropdownMenu` 的 trigger 传了 `<Button>`，与 HeroUI `Dropdown.Trigger` 自带的 `dropdown__trigger` 按钮形成 button-in-button（无效 HTML + 水合告警）；Nodes 两处调用改为传纯内容，kit 新增 `triggerDisabled` 透传（保留离线/viewer 禁用语义）。全站 DOM 复查嵌套 button 清零，下拉菜单实测正常弹出。
- [x] **全站 20 路由走查通过（2026-12-05）**：login/dashboard/website/dns/databases/tasks/security（含 scan 页签）/certs/files/terminal/proc/tunnel/nodes/softstore/mcserver/dockerstore/audit/notify/users/setting 全部渲染正常、window error + console error/warn 双清零。走查暴露的批量白屏均为 mock 缺端点所致（mock 对未知路径兜底 200 `{}`，把「数组状态被设成对象」伪装成渲染崩溃）——按真实后端形状补齐 mock：/nodes、/dashboard/summary、/nodes/:id/metrics、/files/list|tree|search|recycle、/dns/providers|accounts|logs、/cdn/status、/tasks、/firewall/status|rules、/vulnscan/*（6 端点）、/certs/cas|dns-providers、/sites、/proc/list|services、/users、/term/hosts、/paidcert/orders|balance|products；audit 页筛选 Select 补 aria-label 清掉 react-aria 告警。
- [x] **回归门禁**：typecheck / lint / test（24 项）/ build 全绿。

### S7 回归加固与发版

- 按 §9 清单逐页走查；WebView2 与 iOS / Android 浏览器各过一遍。
- 包体对比 §1.4 基线，设置登录页首屏 JS 的体积上限。
- 更新 README 的前端说明；在发版说明里写明新的浏览器门槛。
- 作为新 UI 版本发布（版本号由你定）。回滚方式就是部署上一版二进制——前端产物随二进制嵌入，没有单独的前端回滚问题。

---

## 6. 每页迁移的标准流程

1. **盘点**旧 `.vue`：列出 API 调用、状态、定时器 / WebSocket / 事件监听、弹窗、路由依赖、用到的 `UiXxx`、scoped 样式。
2. **写 model hook**：逻辑等价直译，不借机重构。保留原有的请求序号、`AbortController`、「冻结上下文」等竞态守卫。
3. **写 `index.tsx`**：用封装层组件和 HeroUI 替换 `UiXxx`，布局改 Tailwind 工具类。
4. **切换路由**：该路由的 `component` 改为 `reactPage(() => import(...))`。
5. **补测试**：若旧页面有回归测试，按 §7 在 React 版上先跑通同一场景。
6. **走查**：亮/暗色、桌面宽度与 390px、键盘操作、加载态、空态、错误提示、三种角色的可见性。
7. **删除**旧 `.vue` 及其样式；运行 `scripts/kit-usage.mjs`，删除引用归零的 Kit 组件。

规则：**一个页面同一时刻只存在一份实现**。React 版上线即删 Vue 版，避免双份代码各自演化。

### Vue → React 语法对照

| Vue | React |
| --- | --- |
| `ref` / `reactive` | `useState`（表单对象配一个 `set(field, value)` 辅助函数） |
| `computed` | `useMemo` |
| `watch(src, cb)` / `{ immediate: true }` | 依赖该值的 `useEffect` |
| `onMounted` + `onBeforeUnmount` | 同一个 `useEffect`，清理函数写在 return 里 |
| `nextTick` | `useEffect` / `useLayoutEffect`，或 ref 回调 |
| `v-model` | `value` + `onChange` 受控 |
| `v-if` / `v-for` / `v-show` | `&&` / 三元、`map()`（带稳定 key）、`hidden` |
| `v-html` | `dangerouslySetInnerHTML`（仅编辑器高亮一处） |
| `<slot>` / `defineEmits` | `children` / 渲染属性、`onXxx` 回调 |
| `provide` / `inject` | 全部由 HeroUI 组件内部接管，页面无需处理 |
| `defineExpose` | `useImperativeHandle`，或把状态提升到父组件 |
| `<Teleport>` / `<Transition>` | HeroUI 浮层自带 portal 与进出动画 |
| scoped `<style>`、`:deep()` | Tailwind 工具类；复杂的选择器用 CSS Modules + `:global()` |
| `UiColumn` 的 `#default` 插槽 | 列定义里的 `cell(row, index)` 函数 |
| `router.push` / `route.query` | `usePage().navigate` / `usePage().route.query` |
| `toast` / `confirmBox` / `promptBox` | 同名同签名，无需修改 |
| `v-loading` | `<LoadingMask>` |

---

## 7. 测试策略

### 7.1 回归测试的去向

| 旧用例 | 覆盖页面 | React 版位置 | 断言方式 |
| --- | --- | --- | --- |
| M18 ×2 | Cron | `tests/react/cron.test.tsx` | `renderHook(() => useCronModel({ api }))` |
| M19 ×3 | Files | `tests/react/files.test.tsx` | 同上 |
| M20 ×3 | Website | `tests/react/website.test.tsx` | 同上 |
| M21 ×3 | Tunnel | `tests/react/tunnel.test.tsx` | 同上 |
| M22 / M23 ×4 | McServer | `tests/react/mcserver.test.tsx` | 同上 + 假 WebSocket + 假定时器 |

harness 的四个原语原样搬到 Vitest：

| 旧 harness | 新写法 |
| --- | --- |
| `mockApi(handler)`（未命中的 URL 返回 `[]`，以覆盖后台刷新） | `vi.mock` api 模块，同样的 handler 语义 |
| `fakeTimers()` | `vi.useFakeTimers()` + `act(() => vi.advanceTimersByTimeAsync(ms))` |
| `fakeWebSockets()` | `vi.stubGlobal('WebSocket', FakeWebSocket)`，类保持不变 |
| `settle()` | `await act(async () => {})` |

以 M23「卸载时清理全部定时器与活动连接」为例，新旧写法几乎一一对应：

```ts
// 旧：h.unmount(); await h.timers.advance(30000); assert.equal(api.calls.length, count)
const { result, unmount } = renderHook(() => useMcServerModel({ api, WebSocket }))
await act(() => result.current.loadAll())
act(() => result.current.openConsole(instance(1)))
act(() => WebSocket.instances[0].disconnect())        // 断线 → 排入重连定时器
unmount()                                             // 触发全部 effect 清理
const before = api.calls.length
await act(() => vi.advanceTimersByTimeAsync(30000))
expect(api.calls).toHaveLength(before)                 // 不再有轮询/重连请求
expect(WebSocket.instances.filter(w => !w.closed)).toHaveLength(0)   // 没有残留连接
```

### 7.2 约定

- 旧页面有回归测试的，**React 版对应用例全部通过后才能删除旧 `.vue` 和旧用例**。
- 开发环境开启 `StrictMode`，利用 effect 的双重挂载暴露未清理的副作用——这正是 M19–M23 那一类问题的成因。
- 封装层组件（`DataTable`、`Dialog`、`SelectField`）各写 1–2 个渲染冒烟测试；页面不做渲染级测试，成本高而收益低。
- HeroUI 组件在测试里需要 `ResizeObserver` / `matchMedia` 的 polyfill，放进 `tests/react/setup.ts`。

---

## 8. 设计令牌与密度

现有「机柜控制台」体系通过变量别名接入 HeroUI：HeroUI 变量是真相源，`--ui-*` 作为别名继续存在，这样 `utils.ts` 的 `chartPalette()` / `codeBg()`、编辑器 `theme.ts`、xterm 主题都不用改。

| 现有令牌 | 亮色 / 暗色 | HeroUI 变量 |
| --- | --- | --- |
| `--ui-primary` | `#2f6bff` / `#5b8cff` | `--accent`（`-foreground` 取白） |
| `--ui-bg` | `#f3f5f8` / `#0c1016` | `--background` |
| `--ui-panel` | `#ffffff` / `#131922` | `--surface`；浮层底色用 `--overlay` |
| `--ui-raised` / `--ui-sunken` | `#f8fafc` / `#ebeff4` | `--surface-secondary` / `--surface-tertiary` |
| `--ui-ink` | `#11151c` / `#e8ecf2` | `--foreground` |
| `--ui-ink-3` | `#727d8d` / `#76828f` | `--muted` |
| `--ui-line` | `#dde3eb` / `#232d3a` | `--border`、`--separator` |
| `--ui-ok` / `--ui-warn` / `--ui-danger` | 见 `tokens.css` | `--success` / `--warning` / `--danger` |
| `--ui-font` / `--ui-mono` | 中文系统栈 / 等宽栈 | `--font-sans` / `--font-mono` |
| `--ui-r-md` | 6px | `--radius`（默认 8px）；`--field-radius` 同步设为 6px（默认是 `--radius × 1.5`） |
| `--ui-control-h` / `-sm` | 32px / 26px | 无对应变量，由密度层覆写（HeroUI 默认 40 / 36px） |

hover、soft 等衍生色由 HeroUI 用 `color-mix()` 自动计算，只需给出基色。

密度层放在 `@heroui/styles` 之后的 `@layer components` 中，至少覆写：按钮高度与圆角（默认是胶囊形）、输入框与选择器高度、表格行高、`--field-border-width` 改为 1px（面板更适合有边框的输入框）。机器数据（PID、内存、耗时）继续使用等宽字体 + `tabular-nums`。

---

## 9. 不变量清单与验收

重构完成后逐项确认：

- [ ] 20 个路由路径、4 个重定向、`?tab=` / `?path=` / `?container=` 等 query 约定与现状一致
- [ ] 未登录跳 `/login`；viewer 看不到终端入口；非 admin 访问 `/users` 回 `/dashboard`
- [ ] API 信封、`silent`、401 跳转行为不变
- [ ] 7 个 localStorage 键名不变；暗色首屏无闪烁
- [ ] 登录页三个 `autocomplete` 属性存在，桌面客户端自动登录可用
- [ ] `web/dist/index.html` 存在；产物仍在 `assets/` 下；`embed.go` 无需修改
- [ ] CSP 无需放宽；无外部字体、无 CDN 请求
- [ ] `npm run typecheck` / `test` / `build` 三个脚本存在且在 `ci-gate.mjs` 下通过
- [ ] 15 个回归场景在 React 版上有对应用例并通过
- [ ] 双语字典（`i18n.ts`）的键全部保留
- [ ] 每个页面：亮/暗色 × 桌面/390px × 三种角色

---

## 10. 风险登记

| # | 风险 | 应对 |
| --- | --- | --- |
| R1 | 共存期两套样式互相污染 | 不加载 preflight；边界检查脚本；画廊页；类名冲突已审计（仅 1 处） |
| R2 | 重写过程中重现 M18–M23 那类竞态问题 | 模型/视图分离；先写测试再删旧页；`react-hooks` 规则；开发期 `StrictMode` |
| R3 | 双运行时导致包体上涨 | React 相关 chunk 全部懒加载；S6 移除 `vendor-vue`（44 KB gzip） |
| R4 | 迁移期间功能开发与重构互相踩 | 已迁页面立即删 Vue 版；S4–S5 期间（约 3–4 周）暂停大块 UI 新功能 |
| R5 | Vite 5 → 8 升级引入构建差异 | 作为独立提交、独立发版先行验证，不带任何 React 改动 |
| R6 | HeroUI v3 仍在快速迭代 | 精确锁版本；升级作为独立变更，配合画廊页走查 |
| R7 | 浏览器门槛提高到 Chrome 111 / Safari 16.4 / Firefox 128 | 发版说明中明示；APP 用户不受影响 |
| R8 | 入库 `dist` 与 CI 重建不一致（曾因 CRLF 触发） | `.gitattributes` 增加 `web/** text eol=lf`；现有门禁在不一致时自动采用干净重建 |
| R9 | AI 助手按 v2 的 API 生成代码 | 接入 HeroUI 官方 MCP Server / AGENTS.md（v3 专门为 AI 辅助开发准备）；每页按 §6 流程 |
| R10 | 复杂页面工期超出预期 | S4 前做 `Files` spike；S4、S5 各留 20% 缓冲 |

---

## 11. 依赖变更一览

新增：`react`、`react-dom`、`react-router`、`@heroui/react`、`@heroui/styles`、`lucide-react`、`qrcode.react`；HeroUI 的 peer 依赖显式列入以便锁定：`react-aria`、`react-aria-components`、`@react-aria/ssr`、`@react-aria/utils`、`@internationalized/date`。

开发依赖新增：`vite@^8`、`@vitejs/plugin-react`、`tailwindcss@^4`、`@tailwindcss/vite`、`vitest`、`happy-dom`、`@testing-library/react`、`@testing-library/dom`、`@types/react`、`@types/react-dom`、`@types/node`、`eslint`、`typescript-eslint`、`eslint-plugin-react-hooks`。

升级：`@vitejs/plugin-vue` → 6.x（S6 移除）。

S6 移除：`vue`、`pinia`、`vue-router`、`vue-qrcode`、`@ant-design/icons-vue`、`@vitejs/plugin-vue`、`vue-tsc`。

---

## 12. 待确认的决策

1. **视觉方向**：等价移植（保留信息架构、紧凑密度与「机柜控制台」的配色语义，只换组件质感），还是借机重新设计？本规划按等价移植估算；重新设计约增加 30% 工期。
2. **图标库**：建议 `lucide-react`。181 个图标名通过门面文件保持不变，页面代码不受影响；图标线型会与 antd 略有差异。若坚持 antd 图标，需要 `legacy-peer-deps` 安装，不推荐。
3. **路由库**：默认 react-router 8.x（与 vue-router 心智模型最接近）。若更看重类型安全的路由参数，可选 TanStack Router，需在 S0 定下来。
4. **数据层**：建议迁移期不引入 TanStack Query，页面逻辑等价直译；迁移完成后再单独评估。
5. **功能冻结**：是否接受 S4–S5 期间暂停大块 UI 新功能。
6. **浏览器门槛**：是否接受 §2 列出的最低版本要求。
7. **react-router 8 的破坏性变更**：v8 相对常见资料中的 v7 有哪些 API 变化，需在 S0 搭路由时核对；本规划只依赖 `Routes` / `useNavigate` / `useSearchParams` 这类基础声明式能力。

---

## 附：参考来源

- HeroUI v3 发布说明与组件总览：heroui.com/en/docs/react/releases/v3-0-0、/components
- 框架支持与「样式可用于其他框架」说明：heroui.com/en/docs/react/getting-started/frameworks
- 主题与令牌：heroui.com/en/docs/react/getting-started/theming
- Tailwind CSS v4 浏览器支持：tailwindcss.com/docs/compatibility
- 包版本与 peer 依赖：`npm view`（npmmirror，2026-12-05）
- `@heroui/styles@3.2.8` 包内样式源码（`dist/components/*.css`、`dist/themes/default/variables.css`）
