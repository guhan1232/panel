import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const { apiMock } = vi.hoisted(() => ({ apiMock: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() } }))
vi.mock('../../src/api', () => ({ default: apiMock }))
vi.mock('../../src/feedback', () => ({ toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() }, confirmBox: vi.fn(), promptBox: vi.fn() }))
vi.mock('../../src/app/page', () => ({ usePage: () => ({ route: { query: {} }, replaceQuery: vi.fn(), navigate: vi.fn() }) }))
vi.mock('@xterm/xterm', () => ({ Terminal: vi.fn().mockImplementation(() => ({ loadAddon: vi.fn(), onData: vi.fn(), open: vi.fn(), dispose: vi.fn(), writeln: vi.fn(), write: vi.fn(), attachCustomKeyEventHandler: vi.fn() })) }))
vi.mock('@xterm/addon-fit', () => ({ FitAddon: vi.fn().mockImplementation(() => ({ fit: vi.fn() })) }))
vi.mock('@xterm/addon-clipboard', () => ({ ClipboardAddon: vi.fn() }))

import { confirmBox, toast } from '../../src/feedback'
import { authStore } from '../../src/app/stores/auth'
import { useVirtualizationModel, type CheckData, type InstItem } from '../../src/pages/Virtualization/useVirtualizationModel'

// 后端 /virt/check 响应样例（16 核 32G 裸金属：分档 2、KVM/LXC 门槛全过）
const checkData: CheckData = {
  host: { cpu: 16, mem_total_gb: 32, disk_total_gb: 500, disk_free_gb: 400, os_id: 'debian', os_ver: '13', os_major: 13, os_pretty: 'Debian GNU/Linux 13', kvm_dev: true, user_ns: true, cgroup_mounted: true, subuid: true },
  max_instance: { cpu: 8, mem_gb: 16, disk_gb: 250 },
  max_tier: 2, installed_count: 1, installed: ['lxc'],
  allocable_mem_gb: 26.75, reserve_gb: 5.25,
  engines: [
    { kind: 'lxc', name: 'LXC 容器', display: true, usable: true, installed: true, state: 'installed', version: '6.0.0', items: [], reason: '', caps: { container: true, vm: false, graph_console: false, serial_console: true, port_forward: false, os_list: ['Debian', 'Ubuntu'] }, installed_count: 1 },
    { kind: 'kvm', name: 'KVM 虚拟机', display: true, usable: true, installed: false, state: 'not_installed', version: '', items: [], reason: '', caps: { container: false, vm: true, graph_console: true, serial_console: true, port_forward: false, os_list: [] }, installed_count: 0 },
    { kind: 'incus', name: 'Incus', display: true, usable: true, installed: false, state: 'not_installed', version: '', items: [], reason: '', caps: { container: true, vm: true, graph_console: false, serial_console: true, port_forward: true, os_list: [] }, installed_count: 0 }
  ],
  config: { kvm: { cpu: 8, mem_gb: 16, disk_gb: 200 }, lxc: { cpu: 8, mem_gb: 6, disk_gb: 100 }, tier_cpu: 8, tier_mem_gb: 16, base_reserve_gb: 4, overhead: { kvm: 0.5, lxc: 0.25, incus: 1 }, storage_dir: '', image_remote: 'https://images.linuxcontainers.org' },
  running_vm_mem_gb: 0
}
const inst = (over: Partial<InstItem> = {}): InstItem => ({
  id: 1, engine: 'lxc', engine_name: 'LXC 容器', type: 'container', name: 'web1', uuid: '',
  vcpu: 2, memory_mb: 1024, disk_gb: 10, status: 'stopped', ips: [], os: 'debian 12', updated_at: '',
  ...over
})

beforeEach(() => {
  apiMock.get.mockReset().mockImplementation(async (url: string) => {
    if (url === '/virt/check') return checkData
    if (url === '/virt/instances') return [inst({})]
    if (url === '/virt/images') return { items: [], builtin_cloud: [] }
    if (url === '/virt/tasks') return []
    return []
  })
  apiMock.post.mockReset().mockResolvedValue({})
  apiMock.put.mockReset().mockResolvedValue({})
  apiMock.delete.mockReset().mockResolvedValue({})
  vi.mocked(confirmBox).mockReset().mockRejectedValue('cancel')
  authStore.set({ username: 'admin', role: 'admin', checked: true })
})

async function mounted() {
  const hook = renderHook(() => useVirtualizationModel())
  await waitFor(() => expect(apiMock.get).toHaveBeenCalledWith('/virt/check'))
  await waitFor(() => expect(hook.result.current.checkLoading).toBe(false))
  return hook
}

// 本项目 vitest 未开 globals:true，testing-library 的自动 cleanup 不生效；
// 本 hook 挂有轮询 interval，测试结束后必须显式卸载，否则定时器在环境销毁后
// 触发 setState → "window is not defined" unhandled rejection（CI 上直接失败）。
afterEach(() => { cleanup() })

describe('Virtualization', () => {
  it('loads check report, instances and images on mount', async () => {
    const { result } = await mounted()
    expect(result.current.check?.max_tier).toBe(2)
    expect(result.current.check?.max_instance.cpu).toBe(8)
    expect(result.current.insts).toHaveLength(1)
    expect(result.current.usableEngines).toHaveLength(3)
    expect(result.current.isAdmin).toBe(true)
  })

  it('rejects invalid instance name without calling the API', async () => {
    const { result } = await mounted()
    act(() => result.current.updateCreate('name', 'Bad Name!'))
    await act(async () => { await result.current.createInstance() })
    expect(toast.warning).toHaveBeenCalled()
    expect(apiMock.post).not.toHaveBeenCalled()
  })

  it('submits create payload for LXC with memory converted to MB', async () => {
    const { result } = await mounted()
    act(() => {
      result.current.updateCreate('engine', 'lxc')
      result.current.updateCreate('name', 'web1')
      result.current.updateCreate('vcpu', 2)
      result.current.updateCreate('memGB', 1.5)
      result.current.updateCreate('diskGB', 10)
    })
    await act(async () => { await result.current.createInstance() })
    expect(apiMock.post).toHaveBeenCalledWith('/virt/instances', expect.objectContaining({
      engine: 'lxc', type: 'container', name: 'web1', memory_mb: 1536, disk_gb: 10
    }), expect.anything())
  })

  it('refuses KVM cloud creation without password and ISO mode without image', async () => {
    const { result } = await mounted()
    act(() => { result.current.updateCreate('engine', 'kvm'); result.current.updateCreate('name', 'vm1') })
    await act(async () => { await result.current.createInstance() })
    expect(toast.warning).toHaveBeenCalledWith('请选择云镜像')
    act(() => { result.current.updateCreate('image', 'debian-12-generic-amd64.qcow2') })
    await act(async () => { await result.current.createInstance() })
    expect(toast.warning).toHaveBeenCalledWith('请填写注入密码（cloud-init）')
    expect(apiMock.post).not.toHaveBeenCalled()
  })

  it('starts an engine install via admin endpoint', async () => {
    const { result } = await mounted()
    await act(async () => { await result.current.install('kvm') })
    expect(apiMock.post).toHaveBeenCalledWith('/virt/engines/kvm/install', {}, expect.anything())
  })

  it('asks twice before deleting an instance and passes disks=1 when confirmed', async () => {
    vi.mocked(confirmBox).mockResolvedValueOnce('confirm').mockResolvedValueOnce('confirm')
    const { result } = await mounted()
    await act(async () => { await result.current.removeInst(inst({})) })
    expect(apiMock.delete).toHaveBeenCalledWith('/virt/instances/1', { params: { disks: 1 } })
    expect(confirmBox).toHaveBeenCalledTimes(2)
  })

  it('keeps disks when the second confirmation is declined', async () => {
    vi.mocked(confirmBox).mockResolvedValueOnce('confirm').mockRejectedValueOnce('cancel')
    const { result } = await mounted()
    await act(async () => { await result.current.removeInst(inst({})) })
    expect(apiMock.delete).toHaveBeenCalledWith('/virt/instances/1', { params: {} })
  })

  it('saves custom thresholds and restores defaults in the settings dialog', async () => {
    const { result } = await mounted()
    act(() => result.current.openSettings())
    act(() => result.current.updateSettings({ kvm: { cpu: 12, mem_gb: 24, disk_gb: 300 } }))
    await act(async () => { await result.current.saveSettings() })
    expect(apiMock.put).toHaveBeenCalledWith('/virt/config', expect.objectContaining({
      kvm: { cpu: 12, mem_gb: 24, disk_gb: 300 }
    }))
  })

  it('validates forward ports before submitting', async () => {
    const { result } = await mounted()
    act(() => { result.current.setDlgForwards(inst({ engine: 'incus' })) })
    act(() => { result.current.setFwdForm({ listen_port: 80, target_port: 8080, protocol: 'tcp' }) })
    await act(async () => { await result.current.addForward() })
    expect(toast.warning).toHaveBeenCalled()
    expect(apiMock.post).not.toHaveBeenCalled()
  })

  // ---- 内置镜像下载源区分（官方/清华/中科大，未收录的源拒绝提交） ----
  const debianImg = {
    name: 'debian-12-generic-amd64.qcow2', os: 'debian12', arch: 'amd64',
    url: 'https://cloud.debian.org/images/cloud/bookworm/latest/debian-12-generic-amd64.qcow2',
    mirrors: [{ id: 'ustc' as const, name: '中科大镜像站', url: 'https://mirrors.ustc.edu.cn/debian-cdimage/cloud/bookworm/latest/debian-12-generic-amd64.qcow2' }]
  }

  it('downloads builtin image from the official source by default', async () => {
    const { result } = await mounted()
    await act(async () => { await result.current.downloadBuiltin(debianImg) })
    expect(apiMock.post).toHaveBeenCalledWith('/virt/images/url', { url: debianImg.url, kind: 'cloud', name: debianImg.name })
  })

  it('downloads builtin image from the selected mirror URL and closes the dialog', async () => {
    const { result } = await mounted()
    act(() => { result.current.setImageMirror('ustc'); result.current.setDlgImage(true) })
    await act(async () => { await result.current.downloadBuiltin(debianImg) })
    expect(apiMock.post).toHaveBeenCalledWith('/virt/images/url', { url: debianImg.mirrors[0].url, kind: 'cloud', name: debianImg.name })
    expect(result.current.dlgImage).toBe(false)
  })

  it('refuses builtin download when the selected mirror does not carry the image', async () => {
    const { result } = await mounted()
    act(() => { result.current.setImageMirror('tuna') })
    await act(async () => { await result.current.downloadBuiltin(debianImg) })
    expect(toast.warning).toHaveBeenCalledWith('清华大学镜像站未收录「debian-12-generic-amd64.qcow2」，请切换下载源')
    expect(apiMock.post).not.toHaveBeenCalled()
  })

  it('downloads builtin image from the aliyun mirror when selected', async () => {
    const { result } = await mounted()
    const rockyImg = {
      name: 'Rocky-9-GenericCloud.latest.x86_64.qcow2', os: 'rocky9', arch: 'amd64',
      url: 'https://dl.rockylinux.org/pub/rocky/9/images/x86_64/Rocky-9-GenericCloud.latest.x86_64.qcow2',
      mirrors: [
        { id: 'ustc' as const, name: '中科大镜像站', url: 'https://mirrors.ustc.edu.cn/rocky/9/images/x86_64/Rocky-9-GenericCloud.latest.x86_64.qcow2' },
        { id: 'aliyun' as const, name: '阿里云镜像站', url: 'https://mirrors.aliyun.com/rockylinux/9/images/x86_64/Rocky-9-GenericCloud.latest.x86_64.qcow2' }
      ]
    }
    act(() => { result.current.setImageMirror('aliyun') })
    await act(async () => { await result.current.downloadBuiltin(rockyImg) })
    expect(apiMock.post).toHaveBeenCalledWith('/virt/images/url', { url: rockyImg.mirrors[1].url, kind: 'cloud', name: rockyImg.name })
  })

  // ---- 创建实例：SSH 公钥注入 + 创建后自动进控制台（可视化安装） ----
  it('submits ssh_pub_keys when creating a KVM cloud instance', async () => {
    const { result } = await mounted()
    act(() => {
      result.current.updateCreate('engine', 'kvm')
      result.current.updateCreate('name', 'vm1')
      result.current.updateCreate('image', 'debian-12-generic-amd64.qcow2')
      result.current.updateCreate('password', 'pw123')
      result.current.updateCreate('sshKeys', 'ssh-ed25519 AAAA1 a@b')
    })
    await act(async () => { await result.current.createInstance() })
    expect(apiMock.post).toHaveBeenCalledWith('/virt/instances', expect.objectContaining({
      engine: 'kvm', mode: 'cloud', ssh_pub_keys: 'ssh-ed25519 AAAA1 a@b'
    }), expect.anything())
  })

  it('opens the VNC console automatically after an ISO create', async () => {
    const { result } = await mounted()
    apiMock.get.mockImplementation(async (url: string) => {
      if (url === '/virt/check') return checkData
      if (url === '/virt/instances') return [inst({ id: 9, engine: 'kvm', engine_name: 'KVM 虚拟机', type: 'vm', name: 'vm1' })]
      if (url === '/virt/images') return { items: [], builtin_cloud: [] }
      if (url === '/virt/tasks') return []
      return []
    })
    act(() => {
      result.current.updateCreate('engine', 'kvm')
      result.current.updateCreate('name', 'vm1')
      result.current.updateCreate('mode', 'iso')
      result.current.updateCreate('image', 'debian-12.iso')
    })
    await act(async () => { await result.current.createInstance() })
    // 创建 API 返回时实例尚未入库（长任务完成才 upsert）；同步列表出现 vm1 后自动打开 VNC
    await waitFor(() => expect(result.current.consoleInst?.name).toBe('vm1'))
    expect(result.current.consoleMode).toBe('vnc')
  })

  it('keeps the LXC create flow untouched by the auto console', async () => {
    const { result } = await mounted()
    act(() => {
      result.current.updateCreate('engine', 'lxc')
      result.current.updateCreate('name', 'web1')
      result.current.updateCreate('vcpu', 1)
      result.current.updateCreate('memGB', 1)
      result.current.updateCreate('diskGB', 5)
    })
    await act(async () => { await result.current.createInstance() })
    expect(apiMock.post).toHaveBeenCalledWith('/virt/instances', expect.objectContaining({ engine: 'lxc' }), expect.anything())
    expect(result.current.consoleInst).toBeNull()
  })

  // ---- Windows 单独安装路径（guest_os + 清空 cloud-init 注入） ----
  it('submits guest_os and clears cloud-init fields for Windows install', async () => {
    const { result } = await mounted()
    act(() => {
      result.current.updateCreate('engine', 'kvm')
      result.current.updateCreate('name', 'win11vm')
      result.current.updateCreate('guestOS', 'win11')
      result.current.updateCreate('mode', 'iso')
      result.current.updateCreate('image', 'Win11.iso')
      result.current.updateCreate('user', 'debian') // 残留账号应在提交时清空
      result.current.updateCreate('password', 'pw')
    })
    await act(async () => { await result.current.createInstance() })
    expect(apiMock.post).toHaveBeenCalledWith('/virt/instances', expect.objectContaining({
      engine: 'kvm', mode: 'iso', guest_os: 'win11', user: '', password: '', ssh_pub_keys: ''
    }), expect.anything())
  })

  it('leaves guest_os empty for Linux KVM creates', async () => {
    const { result } = await mounted()
    act(() => {
      result.current.updateCreate('engine', 'kvm')
      result.current.updateCreate('name', 'vm1')
      result.current.updateCreate('image', 'debian-12-generic-amd64.qcow2')
      result.current.updateCreate('password', 'pw')
    })
    await act(async () => { await result.current.createInstance() })
    expect(apiMock.post).toHaveBeenCalledWith('/virt/instances', expect.objectContaining({
      engine: 'kvm', guest_os: '', user: 'debian', password: 'pw'
    }), expect.anything())
  })

  it('ejects ISO via the dedicated endpoint', async () => {
    const { result } = await mounted()
    await act(async () => { await result.current.ejectISO(inst({ id: 5, engine: 'kvm' })) })
    expect(apiMock.post).toHaveBeenCalledWith('/virt/instances/5/eject-iso')
  })
})