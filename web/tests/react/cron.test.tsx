import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { apiMock } = vi.hoisted(() => ({
  apiMock: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    delete: vi.fn()
  }
}))

vi.mock('../../src/api', () => ({ default: apiMock }))
vi.mock('../../src/feedback', () => ({
  toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() },
  confirmBox: vi.fn()
}))

import { useCronModel } from '../../src/pages/Cron/useCronModel'

const node = (id: number) => ({ node: { id, name: `node-${id}` }, online: true })
const task = {
  id: 12,
  name: 'remote job',
  type: 'shell',
  spec: '@daily',
  command: 'pwd',
  node_id: 7,
  timeout_sec: 0,
  notify_fail: 0
}

beforeEach(() => {
  apiMock.get.mockReset().mockResolvedValue([])
  apiMock.post.mockReset().mockResolvedValue({})
  apiMock.put.mockReset().mockResolvedValue({})
  apiMock.delete.mockReset().mockResolvedValue({})
})

describe('useCronModel M18', () => {
  it('renaming a remote task preserves node_id in the actual PUT', async () => {
    apiMock.get.mockImplementation(async (url) => url === '/nodes' ? [node(7)] : [])
    const { result } = renderHook(() => useCronModel())

    act(() => result.current.openEdit(task))
    await waitFor(() => expect(result.current.nodesLoaded).toBe(true))
    act(() => result.current.updateForm('name', 'renamed'))
    await act(async () => result.current.save())

    expect(apiMock.put).toHaveBeenCalledWith('/tasks/12', expect.objectContaining({ node_id: 7, name: 'renamed' }))
  })

  it('deleted or unverifiable nodes block saving instead of selecting local', async () => {
    let failed = false
    apiMock.get.mockImplementation(async (url) => {
      if (url === '/nodes' && failed) throw new Error('offline')
      return []
    })
    const { result } = renderHook(() => useCronModel())

    act(() => result.current.openEdit(task))
    await waitFor(() => expect(result.current.nodesLoaded).toBe(true))
    expect(result.current.nodeIssue).toMatch(/失效/)
    await act(async () => result.current.save())
    expect(result.current.form.node_id).toBe(7)
    expect(apiMock.put).not.toHaveBeenCalled()

    failed = true
    await act(async () => result.current.loadNodes())
    expect(result.current.nodeIssue).toMatch(/无法确认/)
    await act(async () => result.current.save())
    expect(apiMock.put).not.toHaveBeenCalled()

    act(() => result.current.updateForm('node_id', 0))
    await act(async () => result.current.save())
    expect(apiMock.put).toHaveBeenCalledWith('/tasks/12', expect.objectContaining({ node_id: 0 }))
  })
})
