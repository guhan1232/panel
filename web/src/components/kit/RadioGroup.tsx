import { RadioGroup as HeroRadioGroup } from '@heroui/react/radio-group'
import { Radio } from '@heroui/react/radio'

export interface RadioOption {
  label: string
  value: string
  disabled?: boolean
}

export function RadioGroup({ options, value, onChange, label, button = false }: {
  options: RadioOption[]
  value: string
  onChange: (value: string) => void
  label?: string
  button?: boolean
}) {
  return (
    <HeroRadioGroup aria-label={label} value={value} onChange={(next) => onChange(String(next))} orientation="horizontal" className="flex flex-wrap gap-2">
      {options.map((option) => (
        <Radio key={option.value} value={option.value} isDisabled={option.disabled} className={`${button ? 'rounded-lg border border-separator px-3 py-2' : ''} has-data-[selected=true]:border-accent has-data-[selected=true]:bg-accent-soft`}>
          {/* Control（圆点）必须包在 Content（RadioButton label，内含隐藏 input）里：
              否则点击圆点落在 RadioField div 上不触发选择（点文字才有效）。 */}
          <Radio.Content>
            <Radio.Control><Radio.Indicator /></Radio.Control>
            <span className="text-sm">{option.label}</span>
          </Radio.Content>
        </Radio>
      ))}
    </HeroRadioGroup>
  )
}
