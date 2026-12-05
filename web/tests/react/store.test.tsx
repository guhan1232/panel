import { act, renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { createStore } from '../../src/app/stores/create-store'
import { useStore } from '../../src/app/stores/react'

describe('createStore', () => {
  it('notifies subscribers and updates React readers', () => {
    const store = createStore({ count: 0 })
    const listener = vi.fn()
    const unsubscribe = store.subscribe(listener)
    const { result } = renderHook(() => useStore(store))

    expect(result.current.count).toBe(0)
    act(() => store.set({ count: 1 }))
    expect(result.current.count).toBe(1)
    expect(listener).toHaveBeenCalledTimes(1)

    unsubscribe()
    act(() => store.set((state) => ({ count: state.count + 1 })))
    expect(result.current.count).toBe(2)
    expect(listener).toHaveBeenCalledTimes(1)
  })
})
