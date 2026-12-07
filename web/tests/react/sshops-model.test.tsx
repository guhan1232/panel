import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const { apiMock, feedbackMock } = vi.hoisted(() => ({
  apiMock: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() },
  feedbackMock: { toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() }, confirmBox: vi.fn(), promptBox: vi.fn() }
}))
vi.mock('../../src/api', () => ({ default: apiMock }))
vi.mock('../../src/feedback', () => ({ toast: feedbackMock.toast, confirmBox: feedbackMock.confirmBox, promptBox: feedbackMock.promptBox }))
vi.mock('../../src/app/page', () => ({ usePage: () => ({ route: { path: '/ssh', query: {}, params: {} }, navigate: vi.fn(), replaceQuery: vi.fn() }) }))

import { buildSshConfig, emptySwitchForm, useSshOpsModel } from '../../src/pages/SshOps/useSshOpsModel'
import type { HostInfo } from '../../src/pages/Terminal/term-session'

const flush = () => act(async () => {})

const host = (over: Partial<HostInfo> = {}): HostInfo => ({
  id: 1, name: '生产 Web', host: '203.0.113.10', port: 22, username: 'root',
  auth_type: 'password', has_password: true, has_key: false, sort: 0, ...over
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

describe('buildSshConfig', () => {
  it('密码认证不输出 IdentityFile；密钥认证输出 IdentityFile 与 IdentitiesOnly', () => {
    const pw = buildSshConfig(host(), '')
    expect(pw).toContain('# 生产 Web')
    expect(pw).toContain('Host 生产-Web')
    expect(pw).toContain('HostName 203.0.113.10')
    expect(pw).toContain('Port 22')
    expect(pw).toContain('User root')
    expect(pw).not.toContain('IdentityFile')
    expect(pw).not.toContain('IdentitiesOnly')
    const key = buildSshConfig(host({ auth_type: 'key' }), '/home/me/key.pem')
    expect(key).toContain('IdentityFile /home/me/key.pem')
    expect(key).toContain('IdentitiesOnly yes')
  })
  it('无备注名回退主机名作别名；IdentityFile 留空用缺省路径', () => {
    const cfg = buildSshConfig(host({ name: '', host: '10.0.0.5', auth_type: 'key' }), '   ')
    expect(cfg).toContain('Host 10.0.0.5')
    expect(cfg).toContain('IdentityFile ~/.ssh/id_ed25519')
  })
})

describe('useSshOpsModel', () => {
  it('初始加载主机列表并对空库 null 兜底', async () => {
    apiMock.get.mockResolvedValue([host()])
    const { result } = renderHook(() => useSshOpsModel())
    await flush()
    expect(result.current.hosts).toHaveLength(1)
    expect(apiMock.get).toHaveBeenCalledWith('/term/hosts')
    apiMock.get.mockResolvedValue(null)
    await act(async () => { await result.current.loadHosts() })
    expect(result.current.hosts).toEqual([])
  })

  it('修改密码：过短/不一致被本地拦截，成功后调用接口并刷新', async () => {
    apiMock.get.mockResolvedValue([host()])
    apiMock.post.mockResolvedValue({ ok: true })
    const { result } = renderHook(() => useSshOpsModel())
    await flush()
    act(() => { result.current.openPassword(host()) })
    act(() => { result.current.setPwForm({ password: '123', confirm: '123' }) })
    await act(async () => { await result.current.submitPassword() })
    expect(feedbackMock.toast.warning).toHaveBeenCalled()
    expect(apiMock.post).not.toHaveBeenCalled()
    act(() => { result.current.setPwForm({ password: 'NewPass123', confirm: 'NewPass999' }) })
    await act(async () => { await result.current.submitPassword() })
    expect(feedbackMock.toast.warning).toHaveBeenCalled()
    expect(apiMock.post).not.toHaveBeenCalled()
    act(() => { result.current.setPwForm({ password: 'NewPass123', confirm: 'NewPass123' }) })
    await act(async () => { await result.current.submitPassword() })
    expect(apiMock.post).toHaveBeenCalledWith('/term/hosts/1/password', { new_password: 'NewPass123' })
    expect(apiMock.get).toHaveBeenCalledTimes(2) // 初始 + 刷新
  })

  it('切换为密钥：生成模式先 keygen 再部署；粘贴模式空私钥被拦截', async () => {
    apiMock.get.mockResolvedValue([host()])
    apiMock.post.mockImplementation((url: string) => url === '/term/sshkeygen' ? Promise.resolve(keypair) : Promise.resolve({ ok: true }))
    const { result } = renderHook(() => useSshOpsModel())
    await flush()
    act(() => { result.current.openSwitch(host()) })
    // 粘贴模式空私钥
    act(() => { result.current.setSwForm({ ...emptySwitchForm(), mode: 'paste' }) })
    await act(async () => { await result.current.submitSwitch() })
    expect(feedbackMock.toast.warning).toHaveBeenCalled()
    expect(apiMock.post).not.toHaveBeenCalled()
    // 生成模式：submitSwitch 内自动 keygen 并部署
    act(() => { result.current.setSwForm(emptySwitchForm()) })
    await act(async () => { await result.current.submitSwitch() })
    expect(apiMock.post).toHaveBeenCalledWith('/term/sshkeygen', { key_type: 'ed25519', comment: 'panel' })
    expect(apiMock.post).toHaveBeenCalledWith('/term/hosts/1/switch-key', { private_key: keypair.private_key, passphrase: '' })
    expect(result.current.swForm.keypair?.fingerprint).toBe('SHA256:abc')
  })

  it('切回密码：确认后调用接口；取消则不动', async () => {
    apiMock.get.mockResolvedValue([host({ auth_type: 'key', has_key: true })])
    apiMock.post.mockResolvedValue({ ok: true })
    const { result } = renderHook(() => useSshOpsModel())
    await flush()
    feedbackMock.confirmBox.mockRejectedValueOnce(new Error('cancel'))
    await act(async () => { await result.current.switchToPassword(host({ auth_type: 'key', has_key: true })) })
    expect(apiMock.post).not.toHaveBeenCalled()
    feedbackMock.confirmBox.mockResolvedValueOnce(null)
    await act(async () => { await result.current.switchToPassword(host({ auth_type: 'key', has_key: true })) })
    expect(apiMock.post).toHaveBeenCalledWith('/term/hosts/1/switch-password', {})
    expect(feedbackMock.toast.success).toHaveBeenCalled()
  })

  it('独立生成密钥对入口：结果进入 genResult 并弹窗', async () => {
    apiMock.get.mockResolvedValue([])
    apiMock.post.mockResolvedValue(keypair)
    const { result } = renderHook(() => useSshOpsModel())
    await flush()
    await act(async () => { await result.current.openGenStandalone() })
    expect(result.current.genOpen).toBe(true)
    expect(result.current.genResult?.public_key).toContain('ssh-ed25519')
  })
})