import { render, screen } from '@testing-library/react'
import { Button } from '@heroui/react/button'
import { useLocale } from '@heroui/react/rac'
import { describe, expect, it } from 'vitest'
import { AppProviders } from '../../src/app/providers'

function LocaleProbe() {
  const locale = useLocale()
  return <span data-testid="locale">{locale.locale}</span>
}

describe('AppProviders', () => {
  it('provides zh-CN and renders HeroUI controls', () => {
    render(
      <AppProviders>
        <LocaleProbe />
        <Button>测试按钮</Button>
      </AppProviders>
    )

    expect(screen.getByTestId('locale').textContent).toBe('zh-CN')
    expect(screen.getByRole('button', { name: '测试按钮' })).toBeTruthy()
  })
})
