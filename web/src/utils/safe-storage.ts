// WEB-06：localStorage 在隐私模式/被禁用/配额满时 getItem/setItem 可能直接抛错——
// 模块初始化（React 根错误边界建立前）抛错会让整个应用启动失败。
// 极小安全读写：失败退回进程内 Map（本页会话内仍生效），不引入持久化框架。
const memory = new Map<string, string>()

export function safeGetItem(key: string, fallback = ''): string {
  try {
    const v = localStorage.getItem(key)
    if (v !== null) return v
  } catch {
    /* 读取失败退内存 */
  }
  return memory.get(key) ?? fallback
}

export function safeSetItem(key: string, value: string): void {
  memory.set(key, value)
  try {
    localStorage.setItem(key, value)
  } catch {
    /* 存储不可用时至少进程内生效 */
  }
}