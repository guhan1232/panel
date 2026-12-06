// virtualization-nav.test.tsx —— 导航分组与功能开关（docs/Virtualization-Plan.md §8.1）：
// 虚拟化是独立分组（站点与服务之后、系统运维之前）；页面被「侧边栏功能开关」隐藏后分组消失。
import { describe, expect, it } from 'vitest'
import { allNavGroups, filterNav, mobileNavItems } from '../../src/app/shell/nav'

describe('Virtualization nav', () => {
  it('appears as a standalone group between Sites & Services and Operations', () => {
    const groups = allNavGroups('admin')
    const labels = groups.map((g) => g.label)
    const idx = labels.indexOf('虚拟化')
    expect(idx).toBeGreaterThan(-1)
    expect(labels[idx - 1]).toBe('站点与服务')
    expect(labels[idx + 1]).toBe('系统运维')
    const item = groups[idx].items.find((x) => x.path === '/virtualization')
    expect(item?.label).toBe('虚拟机与容器')
  })

  it('disappears entirely when the page is hidden via the feature toggle', () => {
    const groups = filterNav(allNavGroups('admin'), new Set(['/virtualization']))
    expect(groups.find((g) => g.label === '虚拟化')).toBeUndefined()
  })

  it('stays visible when unrelated pages are hidden', () => {
    const groups = filterNav(allNavGroups('admin'), new Set(['/dns']))
    expect(groups.find((g) => g.label === '虚拟化')).toBeDefined()
  })

  it('is not part of the fixed mobile navigation list', () => {
    const items = mobileNavItems('admin', new Set())
    expect(items.find((x) => x.path === '/virtualization')).toBeUndefined()
  })
})