// WEB-01：会话失效集中处理——401/登出清空认证缓存并递增代次；
// 迟到的 fetchMe 仅在代次未变时提交，防止退出/切换账号后旧身份复活。
// api 层（无 React 依赖）通过本模块通知 store 层，避免循环 import。
let generation = 0
let onInvalidate: (() => void) | null = null

export function setSessionInvalidateHandler(fn: (() => void) | null): void {
  onInvalidate = fn
}

export function sessionGeneration(): number {
  return generation
}

export function invalidateSession(): void {
  generation++
  try {
    onInvalidate?.()
  } catch {
    /* 处理器异常不阻断 401 导航 */
  }
}