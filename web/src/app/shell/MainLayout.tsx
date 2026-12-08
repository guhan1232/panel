import { useEffect, useMemo, useState } from 'react'
import { Outlet, useLocation, useNavigate } from 'react-router'
import api from '../../api'
import { AppBindDialog } from '../../components/AppBindDialog'
import { Drawer, DropdownMenu, Tooltip } from '../../components/kit'
import { ChevronDown, Ellipsis, LogOut, Menu, Moon, PanelLeftClose, PanelLeftOpen, Shield, Smartphone, Sun } from '../icons'
import { useStore } from '../stores/react'
import { authStore, logout } from '../stores/auth'
import { brandStore, loadBrand } from '../stores/brand'
import { themeStore, toggleTheme } from '../stores/theme'
import { metaForPath } from './meta'
import { preloadPage } from '../router'
import { allNavGroups, filterNav, mobileNavItems, type NavItem, type NavGroup } from './nav'

// 折叠持久化键与移动断点保持与旧外壳一致（wm_rail_mini / 900px）。
const MOBILE_QUERY = '(max-width: 900px)'

function useIsMobile(): boolean {
  const [isMobile, setIsMobile] = useState(() => window.matchMedia(MOBILE_QUERY).matches)
  useEffect(() => {
    const mql = window.matchMedia(MOBILE_QUERY)
    const onChange = (event: MediaQueryListEvent) => {
      setIsMobile(event.matches)
    }
    mql.addEventListener('change', onChange)
    return () => mql.removeEventListener('change', onChange)
  }, [])
  return isMobile
}

function NavList({ groups, collapsed, onNavigate }: { groups: NavGroup[]; collapsed: boolean; onNavigate: () => void }) {
  const location = useLocation()
  const navigate = useNavigate()
  return (
    <>
      {groups.map((group) => (
        <div key={group.label} className="mt-3 first:mt-0">
          {!collapsed && <div className="px-2 pb-1.5 text-[11px] text-muted">{group.label}</div>}
          {group.items.map((item: NavItem) => {
            const Icon = item.icon
            const active = location.pathname === item.path
            return (
              <button
                key={item.path}
                type="button"
                title={collapsed ? item.label : undefined}
                aria-label={collapsed ? item.label : undefined}
                aria-current={active ? 'page' : undefined}
                onMouseEnter={() => preloadPage(item.path)} /* 页面切换性能：悬停预取目标页 chunk，消除点击后白屏等待 */
                onFocus={() => preloadPage(item.path)}
                onClick={() => {
                  preloadPage(item.path)
                  navigate(item.path)
                  onNavigate()
                }}
                className={`flex h-9 w-full items-center gap-2 rounded-lg text-left text-[13px] transition-colors ${
                  collapsed ? 'justify-center px-0' : 'px-2'
                } ${active ? 'bg-accent-soft font-semibold text-accent' : 'text-foreground/75 hover:bg-surface-tertiary hover:text-foreground'}`}
              >
                <span className="grid w-[18px] shrink-0 place-items-center">
                  <Icon className="size-[15px]" />
                </span>
                {!collapsed && <span className="min-w-0 truncate">{item.label}</span>}
              </button>
            )
          })}
        </div>
      ))}
    </>
  )
}

export function MainLayout() {
  const auth = useStore(authStore)
  const theme = useStore(themeStore)
  const brand = useStore(brandStore)
  const location = useLocation()
  const navigate = useNavigate()
  const isMobile = useIsMobile()

  const [collapsed, setCollapsed] = useState(() => localStorage.getItem('wm_rail_mini') === '1')
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [bindDlg, setBindDlg] = useState(false)
  const [hiddenNav, setHiddenNav] = useState<Set<string>>(new Set())
  const [secure] = useState(() => window.location.protocol === 'https:')

  // 路由变化与跨断点时收起抽屉：渲染期受控调整（React 官方推荐的 effect 替代）
  const locationKey = `${location.pathname}?${location.search}`
  const [lastLocationKey, setLastLocationKey] = useState(locationKey)
  if (locationKey !== lastLocationKey) {
    setLastLocationKey(locationKey)
    setDrawerOpen(false)
  }
  const [prevIsMobile, setPrevIsMobile] = useState(isMobile)
  if (prevIsMobile !== isMobile) {
    setPrevIsMobile(isMobile)
    if (!isMobile) setDrawerOpen(false)
  }

  useEffect(() => { void loadBrand() }, [])
  useEffect(() => {
    let cancelled = false
    api.get('/setting/nav').then((data: any) => {
      if (!cancelled) setHiddenNav(new Set(data?.hidden || []))
    }).catch(() => { /* 保持全部显示 */ })
    return () => { cancelled = true }
  }, [])
  const brandName = brand.name || '寒语馨面板'
  const groups = useMemo(() => filterNav(allNavGroups(auth.role), hiddenNav), [auth.role, hiddenNav])
  const mobileItems = useMemo(() => mobileNavItems(auth.role, hiddenNav), [auth.role, hiddenNav])
  const meta = metaForPath(location.pathname)

  const toggleRail = () => {
    setCollapsed((value) => {
      localStorage.setItem('wm_rail_mini', value ? '0' : '1')
      return !value
    })
  }

  const onCommand = (cmd: string) => {
    if (cmd === 'bindapp') setBindDlg(true)
    if (cmd === 'theme') toggleTheme()
    if (cmd === 'logout') void logout().then(() => navigate('/login'))
  }

  return (
    <div className="flex h-full min-h-full bg-background">
      {/* 导航轨（桌面） */}
      {!isMobile && (
        <aside className={`flex shrink-0 flex-col border-r border-border bg-surface transition-[width] duration-200 ${collapsed ? 'w-[60px]' : 'w-[216px]'}`}>
          <div className="flex h-12 shrink-0 items-center gap-2 border-b border-separator px-3">
            <span className="grid size-6 shrink-0 place-items-center rounded-md bg-accent text-[13px] font-bold text-accent-foreground">
              {brandName.slice(0, 1)}
            </span>
            {!collapsed && <span className="min-w-0 truncate text-sm font-semibold tracking-tight">{brandName}</span>}
            <button
              type="button"
              className="ml-auto grid size-7 shrink-0 place-items-center rounded-lg text-muted hover:bg-surface-tertiary hover:text-foreground"
              title={collapsed ? '展开菜单' : '折叠菜单'}
              aria-label={collapsed ? '展开菜单' : '折叠菜单'}
              onClick={toggleRail}
            >
              {collapsed ? <PanelLeftOpen className="size-4" /> : <PanelLeftClose className="size-4" />}
            </button>
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto p-2">
            <NavList groups={groups} collapsed={collapsed} onNavigate={() => setDrawerOpen(false)} />
          </div>
          {!collapsed && (
            <div className="flex shrink-0 items-center gap-1.5 border-t border-separator px-3 py-3 text-[11px] text-muted">
              <Shield className="size-3.5" />全部写操作均被审计
            </div>
          )}
        </aside>
      )}

      {/* 移动端抽屉导航 */}
      <Drawer open={drawerOpen} title={brandName} width={264} side="left" onOpenChange={setDrawerOpen}>
        <nav aria-label="站内导航">
          <NavList groups={groups} collapsed={false} onNavigate={() => setDrawerOpen(false)} />
        </nav>
      </Drawer>

      <div className="flex min-w-0 flex-1 flex-col">
        {/* 顶栏 */}
        <header className="flex h-12 shrink-0 items-center justify-between gap-3 border-b border-separator bg-surface px-5 max-[900px]:px-3">
          <div className="flex min-w-0 items-center gap-2">
            {isMobile && (
              <button
                type="button"
                className="grid size-7 shrink-0 place-items-center rounded-lg text-muted hover:bg-surface-tertiary hover:text-foreground"
                aria-label="打开导航"
                onClick={() => setDrawerOpen(true)}
              >
                <Menu className="size-4" />
              </button>
            )}
            <div className="flex min-w-0 items-center gap-1.5 text-[13px] text-muted">
              <span className="shrink-0">{meta?.group || '面板'}</span>
              <span className="text-muted/60">/</span>
              <span className="min-w-0 truncate font-semibold text-foreground">{meta?.title || ''}</span>
            </div>
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            <span
              className={`inline-flex h-6 items-center gap-1.5 rounded-full px-2.5 text-xs font-medium max-[900px]:hidden ${
                secure ? 'bg-success-soft text-success' : 'bg-warning-soft text-warning'
              }`}
            >
              <i className="size-1.5 rounded-full bg-current opacity-80" aria-hidden />
              {secure ? '安全连接' : '明文连接'}
            </span>
            <Tooltip title="绑定 APP">
              <button
                type="button"
                className="grid size-7 place-items-center rounded-lg text-muted hover:bg-surface-tertiary hover:text-foreground"
                aria-label="绑定 APP"
                onClick={() => setBindDlg(true)}
              >
                <Smartphone className="size-4" />
              </button>
            </Tooltip>
            <Tooltip title={theme.dark ? '切换到亮色' : '切换到暗色'}>
              <button
                type="button"
                className="grid size-7 place-items-center rounded-lg text-muted hover:bg-surface-tertiary hover:text-foreground"
                aria-label={theme.dark ? '切换到亮色' : '切换到暗色'}
                onClick={toggleTheme}
              >
                {theme.dark ? <Sun className="size-4" /> : <Moon className="size-4" />}
              </button>
            </Tooltip>
            <DropdownMenu
              triggerClassName="ml-0.5 flex h-7 items-center gap-1.5 rounded-full py-0 pl-1 pr-2 hover:bg-surface-tertiary"
              trigger={
                <>
                  <span className="grid size-5 place-items-center rounded-full bg-accent text-[11px] font-bold text-accent-foreground">
                    {(auth.username || 'U').slice(0, 1).toUpperCase()}
                  </span>
                  <span className="max-w-[120px] truncate text-[13px] font-medium text-foreground">{auth.username}</span>
                  <ChevronDown className="size-3 text-muted" />
                </>
              }
              items={[
                { id: 'bindapp', label: '绑定 APP', icon: Smartphone },
                { id: 'theme', label: theme.dark ? '亮色外观' : '暗色外观', icon: theme.dark ? Sun : Moon },
                { id: 'logout', label: '退出登录', icon: LogOut, variant: 'danger' }
              ]}
              onAction={onCommand}
            />
          </div>
        </header>

        {/* 内容区（页面自带 <main>，外壳只做布局容器） */}
        <div className="min-h-0 flex-1 overflow-auto p-4 max-[900px]:px-3 max-[900px]:py-3 max-[900px]:pb-[72px]">
          <div className="flex min-w-0 flex-col gap-3">
            <Outlet />
          </div>
        </div>
      </div>

      {/* 移动端底栏 */}
      <nav aria-label="快捷导航" className="fixed inset-x-0 bottom-0 z-30 hidden border-t border-separator bg-surface max-[900px]:flex">
        {mobileItems.map((item) => {
          const Icon = item.icon
          const active = location.pathname === item.path
          return (
            <button
              key={item.path}
              type="button"
              aria-current={active ? 'page' : undefined}
              onClick={() => navigate(item.path)}
              className={`flex flex-1 flex-col items-center gap-0.5 py-2 pb-2.5 text-[11px] ${active ? 'text-accent' : 'text-muted'}`}
            >
              <Icon className="size-4" />
              <span>{item.label}</span>
            </button>
          )
        })}
        <button
          type="button"
          onClick={() => setDrawerOpen(true)}
          className="flex flex-1 flex-col items-center gap-0.5 py-2 pb-2.5 text-[11px] text-muted"
        >
          <Ellipsis className="size-4" />
          <span>更多</span>
        </button>
      </nav>

      <AppBindDialog open={bindDlg} onOpenChange={setBindDlg} />
    </div>
  )
}
