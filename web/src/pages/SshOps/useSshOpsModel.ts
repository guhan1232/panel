import { useEffect, useState } from 'react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'

export interface AuthKeyFP { type: string; fingerprint: string; comment: string }
export interface LocalSSHStatus {
  supported: boolean; running: boolean; service_name: string; port: number
  password_auth: boolean; pubkey_auth: boolean; permit_root_login: string
  current_user: string; home_dir: string; auth_keys: AuthKeyFP[] | null; config_path: string
}
export interface Keypair { public_key: string; private_key: string; fingerprint: string; key_type: string }
export interface SshAddr { ip: string; kind: 'public' | 'private' | 'ipv6'; source: 'cloud-metadata' | 'egress' | 'nic'; note: string }
export interface ConfigInfo { addresses: SshAddr[] | null; port: number; username: string; password_auth: boolean; pubkey_auth: boolean }

// addressLabel 候选地址展示标注：公网来源（云元数据/出口探测）一眼可辨。
export function addressLabel(a: SshAddr): string {
  if (a.kind === 'public') {
    if (a.source === 'cloud-metadata') return `公网 · ${a.ip}（${a.note || '云元数据'}）`
    if (a.source === 'egress') return `公网（出口探测） · ${a.ip}`
    return `公网 · ${a.ip}`
  }
  if (a.kind === 'ipv6') return `IPv6 · ${a.ip}`
  return `内网 · ${a.ip}`
}

// buildSshConfig 生成客户端连接本机的 OpenSSH 配置片段（纯函数）。
// alias 由 label 归一（空格转短横线）；密钥认证输出 IdentityFile/IdentitiesOnly。
export function buildSshConfig(opts: { label: string; hostName: string; port: number; username: string; keyAuth: boolean; identityFile: string }): string {
  const alias = opts.label.replace(/\s+/g, '-')
  const lines = [
    `# ${opts.label}`,
    `Host ${alias}`,
    `    HostName ${opts.hostName}`,
    `    Port ${opts.port}`,
    `    User ${opts.username}`
  ]
  if (opts.keyAuth) {
    lines.push(`    IdentityFile ${opts.identityFile.trim() || '~/.ssh/id_ed25519'}`)
    lines.push('    IdentitiesOnly yes')
  }
  return `${lines.join('\n')}\n`
}

const emptyStatus: LocalSSHStatus = {
  supported: true, running: false, service_name: '', port: 22,
  password_auth: true, pubkey_auth: true, permit_root_login: '', current_user: '', home_dir: '', auth_keys: [], config_path: ''
}

export function useSshOpsModel() {
  const [status, setStatus] = useState<LocalSSHStatus>(emptyStatus)
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  // 修改密码
  const [pwUser, setPwUser] = useState('root')
  const [pwForm, setPwForm] = useState({ password: '', confirm: '' })
  // 密钥登录
  const [keypair, setKeypair] = useState<Keypair | null>(null)
  const [pasteKey, setPasteKey] = useState('')
  // WEB-22：私钥来源显式化——生成密钥对后再粘贴已有私钥，部署必须使用最新输入，
  // 不能静默沿用旧生成结果。
  const [keySource, setKeySource] = useState<'generate' | 'paste'>('generate')
  const updatePasteKey = (value: string) => {
    setKeySource('paste')
    setPasteKey(value)
  }
  const [passphrase, setPassphrase] = useState('')
  // 连接配置
  const [cfgInfo, setCfgInfo] = useState<ConfigInfo | null>(null)
  const [cfgIp, setCfgIp] = useState('')
  const [cfgIdentity, setCfgIdentity] = useState('~/.ssh/id_ed25519_panel.pem')

  const loadStatus = async () => {
    setLoading(true)
    try {
      const st = await api.get('/term/localssh/status') as LocalSSHStatus | null
      // 空数据兜底：与请求异常同样按"状态不可用"处理
      if (!st) setStatus({ ...emptyStatus, supported: false })
      else setStatus(st)
    } catch { setStatus({ ...emptyStatus, supported: false }) }
    finally { setLoading(false) }
  }

  useEffect(() => {
    const timer = window.setTimeout(() => void loadStatus(), 0)
    return () => window.clearTimeout(timer)
  }, [])

  const submitPassword = async () => {
    if (pwForm.password.length < 6) return toast.warning('新密码至少 6 位')
    if (pwForm.password !== pwForm.confirm) return toast.warning('两次输入的密码不一致')
    setBusy(true)
    try {
      await api.post('/term/localssh/password', { username: pwUser.trim() || 'root', new_password: pwForm.password })
      toast.success(`已修改本机 ${pwUser.trim() || 'root'} 的登录密码`)
      setPwForm({ password: '', confirm: '' })
    } finally { setBusy(false) }
  }

  const genPair = async () => {
    setBusy(true)
    try {
      setKeypair(await api.post('/term/localssh/keygen', { key_type: 'ed25519', comment: 'panel' }) as Keypair)
      setKeySource('generate')
    } finally { setBusy(false) }
  }

  const enableKey = async () => {
    // WEB-22：按来源取私钥——粘贴来源优先用 pasteKey，生成来源用 keypair；
    // 来源切换/清空输入不得静默混用两套凭据。
    const privateKey = keySource === 'paste' ? pasteKey : (keypair?.private_key || '')
    if (!privateKey.trim()) {
      return toast.warning(keySource === 'paste' ? '请粘贴已有私钥' : '请先生成密钥对，或粘贴已有私钥')
    }
    setBusy(true)
    try {
      await api.post('/term/localssh/enable-key', { private_key: privateKey, passphrase })
      toast.success('公钥已部署到本机 authorized_keys，密钥登录已启用（来源：' + (keySource === 'paste' ? '粘贴的私钥' : '新生成密钥对') + '）')
      void loadStatus()
    } finally { setBusy(false) }
  }

  const togglePasswordAuth = async (enable: boolean) => {
    try {
      await confirmBox({
        title: enable ? '启用密码登录' : '禁用密码登录',
        content: enable ? '确认开启本机 sshd 的密码登录？' : '确认禁用本机 sshd 的密码登录？此后仅密钥可登录（已通过防自锁检查）。',
        okText: enable ? '启用' : '禁用',
        cancelText: '取消',
        danger: !enable
      })
    } catch { return }
    setBusy(true)
    try {
      await api.post('/term/localssh/password-auth', { enable })
      toast.success(enable ? '密码登录已启用' : '密码登录已禁用，生效值已验证')
      void loadStatus()
    } finally { setBusy(false) }
  }

  const loadConfigInfo = async () => {
    setBusy(true)
    try {
      const info = await api.get('/term/localssh/config-info') as ConfigInfo | null
      if (info) {
        setCfgInfo(info)
        if (!cfgIp) {
          const addrs = Array.isArray(info.addresses) ? info.addresses : []
          // 后端已按"公网（云元数据>出口）>内网>IPv6"排序，默认取首个公网
          const preferred = addrs.find((a) => a.kind === 'public') || addrs[0]
          setCfgIp(preferred ? preferred.ip : '')
        }
      }
    } finally { setBusy(false) }
  }

  const cfgOptions = (() => {
    const addrs = cfgInfo && Array.isArray(cfgInfo.addresses) ? cfgInfo.addresses : []
    return addrs.map((a) => ({ value: a.ip, label: addressLabel(a) }))
  })()

  const cfgText = cfgInfo ? buildSshConfig({
    label: `${cfgInfo.username}@local-ssh`,
    hostName: cfgIp || '<本机 IP>',
    port: cfgInfo.port,
    username: cfgInfo.username,
    keyAuth: cfgInfo.pubkey_auth,
    identityFile: cfgIdentity
  }) : ''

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
    status, loading, busy, pwUser, pwForm, keypair, pasteKey, passphrase, cfgInfo, cfgIp, cfgIdentity, cfgText, cfgOptions,
    setPwUser, setPwForm, setKeypair, setPasteKey, updatePasteKey, setPassphrase, setCfgIp, setCfgIdentity,
    loadStatus, submitPassword, genPair, enableKey, togglePasswordAuth, loadConfigInfo, copyText, downloadKey
  }
}