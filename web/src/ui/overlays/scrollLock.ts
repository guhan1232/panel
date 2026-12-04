/**
 * body 滚动锁：多个浮层（Modal / Drawer / 确认框）同时打开时用引用计数，
 * 只有最后一个关闭后才还原，避免「关掉内层弹窗页面就能滚了」。
 */
let count = 0
let previousOverflow = ''
let previousPaddingRight = ''

function getScrollbarWidth(): number {
  return window.innerWidth - document.documentElement.clientWidth
}

export function lockBodyScroll(): void {
  if (typeof document === 'undefined') return
  if (count === 0) {
    const body = document.body
    previousOverflow = body.style.overflow
    previousPaddingRight = body.style.paddingRight
    const gap = getScrollbarWidth()
    if (gap > 0) body.style.paddingRight = `${gap}px`
    body.style.overflow = 'hidden'
  }
  count += 1
}

export function unlockBodyScroll(): void {
  if (typeof document === 'undefined') return
  if (count === 0) return
  count -= 1
  if (count === 0) {
    const body = document.body
    body.style.overflow = previousOverflow
    body.style.paddingRight = previousPaddingRight
  }
}
