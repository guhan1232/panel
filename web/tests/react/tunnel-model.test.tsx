import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { apiMock } = vi.hoisted(() => ({ apiMock: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() } }))
vi.mock('../../src/api', () => ({ default: apiMock }))
vi.mock('../../src/feedback', () => ({ toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() }, confirmBox: vi.fn(), promptBox: vi.fn() }))

import { useTunnelModel, type TunnelItem } from '../../src/pages/Tunnel/useTunnelModel'

const row: TunnelItem = { id: 'rt:1', tool: 'retunnel-client', name: 'rt', source: 'panel', status: 'active', restart_kind: 'systemd', read_only: false }
const deferred = <T,>() => { let resolve!: (value: T) => void; let reject!: (reason: Error) => void; const promise = new Promise<T>((done, fail) => { resolve = done; reject = fail }); return { promise, resolve, reject } }

beforeEach(() => {
  apiMock.get.mockReset().mockResolvedValue({ items: [], scanned_at: 0 })
  apiMock.post.mockReset().mockResolvedValue({})
  apiMock.put.mockReset().mockResolvedValue({})
  apiMock.delete.mockReset().mockResolvedValue({})
})

async function mounted() {
  const hook = renderHook(() => useTunnelModel())
  await waitFor(() => expect(apiMock.get).toHaveBeenCalledWith('/apps/tunnel/scan'))
  return hook
}

describe('Tunnel M21', () => {
  it('aborts reverse reads, gates saving until loaded and ignores old read-only state', async () => {
    const a = deferred<any>(), b = deferred<any>()
    apiMock.get.mockImplementation((url: string, config: any) => url === '/apps/tunnel/config' ? config.params.file === 'a.toml' ? a.promise : b.promise : Promise.resolve({ items: [] }))
    const { result } = await mounted()
    let loadingA!: Promise<void>
    act(() => { loadingA = result.current.openEdit(row, 'a.toml') })
    await act(async () => { await result.current.saveConf(true) })
    expect(apiMock.post).not.toHaveBeenCalled()
    let loadingB!: Promise<void>
    act(() => { loadingB = result.current.openEdit(row, 'b.toml') })
    const firstConfigCall = apiMock.get.mock.calls.find(([url]) => url === '/apps/tunnel/config')
    expect(firstConfigCall?.[1].signal.aborted).toBe(true)
    await act(async () => { b.resolve({ content: 'B', read_only: false }); await loadingB })
    await act(async () => { a.resolve({ content: 'A', read_only: true }); await loadingA })
    expect(result.current.editContent).toBe('B')
    expect(result.current.editRow?.read_only).toBe(false)
    expect(result.current.editLoaded).toBe(true)
  })

  it('keeps failed, closed and unmounted editors unsaveable', async () => {
    apiMock.get.mockImplementation((url: string) => url === '/apps/tunnel/config' ? Promise.reject(new Error('read failed')) : Promise.resolve({ items: [] }))
    const { result, unmount } = await mounted()
    await act(async () => { await result.current.openEdit(row, 'bad.toml') })
    expect(result.current.editLoaded).toBe(false)
    expect(result.current.saveError).toContain('read failed')
    await act(async () => { await result.current.saveConf(false) })
    const reading = deferred<any>()
    apiMock.get.mockImplementation((url: string) => url === '/apps/tunnel/config' ? reading.promise : Promise.resolve({ items: [] }))
    let pending!: Promise<void>
    act(() => { pending = result.current.openEdit(row, 'slow.toml') })
    act(() => result.current.closeEditor(false))
    unmount()
    await act(async () => { reading.resolve({ content: 'late' }); await pending })
    expect(result.current.editContent).toBe('')
    expect(result.current.editLoaded).toBe(false)
    expect(apiMock.post).not.toHaveBeenCalled()
  })

  it('saves a frozen id/file/content snapshot and cannot close a newer file', async () => {
    const writing = deferred<any>()
    apiMock.get.mockImplementation((url: string, config: any) => url === '/apps/tunnel/config' ? Promise.resolve({ content: config.params.file, read_only: false }) : Promise.resolve({ items: [] }))
    apiMock.post.mockReturnValue(writing.promise)
    const { result } = await mounted()
    await act(async () => { await result.current.openEdit(row, 'a.toml') })
    act(() => result.current.setEditContent('edited A'))
    let saving!: Promise<void>
    act(() => { saving = result.current.saveConf(true) })
    await act(async () => { await result.current.openEdit({ ...row, id: 'rt:2' }, 'b.toml') })
    await act(async () => { writing.resolve({}); await saving })
    expect(apiMock.post).toHaveBeenCalledWith('/apps/tunnel/config', { id: 'rt:1', file: 'a.toml', content: 'edited A', restart: true }, { timeout: 120000 })
    expect(result.current.editDlg).toBe(true)
    expect(result.current.editFile).toBe('b.toml')
    expect(result.current.editContent).toBe('b.toml')
    expect(result.current.saving).toBe(false)
  })
})
