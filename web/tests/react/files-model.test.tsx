import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { apiMock, feedbackMock } = vi.hoisted(() => ({
  apiMock: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() },
  feedbackMock: { confirmBox: vi.fn(), promptBox: vi.fn(), toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() } }
}))
vi.mock('../../src/api', () => ({ default: apiMock }))
vi.mock('../../src/feedback', () => feedbackMock)
vi.mock('../../src/app/page', () => ({ usePage: () => ({ route: { query: {} }, replaceQuery: vi.fn(), navigate: vi.fn() }) }))

import { useFilesModel } from '../../src/pages/Files/useFilesModel'

const row = (path: string) => ({ name: path.split('/').pop() || '', path, size: 1, mtime: '', mode: '-rw-r--r--', is_dir: false })
const deferred = <T,>() => { let resolve!: (value: T) => void; const promise = new Promise<T>((done) => { resolve = done }); return { promise, resolve } }

beforeEach(() => {
  apiMock.get.mockReset().mockResolvedValue({ path: '/', items: [] })
  apiMock.post.mockReset().mockResolvedValue({})
  apiMock.put.mockReset().mockResolvedValue({})
  apiMock.delete.mockReset().mockResolvedValue({})
  feedbackMock.confirmBox.mockReset().mockResolvedValue('confirm')
  feedbackMock.promptBox.mockReset()
})

async function mountedWith(items: Array<ReturnType<typeof row>>) {
  apiMock.get.mockResolvedValue({ path: '/A', items })
  const hook = renderHook(() => useFilesModel())
  await waitFor(() => expect(hook.result.current.items).toHaveLength(items.length))
  return hook
}

describe('Files M19', () => {
  it('clears selection and rows before reading B and blocks old-directory batch actions', async () => {
    const { result } = await mountedWith([row('/A/file')])
    act(() => result.current.toggleRow(result.current.items[0]))
    const reading = deferred<{ path: string; items: Array<ReturnType<typeof row>> }>()
    apiMock.get.mockReturnValueOnce(reading.promise)
    let navigation!: Promise<boolean>
    act(() => { navigation = result.current.goPath('/B') })
    expect(result.current.selection).toEqual([])
    expect(result.current.items).toEqual([])
    await act(async () => { await result.current.delSelected(); await result.current.compress('zip') })
    expect(apiMock.post).not.toHaveBeenCalled()
    await act(async () => { reading.resolve({ path: '/B', items: [row('/B/file')] }); await navigation })
    expect(result.current.items[0].path).toBe('/B/file')
  })

  it('uses the selection snapshot taken before confirmation', async () => {
    const { result } = await mountedWith([row('/A/confirmed')])
    act(() => result.current.toggleRow(result.current.items[0]))
    const confirmation = deferred<string>()
    feedbackMock.confirmBox.mockReturnValueOnce(confirmation.promise)
    let deleting!: Promise<void>
    act(() => { deleting = result.current.delSelected() })
    apiMock.get.mockResolvedValueOnce({ path: '/B', items: [row('/B/not-confirmed')] })
    await act(async () => { await result.current.goPath('/B') })
    await act(async () => { confirmation.resolve('confirm'); await deleting })
    expect(apiMock.post).toHaveBeenCalledWith('/files/delete', { paths: ['/A/confirmed'] })
  })

  it('ignores a late A response after B has rendered', async () => {
    const { result } = await mountedWith([row('/A/file')])
    const a = deferred<{ path: string; items: Array<ReturnType<typeof row>> }>()
    const b = deferred<{ path: string; items: Array<ReturnType<typeof row>> }>()
    apiMock.get.mockReturnValueOnce(a.promise).mockReturnValueOnce(b.promise)
    let navA!: Promise<boolean>
    let navB!: Promise<boolean>
    act(() => { navA = result.current.goPath('/A') })
    act(() => { navB = result.current.goPath('/B') })
    await act(async () => { b.resolve({ path: '/B', items: [row('/B/new')] }); await navB })
    await act(async () => { a.resolve({ path: '/A', items: [row('/A/old')] }); await navA })
    expect(result.current.path).toBe('/B')
    expect(result.current.items.map((item) => item.path)).toEqual(['/B/new'])
  })
})
