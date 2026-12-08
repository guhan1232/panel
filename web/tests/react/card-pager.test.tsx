import { act, render, renderHook, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { CardPager, useCardPager } from '../../src/components/kit/CardPager'

const forty = Array.from({ length: 40 }, (_, index) => index + 1)

function Harness({ total }: { total: number }) {
  const pager = useCardPager(total)
  return <CardPager pager={pager} />
}

describe('useCardPager', () => {
  it('默认一页 18 个：40 项分 3 页，首页切片 18 条', () => {
    const { result } = renderHook(() => useCardPager(40))
    expect(result.current.pageSize).toBe(18)
    expect(result.current.totalPages).toBe(3)
    expect(result.current.page).toBe(1)
    expect(result.current.slice(forty)).toHaveLength(18)
    expect(result.current.slice(forty)[0]).toBe(1)
  })

  it('change 到中间页：切片取第 19-36 条；末页取剩余 4 条', () => {
    const { result } = renderHook(() => useCardPager(40))
    act(() => result.current.change(2))
    expect(result.current.page).toBe(2)
    expect(result.current.slice(forty)[0]).toBe(19)
    act(() => result.current.change(3))
    expect(result.current.slice(forty)).toEqual([37, 38, 39, 40])
  })

  it('change 越界夹紧到 [1, totalPages]', () => {
    const { result } = renderHook(() => useCardPager(40))
    act(() => result.current.change(99))
    expect(result.current.page).toBe(3)
    act(() => result.current.change(0))
    expect(result.current.page).toBe(1)
  })

  it('数据变少（筛选后）时渲染期夹紧到有效末页', () => {
    const { result, rerender } = renderHook(({ total }) => useCardPager(total), { initialProps: { total: 40 } })
    act(() => result.current.change(3))
    rerender({ total: 19 })
    expect(result.current.totalPages).toBe(2)
    expect(result.current.page).toBe(2)
    rerender({ total: 5 })
    expect(result.current.page).toBe(1)
  })

  it('reset 回第 1 页', () => {
    const { result } = renderHook(() => useCardPager(40))
    act(() => result.current.change(2))
    act(() => result.current.reset())
    expect(result.current.page).toBe(1)
  })
})

describe('CardPager 组件', () => {
  it('空数据不渲染任何内容', () => {
    const { container } = render(<Harness total={0} />)
    expect(container.childNodes.length).toBe(0)
  })

  it('单页只显示统计，无翻页控件', () => {
    render(<Harness total={5} />)
    expect(screen.getByText('共 5 项 · 第 1 / 1 页')).toBeTruthy()
    expect(screen.queryByText('上一页')).toBeNull()
    expect(screen.queryByText('下一页')).toBeNull()
  })

  it('多页显示翻页控件：上一页/页码/下一页与统计', () => {
    render(<Harness total={40} />)
    expect(screen.getByText('上一页')).toBeTruthy()
    expect(screen.getByText('下一页')).toBeTruthy()
    expect(screen.getByText('共 40 项 · 第 1 / 3 页')).toBeTruthy()
    for (const page of ['1', '2', '3']) expect(screen.getByText(page)).toBeTruthy()
  })
})