import { useEffect, useRef, useState } from 'react'
import api from '../../api'
import { authStore } from '../../app/stores/auth'
import { useStore } from '../../app/stores/react'
import { confirmBox, toast } from '../../feedback'
import { readTextFile } from '../../utils'

export interface NodeInfo { id: number; name: string; hostname: string; os: string; arch: string; ip: string; last_seen?: string; version: string }
export interface NodeRow { node: NodeInfo; online: boolean }
export interface MetricRow { time?: string; hour?: string; cpu: number; mem_pct: number; avg_cpu?: number; avg_mem?: number; recv: number; sent: number }
export interface RemoteFile { name: string; is_dir: boolean; size: number; mode: string; mod_time: string }
export interface NodeTarget { id: number; name: string }

const wsAddress = () => `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}`
const emptySSHForm = () => ({ host: '', port: 22, user: 'root', auth_type: 'password', password: '', private_key: '', passphrase: '', name: '', server: wsAddress() })

export function useNodesModel() {
  const auth = useStore(authStore)
  const [nodes, setNodes] = useState<NodeRow[]>([])
  const [loading, setLoading] = useState(false)
  const [token, setToken] = useState('')
  const [mDlg, setMDlg] = useState(false)
  const [mRange, setMRange] = useState<'hour' | 'month'>('hour')
  const [mNode, setMNode] = useState<NodeRow | null>(null)
  const [metricHistory, setMetricHistory] = useState<Array<[number, Record<string, any>]>>([])
  const [metricLoading, setMetricLoading] = useState(false)
  const metricRequest = useRef(0)
  const [eDlg, setEDlg] = useState(false)
  const [eNode, setENode] = useState<NodeRow | null>(null)
  const [eScript, setEScript] = useState('')
  const [eTimeout, setETimeout] = useState(120)
  const [eResult, setEResult] = useState('')
  const [eRunning, setERunning] = useState(false)
  const [sDlg, setSDlg] = useState(false)
  const [sRunning, setSRunning] = useState(false)
  const [sshForm, setSSHForm] = useState(emptySSHForm)
  const [fDlg, setFDlg] = useState(false)
  const [fNode, setFNode] = useState<NodeTarget | null>(null)
  const [fPath, setFPath] = useState('/root')
  const [files, setFiles] = useState<RemoteFile[]>([])
  const [fLoading, setFLoading] = useState(false)
  const [tDlg, setTDlg] = useState(false)
  const [tNode, setTNode] = useState<NodeTarget | null>(null)

  const onlineCount = nodes.filter((node) => node.online).length
  const agentCmd = `./clupanel-agent -s ${wsAddress()} -t ${token || '<token>'} -name <节点名>`

  const load = async () => {
    setLoading(true)
    try {
      setNodes(await api.get('/nodes') as NodeRow[])
      if (authStore.get().role === 'admin') {
        try { setToken(((await api.get('/nodes/token')) as { token: string }).token) } catch { /* 非 admin 或瞬时错误忽略 */ }
      }
    } finally { setLoading(false) }
  }
  const copyCmd = async () => {
    try { await navigator.clipboard.writeText(agentCmd); toast.success('已复制') } catch { toast.warning(agentCmd) }
  }
  const regenToken = async () => {
    try { await confirmBox({ title: '重置 Token', content: '重置后已有 Agent 将无法重新连接（在连会话保留），需用新 token 重启 Agent，继续？', danger: true }) } catch { return }
    setToken(((await api.post('/nodes/token/regenerate')) as { token: string }).token)
    toast.success('已重置')
  }
  const openSSH = () => { setSSHForm(emptySSHForm()); setSDlg(true) }
  const updateSSH = <K extends keyof ReturnType<typeof emptySSHForm>>(key: K, value: ReturnType<typeof emptySSHForm>[K]) => setSSHForm((current) => ({ ...current, [key]: value }))
  const pickKeyFile = (picked: File | File[]) => {
    const file = Array.isArray(picked) ? picked[0] : picked
    if (!file) return
    void readTextFile(file).then((text) => { if (text.trim()) updateSSH('private_key', text) }).catch(() => toast.warning('读取私钥文件失败'))
  }
  const runSSHInstall = async () => {
    if (!sshForm.host.trim()) return toast.warning('请填写目标主机')
    if (sshForm.auth_type === 'password' && !sshForm.password) return toast.warning('请填写 SSH 密码')
    setSRunning(true)
    try {
      const result = await api.post('/nodes/ssh-install', sshForm, { timeout: 900000 }) as { name: string; arch: string; systemd?: boolean }
      toast.success(`节点「${result.name}」已接入（${result.arch}${result.systemd ? ' · systemd' : ''}）`)
      setSDlg(false)
      void load()
    } finally { setSRunning(false) }
  }

  const openMetrics = (row: NodeRow) => { setMNode(row); setMDlg(true); void loadMetrics(mRange, row) }
  const loadMetrics = async (range: 'hour' | 'month' = mRange, node: NodeRow | null = mNode) => {
    if (!node) return
    const request = ++metricRequest.current
    const selectedRange = range
    setMetricLoading(true)
    try {
      const rows = selectedRange === 'month'
        ? await api.get(`/nodes/${node.node.id}/metrics/hourly?days=30`) as MetricRow[]
        : await api.get(`/nodes/${node.node.id}/metrics?limit=240`) as MetricRow[]
      if (request !== metricRequest.current) return
      setMetricHistory(rows.map((row) => [new Date(selectedRange === 'month' ? row.hour || '' : row.time || '').getTime(), row]))
    } finally { if (request === metricRequest.current) setMetricLoading(false) }
  }
  const changeRange = (range: 'hour' | 'month') => { setMRange(range); if (mNode) void loadMetrics(range, mNode) }
  const closeMetrics = (open: boolean) => { setMDlg(open); if (!open) metricRequest.current++ }

  const openExec = (row: NodeRow) => { setENode(row); setEScript(''); setEResult(''); setEDlg(true) }
  const runExec = async () => {
    if (!eNode || !eScript.trim()) return toast.warning('请输入命令')
    setERunning(true)
    setEResult('')
    try {
      const result = await api.post(`/nodes/${eNode.node.id}/exec`, { script: eScript, timeout_sec: eTimeout }, { timeout: 600000 }) as { err?: string; output?: string; exit: number }
      setEResult((result.err ? `执行错误: ${result.err}\n` : '') + (result.output || '（无输出）') + `\n[exit ${result.exit}]`)
    } finally { setERunning(false) }
  }
  const del = async (row: NodeRow) => {
    try { await confirmBox({ title: '删除节点', content: `确认删除节点「${row.node.name}」？其历史指标将一并删除`, danger: true }) } catch { return }
    await api.delete(`/nodes/${row.node.id}`)
    void load()
  }

  const openFiles = (row: NodeRow) => {
    setFNode({ id: row.node.id, name: row.node.name })
    setFPath('/root')
    setFDlg(true)
    window.setTimeout(() => void loadFiles(row.node.id, '/root'), 0)
  }
  const loadFiles = async (nodeId = fNode?.id, path = fPath) => {
    if (!nodeId) return
    setFLoading(true)
    try {
      const result = await api.get(`/nodes/${nodeId}/files`, { params: { path } }) as { entries?: RemoteFile[]; path: string }
      setFiles(result.entries || [])
      setFPath(result.path)
    } catch (error) { toast.error((error as Error).message || '目录读取失败') } finally { setFLoading(false) }
  }
  const enterDir = (row: RemoteFile) => { const next = `${fPath.replace(/\/+$/, '')}/${row.name}`; setFPath(next); void loadFiles(fNode?.id, next) }
  const fUp = () => { const next = fPath.replace(/\/+$/, '').split('/').slice(0, -1).join('/') || '/'; setFPath(next); void loadFiles(fNode?.id, next) }
  const remoteFilePath = (name: string) => `${fPath.replace(/\/+$/, '')}/${name}`
  const downloadFile = async (row: RemoteFile) => {
    if (!fNode) return
    const result = await api.get(`/nodes/${fNode.id}/file`, { params: { path: remoteFilePath(row.name) } }) as { data: string }
    const binary = atob(result.data)
    const bytes = new Uint8Array(binary.length)
    for (let index = 0; index < binary.length; index++) bytes[index] = binary.charCodeAt(index)
    const url = URL.createObjectURL(new Blob([bytes]))
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = row.name
    anchor.click()
    URL.revokeObjectURL(url)
  }
  const deleteFile = async (row: RemoteFile) => {
    if (!fNode) return
    try { await confirmBox({ title: '删除', content: `确认删除远程文件「${row.name}」？（目录递归删除）`, danger: true }) } catch { return }
    await api.delete(`/nodes/${fNode.id}/file`, { params: { path: remoteFilePath(row.name), force: 1 } })
    toast.success('已删除')
    void loadFiles()
  }
  const uploadFile = async (file: File) => {
    if (!fNode) return
    try {
      const bytes = new Uint8Array(await file.arrayBuffer())
      let binary = ''
      for (let offset = 0; offset < bytes.length; offset += 8192) binary += String.fromCharCode(...bytes.subarray(offset, offset + 8192))
      await api.post(`/nodes/${fNode.id}/file`, { path: remoteFilePath(file.name), data: btoa(binary) })
      toast.success('已上传 ' + file.name)
      void loadFiles()
    } catch (error) { toast.error((error as Error).message || '上传失败') }
  }
  const openNodeTerm = (row: NodeRow) => { setTNode({ id: row.node.id, name: row.node.name }); setTDlg(true) }

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 0)
    return () => window.clearTimeout(timer)
  }, [])
  useEffect(() => () => { metricRequest.current++ }, [])

  return {
    auth, nodes, loading, token, onlineCount, agentCmd, load, copyCmd, regenToken,
    sDlg, setSDlg, sRunning, sshForm, updateSSH, pickKeyFile, openSSH, runSSHInstall,
    mDlg, closeMetrics, mRange, changeRange, loadMetrics, mNode, metricHistory, metricLoading, openMetrics,
    eDlg, setEDlg, eNode, eScript, setEScript, eTimeout, setETimeout, eResult, eRunning, openExec, runExec, del,
    fDlg, setFDlg, fNode, fPath, setFPath, files, fLoading, openFiles, loadFiles, enterDir, fUp, downloadFile, deleteFile, uploadFile,
    tDlg, setTDlg, tNode, openNodeTerm
  }
}
