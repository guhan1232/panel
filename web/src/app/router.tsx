import { Suspense, lazy, useEffect, useMemo, type ComponentType, type ReactNode } from 'react'
import { Navigate, Route, Routes, useLocation, useNavigate, useParams } from 'react-router'
import { useStore } from './stores/react'
import { authStore, fetchMe } from './stores/auth'
import { setNavigator } from './nav'
import type { PageProps, PageQuery } from './page'
import { PageProvider } from './page'
import { MainLayout } from './shell/MainLayout'

// 各页面均为 default 导出的 React 组件（原 React 岛页），路由契约（路径/meta/守卫）与 vue-router 逐条对照。
const Login = lazy(() => import('../pages/Login'))
const Dashboard = lazy(() => import('../pages/Dashboard'))
const Website = lazy(() => import('../pages/Website'))
const Dns = lazy(() => import('../pages/Dns'))
const Databases = lazy(() => import('../pages/Databases'))
const TasksAlerts = lazy(() => import('../pages/TasksAlerts'))
const SecurityHub = lazy(() => import('../pages/SecurityHub'))
const Certs = lazy(() => import('../pages/Certs'))
const Files = lazy(() => import('../pages/Files'))
const Terminal = lazy(() => import('../pages/Terminal'))
const Proc = lazy(() => import('../pages/Proc'))
const Tunnel = lazy(() => import('../pages/Tunnel'))
const Nodes = lazy(() => import('../pages/Nodes'))
const SshOps = lazy(() => import('../pages/SshOps'))
const SoftStore = lazy(() => import('../pages/SoftStore'))
const McServer = lazy(() => import('../pages/McServer'))
const DockerStore = lazy(() => import('../pages/DockerStore'))
const Virtualization = lazy(() => import('../pages/Virtualization'))
const Audit = lazy(() => import('../pages/Audit'))
const Notify = lazy(() => import('../pages/Notify'))
const Users = lazy(() => import('../pages/Users'))
const Setting = lazy(() => import('../pages/Setting'))
const Hello = lazy(() => import('../pages/Hello'))
const DevKit = lazy(() => import('../pages/DevKit'))

// 页面切换性能：导航悬停预取目标页 chunk——React.lazy 首次渲染才触发 import，
// 悬停预取把「点击→白屏等待下载」压到几乎不可感知；preload 已完成的重复调用
// 由模块缓存保证幂等。
const pageImporters: Record<string, () => Promise<unknown>> = {
  '/login': () => import('../pages/Login'),
  '/dashboard': () => import('../pages/Dashboard'),
  '/website': () => import('../pages/Website'),
  '/dns': () => import('../pages/Dns'),
  '/databases': () => import('../pages/Databases'),
  '/tasks': () => import('../pages/TasksAlerts'),
  '/security': () => import('../pages/SecurityHub'),
  '/certs': () => import('../pages/Certs'),
  '/files': () => import('../pages/Files'),
  '/terminal': () => import('../pages/Terminal'),
  '/proc': () => import('../pages/Proc'),
  '/tunnel': () => import('../pages/Tunnel'),
  '/nodes': () => import('../pages/Nodes'),
  '/ssh': () => import('../pages/SshOps'),
  '/softstore': () => import('../pages/SoftStore'),
  '/mcserver': () => import('../pages/McServer'),
  '/dockerstore': () => import('../pages/DockerStore'),
  '/virtualization': () => import('../pages/Virtualization'),
  '/audit': () => import('../pages/Audit'),
  '/notify': () => import('../pages/Notify'),
  '/users': () => import('../pages/Users'),
  '/setting': () => import('../pages/Setting')
}

export function preloadPage(path: string): void {
  const load = pageImporters[path]
  if (load) void load().catch(() => { /* 预取失败静默，点击时按正常加载路径重试 */ })
}

// 给非组件调用方（如 api 层 401 跳登录）提供全局导航。
function NavigatorBridge() {
  const navigate = useNavigate()
  useEffect(() => { setNavigator((to) => navigate(to)) }, [navigate])
  return null
}

function queryToTable(search: string): PageQuery {
  const sp = new URLSearchParams(search)
  const result: PageQuery = {}
  for (const key of new Set(sp.keys())) {
    const values = sp.getAll(key)
    result[key] = values.length > 1 ? values : values[0]
  }
  return result
}

function tableToSearch(query: PageQuery): string {
  const sp = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) {
    if (value == null) continue
    if (Array.isArray(value)) value.forEach((v) => sp.append(key, v))
    else sp.set(key, value)
  }
  const qs = sp.toString()
  return qs ? `?${qs}` : ''
}

// 适配层：把 react-router 的 location/params 组装成页面约定的 PageProps。
function RoutedPage({ page: Page }: { page: ComponentType<PageProps> }) {
  const location = useLocation()
  const navigate = useNavigate()
  const params = useParams()
  const pageProps = useMemo<PageProps>(() => ({
    route: {
      path: location.pathname,
      query: queryToTable(location.search),
      params: Object.fromEntries(Object.entries(params).map(([key, value]) => [key, String(value ?? '')]))
    },
    navigate: (to) => { navigate(to) },
    replaceQuery: (query) => { navigate({ pathname: location.pathname, search: tableToSearch(query) }, { replace: true }) }
  }), [location.pathname, location.search, params, navigate])
  return (
    <PageProvider value={pageProps}>
      <Page {...pageProps} />
    </PageProvider>
  )
}

function RequireAuth({ children }: { children: ReactNode }) {
  const auth = useStore(authStore)
  useEffect(() => { if (!auth.checked) void fetchMe() }, [auth.checked])
  if (!auth.checked) return null
  if (!auth.username) return <Navigate to="/login" replace />
  return <>{children}</>
}

function RequireAdmin({ children }: { children: ReactNode }) {
  const auth = useStore(authStore)
  if (auth.role !== 'admin') return <Navigate to="/dashboard" replace />
  return <>{children}</>
}

// 页面 chunk 加载骨架：替代 fallback={null} 的整页白屏——悬停预取后 chunk 通常
// 已就位，骨架只在弱网首次进入时短暂出现，保持视觉连续。
function PageSkeleton() {
  return (
    <div className="flex flex-col gap-3" aria-hidden>
      <div className="h-9 w-64 animate-pulse rounded-lg bg-surface-tertiary" />
      <div className="h-24 animate-pulse rounded-xl bg-surface-tertiary" />
      <div className="h-64 animate-pulse rounded-xl bg-surface-tertiary" />
    </div>
  )
}

export function AppRoutes() {
  return (
    <>
      <NavigatorBridge />
      <Suspense fallback={<PageSkeleton />}>
        <Routes>
          <Route path="/login" element={<RoutedPage page={Login} />} />
          {import.meta.env.DEV ? (
            <>
              <Route path="/dev/hello" element={<RoutedPage page={Hello} />} />
              <Route path="/dev/kit" element={<RoutedPage page={DevKit} />} />
            </>
          ) : null}
          <Route
            path="/"
            element={
              <RequireAuth>
                <MainLayout />
              </RequireAuth>
            }
          >
            <Route index element={<Navigate to="/dashboard" replace />} />
            <Route path="dashboard" element={<RoutedPage page={Dashboard} />} />
            <Route path="website" element={<RoutedPage page={Website} />} />
            <Route path="dns" element={<RoutedPage page={Dns} />} />
            <Route path="databases" element={<RoutedPage page={Databases} />} />
            <Route path="tasks" element={<RoutedPage page={TasksAlerts} />} />
            <Route path="cron" element={<Navigate to="/tasks" replace />} />
            <Route path="alerts" element={<Navigate to="/tasks?tab=alerts" replace />} />
            <Route path="security" element={<RoutedPage page={SecurityHub} />} />
            <Route path="firewall" element={<Navigate to="/security?tab=firewall" replace />} />
            <Route path="certs" element={<RoutedPage page={Certs} />} />
            <Route path="files" element={<RoutedPage page={Files} />} />
            <Route path="terminal" element={<RoutedPage page={Terminal} />} />
            <Route path="proc" element={<RoutedPage page={Proc} />} />
            <Route path="tunnel" element={<RoutedPage page={Tunnel} />} />
            <Route path="nodes" element={<RoutedPage page={Nodes} />} />
            <Route path="ssh" element={<RoutedPage page={SshOps} />} />
            <Route path="softstore" element={<RoutedPage page={SoftStore} />} />
            <Route path="mcserver" element={<RoutedPage page={McServer} />} />
            <Route path="dockerstore" element={<RoutedPage page={DockerStore} />} />
            <Route path="virtualization" element={<RoutedPage page={Virtualization} />} />
            <Route path="appstore" element={<Navigate to="/softstore" replace />} />
            <Route path="audit" element={<RoutedPage page={Audit} />} />
            <Route path="notify" element={<RoutedPage page={Notify} />} />
            <Route path="users" element={<RequireAdmin><RoutedPage page={Users} /></RequireAdmin>} />
            <Route path="setting" element={<RoutedPage page={Setting} />} />
            <Route path="*" element={<Navigate to="/" replace />} />
          </Route>
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </Suspense>
    </>
  )
}
