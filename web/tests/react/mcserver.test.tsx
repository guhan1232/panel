import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const { apiMock, pageMock } = vi.hoisted(() => ({
  apiMock: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() },
  pageMock: { navigate: vi.fn() }
}))
vi.mock('../../src/api', () => ({ default: apiMock }))
vi.mock('../../src/feedback', () => ({ toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() }, confirmBox: vi.fn(), promptBox: vi.fn() }))
vi.mock('../../src/app/page', () => ({ usePage: () => ({ route: { path: '/mcserver', query: {}, params: {} }, navigate: pageMock.navigate, replaceQuery: vi.fn() }) }))

import { useMcServerModel } from '../../src/pages/McServer/useMcServerModel'

const instance = (id: number) => ({ server: { id, name: `mc-${id}`, core: 'paper', mc_version: '1.21.4', port: 25565, max_mem: 2048, dir: `/srv/mc-${id}`, status: 'stopped' }, running: false })

class FakeWebSocket {
  static OPEN = 1
  static instances: FakeWebSocket[] = []
  readyState = 0
  sent: string[] = []
  closed = false
  onopen: ((ev: unknown) => void) | null = null
  onmessage: ((ev: { data: string }) => void) | null = null
  onclose: ((ev: unknown) => void) | null = null
  onerror: ((ev: unknown) => void) | null = null
  constructor(public url: string) { FakeWebSocket.instances.push(this) }
  open() { this.readyState = 1; this.onopen?.({}) }
  message(payload: unknown) { this.onmessage?.({ data: JSON.stringify(payload) }) }
  disconnect() { this.closed = true; this.readyState = 3; this.onclose?.({}) }
  close() { this.closed = true; this.readyState = 3; this.onclose?.({}) }
  send(message: string) { if (this.readyState !== 1) throw new Error('socket is not open'); this.sent.push(message) }
}

const deferred = <T,>() => {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => { resolve = done })
  return { promise, resolve }
}

const flush = () => act(async () => {})
const advance = async (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms) })
const listCalls = () => apiMock.get.mock.calls.filter(([url]) => url === '/mcservers')
const taskCalls = () => apiMock.get.mock.calls.filter(([url]) => url === '/mcservers/tasks')

beforeEach(() => {
  vi.useFakeTimers()
  FakeWebSocket.instances = []
  vi.stubGlobal('WebSocket', FakeWebSocket)
  apiMock.get.mockReset().mockResolvedValue([])
  apiMock.post.mockReset().mockResolvedValue({})
  apiMock.put.mockReset().mockResolvedValue({})
  apiMock.delete.mockReset().mockResolvedValue({})
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('McServer M22/M23', () => {
  it('M22: install progress never recursively refreshes; polling starts after terminal state', async () => {
    const firstList = deferred<any[]>()
    let first = true
    apiMock.get.mockImplementation((url: string) => {
      if (url === '/mcservers') { if (first) { first = false; return firstList.promise } return [instance(1)] }
      if (url === '/mcservers/meta') return { cores: [] }
      if (url === '/mcservers/tasks') return [{ server_id: 1, status: 'done', logs: [], progress: 100 }]
      return []
    })
    const { result } = renderHook(() => useMcServerModel())
    await advance(0) // 引导加载走 setTimeout(0)，fake timers 下需手动触发
    await flush()
    act(() => { result.current.setInstDlg(true); result.current.setInstServerId(1) })
    await flush()
    expect(listCalls()).toHaveLength(1)
    expect(vi.getTimerCount()).toBe(0)
    await act(async () => { firstList.resolve([instance(1)]) })
    expect(result.current.instTask?.status).toBe('done')
    expect(result.current.instDlg).toBe(true)
    expect(listCalls()).toHaveLength(1)
    expect(taskCalls()).toHaveLength(1)
    await advance(7999)
    expect(listCalls()).toHaveLength(1)
    await advance(1)
    expect(listCalls()).toHaveLength(2)
    expect(taskCalls()).toHaveLength(1)
  })

  it('M22/M23: failed list waits for its sibling; unmount aborts and prevents rescheduling', async () => {
    const meta = deferred<any>()
    apiMock.get.mockImplementation((url: string) => {
      if (url === '/mcservers') return Promise.reject(new Error('list failed'))
      if (url === '/mcservers/meta') return meta.promise
      return []
    })
    const { result, unmount } = renderHook(() => useMcServerModel())
    await advance(0) // 引导加载先行，显式 loadAll 此时命中 loading 守卫
    await flush()
    act(() => { void result.current.loadAll() })
    expect(apiMock.get.mock.calls).toHaveLength(2)
    expect(vi.getTimerCount()).toBe(0)
    unmount()
    const listCall = apiMock.get.mock.calls.find(([url]) => url === '/mcservers') as unknown as [string, { signal: AbortSignal }]
    expect(listCall[1].signal.aborted).toBe(true)
    await act(async () => { meta.resolve({ cores: [] }) })
    await advance(20000)
    expect(vi.getTimerCount()).toBe(0)
    expect(apiMock.get.mock.calls).toHaveLength(2)
  })

  it('M23: close cancels reconnection; switch keeps one new socket and drops stale events', async () => {
    const { result } = renderHook(() => useMcServerModel())
    await flush()
    act(() => { result.current.openConsole(instance(1)) })
    const first = FakeWebSocket.instances[0]
    act(() => { first.open() })
    const lateOpen = first.onopen, lateMessage = first.onmessage, lateClose = first.onclose
    act(() => { first.disconnect() })
    const timersBefore = vi.getTimerCount()
    expect(timersBefore).toBeGreaterThanOrEqual(1)
    act(() => { result.current.closeConsole() })
    expect(vi.getTimerCount()).toBe(timersBefore - 1)
    await advance(2000)
    expect(FakeWebSocket.instances).toHaveLength(1)
    act(() => { result.current.openConsole(instance(2)) })
    const second = FakeWebSocket.instances[1]
    await advance(2000) // 旧代次的重连回调即使触发也已失效
    expect(FakeWebSocket.instances).toHaveLength(2)
    act(() => {
      lateOpen?.({})
      lateClose?.({})
      lateMessage?.({ data: JSON.stringify({ type: 'log', data: 'old instance' }) })
    })
    expect(result.current.consoleRunning).toBe(false)
    expect(result.current.consoleLines).toEqual([])
    act(() => { second.open() })
    act(() => { second.message({ type: 'log', data: 'new instance' }) })
    act(() => { result.current.setConsoleInput('list') })
    act(() => { result.current.sendCmd() })
    expect(second.sent).toHaveLength(1)
    expect(result.current.consoleInput).toBe('')
    expect(result.current.consoleLines).toEqual(['new instance'])
    act(() => { result.current.openConsole(instance(3)) })
    expect(second.closed).toBe(true)
    expect(FakeWebSocket.instances.filter(ws => !ws.closed)).toHaveLength(1)
    act(() => { result.current.closeConsole() })
    expect(FakeWebSocket.instances.filter(ws => !ws.closed)).toHaveLength(0)
  })

  it('M23: unmount clears polling/action/reconnect timers and active sockets', async () => {
    apiMock.get.mockImplementation((url: string) => url === '/mcservers' ? [instance(1)] : { cores: [] })
    const { result, unmount } = renderHook(() => useMcServerModel())
    await flush()
    await act(async () => { await result.current.act(instance(1), 'start') })
    act(() => { result.current.openConsole(instance(1)) })
    act(() => { FakeWebSocket.instances[0].disconnect() })
    expect(vi.getTimerCount()).toBe(3)
    unmount()
    const calls = () => apiMock.get.mock.calls.length + apiMock.post.mock.calls.length
    const before = calls()
    await advance(30000)
    expect(calls()).toBe(before)
    expect(vi.getTimerCount()).toBe(0)
    expect(FakeWebSocket.instances.filter(ws => !ws.closed)).toHaveLength(0)
  })
})
