import { useEffect, useState } from 'react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'
import type { HostInfo } from '../Terminal/term-session'
import { readTextFile } from '../../utils'

export interface Keypair { public_key: string; private_key: string; fingerprint: string; key_type: string }
export type SwitchMode = 'gen' | 'paste'

export function emptySwitchForm() {
  return { mode: 'gen' as SwitchMode, keypair: null as Keypair | null, pasteKey: '', passphrase: '' }
}

// buildSshConfig 生成 OpenSSH 客户端配置片段（纯函数）：
// 密钥认证输出 IdentityFile + IdentitiesOnly；别名取备注名，无备注回退主机名。
export function buildSshConfig(host: HostInfo, identityFile: string): string {
  const label = host.name || host.host
  const alias = label.replace(/\s+/g, '-')
  const lines = [
    `# ${label}`,
    `Host ${alias}`,
    `    HostName ${host.host}`,
    `    Port ${host.port}`,
    `    User ${host.username}`
  ]
  if (host.auth_type === 'key') {
    lines.push(`    IdentityFile ${identityFile.trim() || '~/.ssh/id_ed25519'}`)
    lines.push('    IdentitiesOnly yes')
  }
  return `${lines.join('\n')}\n`
}

export function useSshOpsModel() {
  const [hosts, setHosts] = useState<HostInfo[]>([])
  const [busy, setBusy] = useState(false)
  // 修改密码
  const [pwOpen, setPwOpen] = useState(false)
  const [pwHost, setPwHost] = useState<HostInfo | null>(null)
  const [pwForm, setPwForm] = useState({ password: '', confirm: '' })
  // 切换认证
  const [swOpen, setSwOpen] = useState(false)
  const [swHost, setSwHost] = useState<HostInfo | null>(null)
  const [swForm, setSwForm] = useState(emptySwitchForm)
  // 连接配置
  const [cfgOpen, setCfgOpen] = useState(false)
  const [cfgHost, setCfgHost] = useState<HostInfo | null>(null)
  const [cfgIdentity, setCfgIdentity] = useState('')
  // 独立生成密钥对（页头入口）
  const [genOpen, setGenOpen] = useState(false)
  const [genResult, setGenResult] = useState<Keypair | null>(null)

  const loadHosts = async () => {
    try {
      const list = await api.get('/term/hosts') as HostInfo[] | null
      setHosts(Array.isArray(list) ? list : [])
    } catch {
      setHosts([])
    }
  }

  useEffect(() => { void loadHosts() }, [])

  // ---- 修改密码 ----
  const openPassword = (host: HostInfo) => { setPwHost(host); setPwForm({ password: '', confirm: '' }); setPwOpen(true) }
  const submitPassword = async () => {
    if (!pwHost) return
    if (pwForm.password.length < 6) return toast.warning('新密码至少 6 位')
    if (pwForm.password !== pwForm.confirm) return toast.warning('两次输入的密码不一致')
    setBusy(true)
    try {
      await api.post(`/term/hosts/${pwHost.id}/password`, { new_password: pwForm.password })
      setPwOpen(false)
      toast.success(`已在 ${pwHost.host} 上修改 ${pwHost.username} 的密码，收藏凭据已同步`)
      void loadHosts()
    } finally { setBusy(false) }
  }

  // ---- 切换认证 ----
  const openSwitch = (host: HostInfo) => { setSwHost(host); setSwForm(emptySwitchForm()); setSwOpen(true) }
  const genPair = async (silent = false) => {
    setBusy(true)
    try {
      const pair = await api.post('/term/sshkeygen', { key_type: 'ed25519', comment: 'panel' }) as Keypair
      setSwForm((cur) => ({ ...cur, keypair: pair }))
      if (!silent) setGenResult(pair)
      return pair
    } finally { setBusy(false) }
  }
  const openGenStandalone = async () => {
    const pair = await genPair()
    if (pair) {
      setGenResult(pair)
      setGenOpen(true)
    }
  }
  const submitSwitch = async () => {
    if (!swHost) return
    let privateKey = swForm.pasteKey
    if (swForm.mode === 'gen') {
      if (!swForm.keypair) {
        const pair = await genPair(true)
        if (!pair) return
        privateKey = pair.private_key
      } else {
        privateKey = swForm.keypair.private_key
      }
    }
    if (!privateKey.trim()) return toast.warning('请粘贴私钥或先生成密钥对')
    setBusy(true)
    try {
      await api.post(`/term/hosts/${swHost.id}/switch-key`, { private_key: privateKey, passphrase: swForm.passphrase })
      setSwOpen(false)
      toast.success(`公钥已部署到 ${swHost.host}，认证方式已切换为密钥`)
      void loadHosts()
    } finally { setBusy(false) }
  }
  const pickPasteKeyFile = (picked: File | File[]) => {
    const file = Array.isArray(picked) ? picked[0] : picked
    if (!file) return
    void readTextFile(file).then((text) => { if (text.trim()) setSwForm((cur) => ({ ...cur, pasteKey: text })) }).catch(() => toast.warning('读取私钥文件失败'))
  }
  const switchToPassword = async (host: HostInfo) => {
    try {
      await confirmBox({ title: '切换为密码认证', content: `确认对「${host.name || host.host}」使用已保存的密码重新登录并切换认证方式？`, okText: '切换', cancelText: '取消' })
    } catch { return }
    setBusy(true)
    try {
      await api.post(`/term/hosts/${host.id}/switch-password`, {})
      toast.success('认证方式已切换为密码')
      void loadHosts()
    } finally { setBusy(false) }
  }

  // ---- 连接配置 ----
  const openConfig = (host: HostInfo) => { setCfgHost(host); setCfgIdentity(''); setCfgOpen(true) }
  const cfgText = cfgHost ? buildSshConfig(cfgHost, cfgIdentity) : ''

  // ---- 工具 ----
  const copyText = async (text: string, what: string) => {
    if (!navigator.clipboard) return toast.warning('浏览器未开放剪贴板，请手动复制')
    try {
      await navigator.clipboard.writeText(text)
      toast.success(`${what}已复制`)
    } catch { toast.warning('复制被浏览器拒绝，请手动选择复制') }
  }
  const downloadKey = (pem: string, filename: string) => {
    const blob = new Blob([pem], { type: 'text/plain' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = filename
    a.click()
    URL.revokeObjectURL(url)
  }

  return {
    hosts, busy, pwOpen, pwHost, pwForm, swOpen, swHost, swForm, cfgOpen, cfgHost, cfgIdentity, cfgText, genOpen, genResult,
    setPwOpen, setPwForm, setSwOpen, setSwForm, setCfgOpen, setCfgIdentity, setGenOpen, setGenResult,
    loadHosts, openPassword, submitPassword, openSwitch, genPair, openGenStandalone, submitSwitch, pickPasteKeyFile,
    switchToPassword, openConfig, copyText, downloadKey
  }
}