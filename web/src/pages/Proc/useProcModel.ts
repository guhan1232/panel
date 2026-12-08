import { useCallback, useEffect, useRef, useState } from 'react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'

export interface ProcessRow {
  pid: number
  name: string
  cpu: number
  mem_pct: number
}

export interface ServiceRow {
  unit: string
  active: string
  sub: string
  enabled: string
  description: string
}

export function useProcModel() {
  const [tab, setTab] = useState<'procs' | 'services'>('procs')
  const [sortBy, setSortBy] = useState<'cpu' | 'mem'>('cpu')
  const [auto, setAuto] = useState(true)
  const [procs, setProcs] = useState<ProcessRow[]>([])
  const [svcs, setSvcs] = useState<ServiceRow[]>([])
  const [pLoading, setPLoading] = useState(false)
  const [sLoading, setSLoading] = useState(false)
  const reloadTimers = useRef<number[]>([])

  const loadProcs = useCallback(async (sort = sortBy) => {
    setPLoading(true)
    try {
      setProcs(await api.get('/proc/list', { params: { sort } }) as ProcessRow[])
    } finally {
      setPLoading(false)
    }
  }, [sortBy])

  const loadSvcs = useCallback(async () => {
    setSLoading(true)
    try {
      setSvcs(await api.get('/proc/services') as ServiceRow[])
    } finally {
      setSLoading(false)
    }
  }, [])

  useEffect(() => {
    const timer = window.setTimeout(() => void loadProcs(), 0)
    return () => window.clearTimeout(timer)
  }, [loadProcs])

  // WEB-20：完成后再调度（同步单飞）——慢请求下固定 interval 会重叠加载，
  // 改为上一次加载完成后再排下一轮；卸载/切 tab 时 disposed 终止链。
  useEffect(() => {
    if (!auto || tab !== 'procs') return
    let disposed = false
    let timer = 0
    const tick = async () => {
      await loadProcs()
      if (!disposed) timer = window.setTimeout(tick, 5000)
    }
    void tick()
    return () => {
      disposed = true
      window.clearTimeout(timer)
    }
  }, [auto, loadProcs, tab])

  useEffect(() => () => {
    for (const timer of reloadTimers.current) window.clearTimeout(timer)
  }, [])

  const changeSort = (next: 'cpu' | 'mem') => {
    // WEB-20：仅更新状态——loadProcs 依赖 sortBy 变化触发 useEffect 自动重载，
    // 此前手动再调一次造成双加载。
    setSortBy(next)
  }

  const changeTab = (next: 'procs' | 'services') => {
    setTab(next)
    if (next === 'services' && svcs.length === 0) void loadSvcs()
  }

  const scheduleProcsReload = () => {
    reloadTimers.current.push(window.setTimeout(() => void loadProcs(), 500))
  }

  const scheduleSvcsReload = () => {
    reloadTimers.current.push(window.setTimeout(() => void loadSvcs(), 800))
  }

  const kill = async (row: ProcessRow, force: boolean) => {
    try {
      await confirmBox({
        title: '确认',
        content: `确认${force ? '强制杀死' : '结束'}进程 ${row.pid} (${row.name})？`,
        okText: force ? '强杀' : '结束',
        danger: force
      })
    } catch {
      return
    }
    await api.post('/proc/kill', { pid: row.pid, force })
    toast.success('已发送信号')
    scheduleProcsReload()
  }

  const svcAction = async (row: ServiceRow, action: string) => {
    try {
      await confirmBox({
        title: '确认',
        content: `确认对服务 ${row.unit} 执行 ${action}？`,
        okText: '执行',
        danger: action === 'stop' || action === 'disable' || action === 'restart'
      })
    } catch {
      return
    }
    await api.post('/proc/service', { name: row.unit, action })
    toast.success('已执行')
    scheduleSvcsReload()
  }

  return {
    tab,
    sortBy,
    auto,
    procs,
    svcs,
    pLoading,
    sLoading,
    setAuto,
    changeSort,
    changeTab,
    loadProcs,
    loadSvcs,
    kill,
    svcAction
  }
}

export function svcTone(active: string): 'ok' | 'warn' | 'danger' | 'info' | 'neutral' {
  if (active === 'active') return 'ok'
  if (active === 'failed') return 'danger'
  if (active === 'activating' || active === 'deactivating' || active === 'reloading') return 'warn'
  return 'neutral'
}
