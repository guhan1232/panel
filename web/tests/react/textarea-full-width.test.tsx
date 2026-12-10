import { render } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

vi.mock('../../src/api', () => ({ default: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() } }))
vi.mock('../../src/feedback', () => ({ toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() }, confirmBox: vi.fn(), promptBox: vi.fn() }))

import { TextAreaField } from '../../src/components/kit'

// HeroUI TextArea 的 fullWidth 默认 false（缺 textarea--full-width 修饰类时宽度回退
// HTML 默认 cols≈20 字符），rows 大的编辑弹窗渲染成高瘦竖列（2026-12-10 用户报障
// "还是竖的" 根因）。封装层统一默认全宽，特殊场景显式 fullWidth={false} 可覆盖。
describe('TextAreaField fullWidth', () => {
  it('renders full width by default', () => {
    const { container } = render(<TextAreaField value="x" onChange={() => {}} />)
    expect(container.querySelector('textarea')).not.toBeNull()
    expect(container.querySelector('[class*="textarea--full-width"]')).not.toBeNull()
  })

  it('keeps explicit fullWidth={false} overridable', () => {
    const { container } = render(<TextAreaField value="x" onChange={() => {}} fullWidth={false} />)
    expect(container.querySelector('textarea')).not.toBeNull()
    expect(container.querySelector('[class*="textarea--full-width"]')).toBeNull()
  })
})