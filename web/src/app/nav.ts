export type Navigator = (to: string) => void | Promise<unknown>

let navigator: Navigator = (to) => {
  if (typeof window !== 'undefined') window.location.assign(to)
}

export function setNavigator(next: Navigator): void {
  navigator = next
}

export function navigate(to: string): void | Promise<unknown> {
  return navigator(to)
}
