import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const { apiMock, feedbackMock } = vi.hoisted(() => ({
  apiMock: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() },
  feedbackMock: { toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() }, confirmBox: vi.fn(), promptBox: vi.fn() }
}))
vi.mock('../../src/api', () => ({ default: apiMock }))
vi.mock('../../src/feedback', () => ({ toast: feedbackMock.toast, confirmBox: feedbackMock.confirmBox, promptBox: feedbackMock.promptBox }))
vi.mock('../../src/app/page', () => ({ usePage: () => ({ route: { path: '/ssh', query: {}, params: {} }, navigate: vi.fn(), replaceQuery: vi.fn() }) }))

import { buildSshConfig, useSshOpsModel, type LocalSSHStatus } from '../../src/pages/SshOps/useSshOpsModel'

const flush = () => act(async () => {})

const status = (over: Partial<LocalSSHStatus> = {}): LocalSSHStatus => ({
  supported: true, running: true, service_name: 'sshd', port: 22,
  password_auth: true, pubkey_auth: true, permit_root_login: 'prohibit-password',
  current_user: 'root', home_dir: '/root', auth_keys: [{ type: 'ssh-ed25519', fingerprint: 'SHA256:abc', comment: 'panel' }], config_path: '/etc/ssh/sshd_config', ...over
})

const keypair = { public_key: 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample panel', private_key: '-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----\n', fingerprint: 'SHA256:abc', key_type: 'ed25519' }

beforeEach(() => {
  apiMock.get.mockReset()
  apiMock.post.mockReset()
  apiMock.put.mockReset()
  apiMock.delete.mockReset()
  feedbackMock.toast.success.mockClear()
  feedbackMock.toast.warning.mockClear()
  feedbackMock.confirmBox.mockReset()
})

afterEach(() => {
  vi.useRealTimers()
})

describe('buildSshConfig（本机连接配置）', () => {
  it('密钥认证输出 IdentityFile 与 IdentitiesOnly；别名空格转短横线', () => {
    const cfg = buildSshConfig({ label: 'Local Panel Server', hostName: '203.0.113.10', port: 2222, username: 'root', keyAuth: true, identityFile: '/home/me/key.pem' })
    expect(cfg).toContain('# Local Panel Server')
    expect(cfg).toContain('Host Local-Panel-Server')
    expect(cfg).toContain('HostName 203.0.113.10')
    expect(cfg).toContain('Port 2222')
    expect(cfg).toContain('User root')
    expect(cfg).toContain('IdentityFile /home/me/key.pem')
    expect(cfg).toContain('IdentitiesOnly yes')
  })
  it('密码认证不输出 IdentityFile；IdentityFile 留空用缺省路径', () => {
    const pw = buildSshConfig({ label: 'local', hostName: '10.0.0.5', port: 22, username: 'root', keyAuth: false, identityFile: '' })
    expect(pw).not.toContain('IdentityFile')
    expect(pw).not.toContain('IdentitiesOnly')
    const key = buildSshConfig({ label: 'local', hostName: '10.0.0.5', port: 22, username: 'root', keyAuth: true, identityFile: '   ' })
    expect(key).toContain('IdentityFile ~/.ssh/id_ed25519')
  })
})

describe('useSshOpsModel（本机 SSH 管理）', () => {
  it('初始加载状态；空库 null 兜底为不支持', async () => {
    apiMock.get.mockResolvedValue(status())
    const { result } = renderHook(() => useSshOpsModel())
    await flush()
    expect(result.current.status.running).toBe(true)
    expect(apiMock.get).toHaveBeenCalledWith('/term/localssh/status')
    apiMock.get.mockResolvedValue(null)
    await act(async () => { await result.current.loadStatus() })
    expect(result.current.status.supported).toBe(false)
  })

  it('修改密码：过短/不一致本地拦截；成功后调用接口', async () => {
    apiMock.get.mockResolvedValue(status())
    apiMock.post.mockResolvedValue({ ok: true })
    const { result } = renderHook(() => useSshOpsModel())
    await flush()
    act(() => { result.current.setPwForm({ password: '12345', confirm: '12345' }) })
    await act(async () => { await result.current.submitPassword() })
    expect(feedbackMock.toast.warning).toHaveBeenCalled()
    expect(apiMock.post).not.toHaveBeenCalled()
    act(() => { result.current.setPwForm({ password: 'NewPass123', confirm: 'NewPass999' }) })
    await act(async () => { await result.current.submitPassword() })
    expect(apiMock.post).not.toHaveBeenCalled()
    act(() => { result.current.setPwForm({ password: 'NewPass123', confirm: 'NewPass123' }) })
    await act(async () => { await result.current.submitPassword() })
    expect(apiMock.post).toHaveBeenCalledWith('/term/localssh/password', { username: 'root', new_password: 'NewPass123' })
  })

  it('启用密钥：先 keygen 再部署；粘贴模式空私钥被拦截', async () => {
    apiMock.get.mockResolvedValue(status())
    apiMock.post.mockImplementation((url: string) => url === '/term/localssh/keygen' ? Promise.resolve(keypair) : Promise.resolve({ ok: true }))
    const { result } = renderHook(() => useSshOpsModel())
    await flush()
    // 无私钥时启用被拦截
    await act(async () => { await result.current.enableKey() })
    expect(feedbackMock.toast.warning).toHaveBeenCalled()
    expect(apiMock.post).not.toHaveBeenCalled()
    // 生成密钥对后启用
    await act(async () => { await result.current.genPair() })
    expect(result.current.keypair?.fingerprint).toBe('SHA256:abc')
    await act(async () => { await result.current.enableKey() })
    expect(apiMock.post).toHaveBeenCalledWith('/term/localssh/keygen', { key_type: 'ed25519', comment: 'panel' })
    expect(apiMock.post).toHaveBeenCalledWith('/term/localssh/enable-key', { private_key: keypair.private_key, passphrase: '' })
    expect(apiMock.get).toHaveBeenCalledTimes(2) // 初始 + 状态刷新
  })

  it('密码登录开关：确认后调用接口；取消不动', async () => {
    apiMock.get.mockResolvedValue(status())
    apiMock.post.mockResolvedValue({ ok: true })
    const { result } = renderHook(() => useSshOpsModel())
    await flush()
    feedbackMock.confirmBox.mockRejectedValueOnce(new Error('cancel'))
    await act(async () => { await result.current.togglePasswordAuth(false) })
    expect(apiMock.post).not.toHaveBeenCalled()
    feedbackMock.confirmBox.mockResolvedValueOnce(null)
    await act(async () => { await result.current.togglePasswordAuth(false) })
    expect(apiMock.post).toHaveBeenCalledWith('/term/localssh/password-auth', { enable: false })
    feedbackMock.confirmBox.mockResolvedValueOnce(null)
    await act(async () => { await result.current.togglePasswordAuth(true) })
    expect(apiMock.post).toHaveBeenCalledWith('/term/localssh/password-auth', { enable: true })
  })

  it('连接配置：加载本机信息并选中首个 IP，生成配置文本', async () => {
    apiMock.get.mockResolvedValue(status())
    apiMock.get.mockImplementation((url: string) => url === '/term/localssh/status' ? Promise.resolve(status()) : Promise.resolve({ ips: ['10.0.0.5', '192.168.1.9'], port: 2222, username: 'root', password_auth: false, pubkey_auth: true }))
    const { result } = renderHook(() => useSshOpsModel())
    await flush()
    await act(async () => { await result.current.loadConfigInfo() })
    expect(result.current.cfgIp).toBe('10.0.0.5')
    expect(result.current.cfgText).toContain('HostName 10.0.0.5')
    expect(result.current.cfgText).toContain('Port 2222')
  })
})