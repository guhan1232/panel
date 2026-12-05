export type StoreUpdater<T> = Partial<T> | ((state: T) => Partial<T>)

export interface Store<T extends object> {
  get: () => T
  set: (update: StoreUpdater<T>) => void
  subscribe: (listener: () => void) => () => void
}

export function createStore<T extends object>(initial: T | (() => T)): Store<T> {
  let state = typeof initial === 'function' ? (initial as () => T)() : initial
  const listeners = new Set<() => void>()

  return {
    get: () => state,
    set: (update) => {
      const patch = typeof update === 'function' ? (update as (current: T) => Partial<T>)(state) : update
      state = { ...state, ...patch }
      for (const listener of listeners) listener()
    },
    subscribe: (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    }
  }
}
