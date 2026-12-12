import { useCallback, useEffect, useRef, useState } from 'react'
import api from '../../api'
import type { NodeRow } from '../Nodes/useNodesModel'

export interface DashboardCurrent {
  cpu?: number; mem_pct?: number; mem_used?: number; mem_total?: number; recv?: number; sent?: number; load1?: number; time?: string
}
export interface DashboardHost { hostname?: string; platform?: string; platform_version?: string; kernel_version?: string; kernel_arch?: string; uptime?: number }
export interface DiskRow { mount: string; used_pct: number; used: number; total: number }
export interface ProcessRow { pid: number; name: string; cpu: number; mem_pct: number }

export function useDashboardModel() {
  const [current, setCurrent] = useState<DashboardCurrent>({})
  const [host, setHost] = useState<DashboardHost>({})
  const [disks, setDisks] = useState<DiskRow[]>([])
  const [procs, setProcs] = useState<ProcessRow[]>([])
  const [history, setHistory] = useState<Array<[number, Record<string, any>]>>([])
  const [loaded, setLoaded] = useState(false)
  const [remote, setRemote] = useState(false)
  const [nodes, setNodes] = useState<NodeRow[]>([])
  const [nodeSel, setNodeSel] = useState('local')
  const [bindDlg, setBindDlg] = useState(false)
  const request = useRef(0)
  const inFlight = useRef(false)
  // NET-OPT P1-1（D3）：增量历史——记录已有最后一条的时间戳，轮询只拉新增点
  const lastTs = useRef(0)
  const selRef = useRef(nodeSel)

  const remoteNodes = nodes.filter((node) => node.node.ip !== '127.0.0.1' && node.node.ip !== '::1')

  const refresh = useCallback(async () => {
    if (inFlight.current) return
    inFlight.current = true
    const seq = ++request.current
    // 首次进入当前选中对象（或切换节点）时全量拉取，此后只拉增量
    const full = selRef.current !== nodeSel
    selRef.current = nodeSel
    try {
      if (nodeSel === 'local') {
        const qs = !full && lastTs.current ? `?since=${lastTs.current}` : ''
        const summary = await api.get(`/dashboard/summary${qs}`) as { current?: DashboardCurrent; host?: DashboardHost; disks?: DiskRow[]; procs?: ProcessRow[]; history?: Array<{ time: number } & Record<string, any>> }
        if (seq !== request.current) return
        setCurrent(summary.current || {})
        setHost(summary.host || {})
        setDisks(summary.disks || [])
        setProcs(summary.procs || [])
        setRemote(false)
        const rows = (summary.history || []).map((row) => [row.time * 1000, row] as [number, Record<string, any>])
        if (rows.length) lastTs.current = rows[rows.length - 1][0] / 1000
        // 增量点拼接到已有历史尾部；全量时直接替换，统一裁剪到 120 点
        setHistory((prev) => {
          const merged = full || prev.length === 0 ? rows : [...prev, ...rows]
          return merged.slice(-120)
        })
      } else {
        const qs = !full && lastTs.current ? `&since=${lastTs.current}` : ''
        const rows = await api.get(`/nodes/${nodeSel}/metrics?limit=120${qs}`) as Array<Record<string, any> & { time: string }>
        if (seq !== request.current) return
        const points = rows.map((row) => [new Date(row.time).getTime(), row] as [number, Record<string, any>])
        if (points.length) lastTs.current = points[points.length - 1][0] / 1000
        setHistory((prev) => {
          const merged = full || prev.length === 0 ? points : [...prev, ...points]
          return merged.slice(-120)
        })
        const node = nodes.find((item) => String(item.node.id) === nodeSel)
        setHost({ hostname: node?.node.name || '远程节点', platform: node?.node.os || '', platform_version: node?.node.arch || '', kernel_version: '' })
        const last = rows[rows.length - 1]
        setCurrent(last ? { cpu: last.cpu, mem_pct: last.mem_pct, mem_used: last.mem_used, mem_total: last.mem_total, recv: last.recv, sent: last.sent, load1: last.load1, time: last.time } : {})
        setDisks([])
        setProcs([])
        setRemote(true)
      }
      setLoaded(true)
    } finally {
      if (seq === request.current) inFlight.current = false
    }
  }, [nodeSel, nodes])

  useEffect(() => {
    let cancelled = false
    void api.get('/nodes').then((rows) => { if (!cancelled) setNodes(rows as unknown as NodeRow[]) }).catch(() => { if (!cancelled) setNodes([]) })
    return () => { cancelled = true }
  }, [])

  useEffect(() => {
    // NET-OPT P1-2（D4）：页面不可见时暂停轮询，恢复可见立即刷新一次
    const pending = request
    let timer = window.setInterval(() => void refresh(), 3000)
    const onVisibility = () => {
      window.clearInterval(timer)
      if (!document.hidden) void refresh()
      timer = window.setInterval(() => void refresh(), 3000)
    }
    document.addEventListener('visibilitychange', onVisibility)
    void refresh()
    return () => {
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', onVisibility)
      pending.current++
      inFlight.current = false
    }
  }, [refresh])

  const diskMax = disks.length ? Math.round(Math.max(...disks.map((disk) => Number(disk.used_pct) || 0))) : null
  const diskDesc = disks.length ? `挂载点用量 · 共 ${disks.length} 个挂载点` : '挂载点用量'
  const pctTone = (value?: number) => {
    const number = Number(value) || 0
    return number > 85 ? 'danger' as const : number > 70 ? 'warn' as const : 'ok' as const
  }
  const loadTone = (Number(current.load1) || 0) > 2 ? 'danger' as const : (Number(current.load1) || 0) > 1 ? 'warn' as const : 'ok' as const
  const loadPenalty = (Number(current.load1) || 0) > 2 ? 90 : (Number(current.load1) || 0) > 1 ? 75 : 0
  const worst = Math.max(Number(current.cpu) || 0, Number(current.mem_pct) || 0, diskMax || 0, loadPenalty)
  const health = !loaded ? { tone: 'neutral' as const, text: '正在采集系统指标…' } : worst > 85 ? { tone: 'danger' as const, text: '资源占用告警' } : worst > 70 ? { tone: 'warn' as const, text: '资源占用偏高' } : { tone: 'ok' as const, text: '系统运行正常' }

  return { current, host, disks, procs, history, loaded, remote, remoteNodes, nodeSel, setNodeSel, bindDlg, setBindDlg, diskMax, diskDesc, pctTone, loadTone, health, refresh }
}
