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
          <Radio.Control><Radio.Indicator /></Radio.Control>
          <Radio.Content><span className="text-sm">{option.label}</span></Radio.Content>
        </Radio>
      ))}
    </HeroRadioGroup>
  )
}
