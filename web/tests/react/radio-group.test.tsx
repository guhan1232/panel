import { describe, expect, it, vi } from 'vitest'
import { render } from '@testing-library/react'

import { RadioGroup } from '../../src/components/kit'

/**
 * 回归：HeroUI Radio 的可点击区域是 Radio.Content（RadioButton label，内含隐藏 input），
 * Radio.Control 只是装饰 span。Control 必须放进 Content 内，否则点击圆点落在 RadioField
 * div 上不触发选择（"点私钥有时候没反应"的根因——点文字有效、点圆点无效）。
 *
 * 行为断言说明：fireEvent 的 dispatchEvent 不执行 UA 默认行为（radio checked 不翻转），
 * 须用原生 input.click()（happy-dom 同样走默认行为并派发 change）。真实浏览器中点击
 * 圆点→冒泡经 label→原生 activation 转发→input change，由 HTML label 规范保证。
 */
describe('kit RadioGroup', () => {
  it('每个选项的圆点与隐藏 input 都在可点击 label 内（按 value 配对）', () => {
    const options = [
      { label: '密码', value: 'password' },
      { label: '私钥', value: 'key' }
    ]
    const { container } = render(
      <RadioGroup label="认证方式" value="password" onChange={() => {}} options={options} />
    )
    for (const option of options) {
      const label = container.querySelector(`label.radio__content:has(input[value="${option.value}"])`)
      expect(label, `选项 ${option.value} 的 label`).toBeTruthy()
      expect(label!.querySelector('input[type=radio]'), `${option.value} 的 input 在 label 内`).toBeTruthy()
      expect(label!.querySelector('.radio__control'), `${option.value} 的圆点在 label 内`).toBeTruthy()
    }
  })

  it('input.click() 触发 onChange 并返回选中 value', () => {
    const onChange = vi.fn()
    const { container } = render(
      <RadioGroup
        label="认证方式"
        value="password"
        onChange={onChange}
        options={[{ label: '密码', value: 'password' }, { label: '私钥', value: 'key' }]}
      />
    )
    const input = container.querySelector('input[type=radio][value="key"]') as HTMLInputElement
    input.click()
    expect(onChange).toHaveBeenCalledTimes(1)
    expect(onChange).toHaveBeenCalledWith('key')
  })
})