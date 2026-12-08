import { afterEach, vi } from 'vitest'
import { cleanup } from '@testing-library/react'

// WEB-25：统一 DOM 清理——restoreMocks 只恢复 mock，不清理挂载节点与事件监听；
// 跨用例残留会在随机顺序/重复执行下产生状态串扰。cleanup 幂等，与各测试文件
// 自身的清理叠加无副作用。
afterEach(() => {
  cleanup()
})

class ResizeObserverMock {
  observe() {}
  unobserve() {}
  disconnect() {}
}

class IntersectionObserverMock {
  observe() {}
  unobserve() {}
  disconnect() {}
  takeRecords() {
    return []
  }
}

vi.stubGlobal('ResizeObserver', ResizeObserverMock)
vi.stubGlobal('IntersectionObserver', IntersectionObserverMock)

Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: vi.fn().mockImplementation((query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: vi.fn()
  }))
})

if (!HTMLElement.prototype.scrollIntoView) {
  HTMLElement.prototype.scrollIntoView = vi.fn()
}

if (!Element.prototype.getAnimations) {
  Element.prototype.getAnimations = () => []
}
