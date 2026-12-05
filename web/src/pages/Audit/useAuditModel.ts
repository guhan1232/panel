import { useCallback, useEffect, useRef, useState } from 'react'
import api from '../../api'
import { authStore } from '../../app/stores/auth'
import { useStore } from '../../app/stores/react'

export interface AuditRow {
  id?: number
  time?: string
  created_at?: string
  username?: string
  role?: string
  action?: string
  method?: string
  path?: string
  ip?: string
  status?: number
  cost_ms?: number
  body?: string
  ip_location?: string
  ip_isp?: string
}

export interface AuditFilters {
  method?: string
  q: string
  username: string
}

export function useAuditModel() {
  const auth = useStore(authStore)
  const [items, setItems] = useState<AuditRow[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [size, setSize] = useState(20)
  const [loading, setLoading] = useState(false)
  const [filters, setFilters] = useState<AuditFilters>({ q: '', username: '' })
  const params = useRef({ page, size, filters })

  useEffect(() => {
    params.current = { page, size, filters }
  }, [filters, page, size])

  const load = useCallback(async (override: Partial<typeof params.current> = {}) => {
    const current = { ...params.current, ...override }
    setLoading(true)
    try {
      const data: any = await api.get('/audit/list', {
        params: {
          page: current.page,
          size: current.size,
          method: current.filters.method || '',
          q: current.filters.q || '',
          username: current.filters.username || ''
        }
      })
      setItems(data.items || [])
      setTotal(Number(data.total) || 0)
    } catch {
      setItems([])
      setTotal(0)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 0)
    return () => window.clearTimeout(timer)
  }, [load])

  const updateFilter = (key: keyof AuditFilters, value: string) => setFilters((current) => ({ ...current, [key]: value }))

  const search = () => {
    setPage(1)
    void load({ page: 1, filters })
  }

  const reset = () => {
    const next = { q: '', username: '' }
    setFilters(next)
    setPage(1)
    void load({ page: 1, filters: next })
  }

  const changePage = (next: number) => {
    setPage(next)
    void load({ page: next })
  }

  const changeSize = (next: number) => {
    setSize(next)
    setPage(1)
    void load({ page: 1, size: next })
  }

  const exportCSV = async () => {
    try {
      const blob = await api.get('/audit/export', { responseType: 'blob' }) as Blob
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = url
      anchor.download = `audit-${new Date().toISOString().slice(0, 10)}.csv`
      anchor.click()
      URL.revokeObjectURL(url)
    } catch {
      /* 错误弹窗由 axios 拦截器统一处理 */
    }
  }

  return {
    auth,
    items,
    total,
    page,
    size,
    loading,
    filters,
    updateFilter,
    search,
    reset,
    changePage,
    changeSize,
    reload: () => load(),
    exportCSV
  }
}

export const roleLabels: Record<string, string> = { admin: '管理员', operator: '操作员', viewer: '只读' }
export const roleTones: Record<string, 'ok' | 'warn' | 'danger' | 'info' | 'neutral'> = { admin: 'danger', operator: 'info', viewer: 'neutral' }
export const methodTones: Record<string, 'ok' | 'warn' | 'danger' | 'info' | 'neutral'> = { GET: 'neutral', POST: 'info', PUT: 'warn', DELETE: 'danger' }
