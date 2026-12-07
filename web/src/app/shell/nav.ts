import type { ComponentType } from 'react'
import {
  BadgeCheck, Bell, Box, Coins, Connection, Cpu, Crosshair, FileText, Folder, Gauge, KeyRound, Monitor,
  Network, Rocket, Server, Settings, Share2, Shield, Store, Timer, Users
} from '../icons'
import { t } from '../i18n'

export interface NavItem {
  path: string
  label: string
  icon: ComponentType<{ className?: string }>
}

export interface NavGroup {
  label: string
  items: NavItem[]
}

// 侧边栏完整导航（未被「侧边栏功能开关」过滤；仪表盘/系统设置不可隐藏）。
// 终端对 viewer 隐藏、用户管理仅 admin 可见，与路由守卫保持一致。
export function allNavGroups(role: string): NavGroup[] {
  return [
    { label: t('概览'), items: [{ path: '/dashboard', label: t('仪表盘'), icon: Gauge }] },
    {
      label: t('站点与服务'),
      items: [
        { path: '/website', label: t('网站'), icon: Connection },
        { path: '/dns', label: t('域名解析'), icon: Crosshair },
        { path: '/databases', label: t('数据库'), icon: Coins },
        { path: '/softstore', label: t('软件商店'), icon: Store },
        { path: '/mcserver', label: t('MC开服'), icon: Rocket },
        { path: '/dockerstore', label: t('Docker 容器管理'), icon: Box },
        ...(role !== 'viewer' ? [{ path: '/terminal', label: t('终端'), icon: Monitor } satisfies NavItem] : [])
      ]
    },
    {
      // 虚拟化：单独分组（用户指定，§6.5）；分组下后续可再放「镜像」「网络」等页面
      label: t('虚拟化'),
      items: [{ path: '/virtualization', label: t('虚拟机与容器'), icon: Server }]
    },
    {
      label: t('系统运维'),
      items: [
        { path: '/tasks', label: t('任务告警'), icon: Timer },
        { path: '/files', label: t('文件管理'), icon: Folder },
        { path: '/proc', label: t('进程管理'), icon: Cpu },
        { path: '/tunnel', label: t('隧道穿透'), icon: Network },
        { path: '/nodes', label: t('节点管理'), icon: Share2 },
        // SSH 管理：后端与终端同权限门槛（Admin/Operator），viewer 隐藏
        ...(role !== 'viewer' ? [{ path: '/ssh', label: t('SSH 管理'), icon: KeyRound } satisfies NavItem] : []),
        { path: '/security', label: t('安全中心'), icon: Shield },
        { path: '/certs', label: t('SSL 证书'), icon: BadgeCheck }
      ]
    },
    {
      label: t('面板'),
      items: [
        { path: '/audit', label: t('审计日志'), icon: FileText },
        { path: '/notify', label: t('通知与存储'), icon: Bell },
        ...(role === 'admin' ? [{ path: '/users', label: t('用户管理'), icon: Users } satisfies NavItem] : []),
        { path: '/setting', label: t('系统设置'), icon: Settings }
      ]
    }
  ]
}

export function mobileNavItems(role: string, hidden: Set<string>): NavItem[] {
  const items: NavItem[] = [
    { path: '/dashboard', label: t('仪表盘'), icon: Gauge },
    { path: '/website', label: t('网站'), icon: Connection },
    { path: '/tasks', label: t('任务告警'), icon: Timer },
    { path: '/files', label: t('文件'), icon: Folder }
  ]
  return items.filter((item) => !hidden.has(item.path) && (item.path !== '/terminal' || role !== 'viewer'))
}

// 「侧边栏功能开关」过滤（全局设置，系统设置页可配；加载失败保持全部显示）
export function filterNav(groups: NavGroup[], hidden: Set<string>): NavGroup[] {
  return groups
    .map((group) => ({ ...group, items: group.items.filter((item) => !hidden.has(item.path)) }))
    .filter((group) => group.items.length > 0)
}
