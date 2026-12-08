import { useState } from 'react'
import { Pagination } from '@heroui/react/pagination'

const CARD_PAGE_SIZE = 18

// 页码窗口：总页数不超过窗口宽时全部平铺，否则以当前页为中心滑动（含边界夹紧）
function pageWindow(cur: number, total: number, width = 7): number[] {
  if (total <= width) return Array.from({ length: total }, (_, index) => index + 1)
  const start = Math.max(1, Math.min(cur - Math.floor((width - 1) / 2), total - width + 1))
  return Array.from({ length: width }, (_, index) => start + index)
}

export interface CardPagerState {
  page: number
  totalPages: number
  pageSize: number
  total: number
  reset: () => void
  change: (next: number) => void
  slice: <T>(items: readonly T[]) => T[]
}

// 卡片网格前端分页状态（默认一页 18 个）。页码越界在渲染期派生夹紧：
// 筛选/数据变化导致页数减少时不会停留在空页，也不需要在 effect 里 setState。
export function useCardPager(total: number, pageSize: number = CARD_PAGE_SIZE): CardPagerState {
  const [rawPage, setRawPage] = useState(1)
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const page = Math.min(rawPage, totalPages)
  const start = (page - 1) * pageSize
  return {
    page,
    totalPages,
    pageSize,
    total,
    reset: () => setRawPage(1),
    change: (next) => setRawPage(Math.max(1, Math.min(totalPages, next))),
    slice: <T,>(items: readonly T[]): T[] => items.slice(start, start + pageSize)
  }
}

// 卡片网格分页条：多页切换靠左（网格左下角），右侧灰色统计；空数据时不渲染，单页只显示统计
export function CardPager({ pager, label }: { pager: CardPagerState; label?: string }) {
  if (pager.total <= 0) return null
  const summary = label ?? `共 ${pager.total} 项 · 第 ${pager.page} / ${pager.totalPages} 页`
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      {pager.totalPages > 1 ? (
        <Pagination className="justify-start">
          <Pagination.Content>
            <Pagination.Item>
              <Pagination.Previous isDisabled={pager.page <= 1} onPress={() => pager.change(pager.page - 1)}>
                <Pagination.PreviousIcon />上一页
              </Pagination.Previous>
            </Pagination.Item>
            {pageWindow(pager.page, pager.totalPages).map((value) => (
              <Pagination.Item key={value}>
                <Pagination.Link isActive={value === pager.page} onPress={() => pager.change(value)}>{value}</Pagination.Link>
              </Pagination.Item>
            ))}
            <Pagination.Item>
              <Pagination.Next isDisabled={pager.page >= pager.totalPages} onPress={() => pager.change(pager.page + 1)}>
                下一页<Pagination.NextIcon />
              </Pagination.Next>
            </Pagination.Item>
          </Pagination.Content>
        </Pagination>
      ) : <span aria-hidden="true" />}
      <span className="text-xs text-muted">{summary}</span>
    </div>
  )
}