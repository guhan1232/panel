import { Button } from '@heroui/react/button'
import { Checkbox } from '@heroui/react/checkbox'
import { Input } from '@heroui/react/input'
import { Label } from '@heroui/react/label'
import { ListBox } from '@heroui/react/list-box'
import { Radio } from '@heroui/react/radio'
import { RadioGroup } from '@heroui/react/radio-group'
import { Select } from '@heroui/react/select'
import { Switch } from '@heroui/react/switch'
import { TextArea } from '@heroui/react/textarea'
import { Section } from './Section'

export function Controls() {
  return (
    <>
      <Section title="Buttons">
        <Button variant="primary">Primary</Button>
        <Button variant="secondary">Secondary</Button>
        <Button variant="tertiary">Tertiary</Button>
        <Button variant="danger">Danger</Button>
        <Button size="sm">Small</Button>
        <Button isDisabled>Disabled</Button>
      </Section>

      <Section title="Form controls">
        <Input className="w-64" placeholder="Input placeholder" />
        <TextArea className="w-72" placeholder="Textarea placeholder" />
        <Select className="w-64" placeholder="Select one">
          <Label>Environment</Label>
          <Select.Trigger>
            <Select.Value />
            <Select.Indicator />
          </Select.Trigger>
          <Select.Popover>
            <ListBox>
              <ListBox.Item id="local" textValue="Local">Local</ListBox.Item>
              <ListBox.Item id="remote" textValue="Remote">Remote</ListBox.Item>
            </ListBox>
          </Select.Popover>
        </Select>
        <Checkbox defaultSelected>
          <Checkbox.Content>
            <Checkbox.Control><Checkbox.Indicator /></Checkbox.Control>
            Checkbox
          </Checkbox.Content>
        </Checkbox>
        <RadioGroup defaultValue="a" name="gallery-radio">
          <Radio value="a">
            <Radio.Content>
              <Radio.Control><Radio.Indicator /></Radio.Control>
              Radio A
            </Radio.Content>
          </Radio>
          <Radio value="b">
            <Radio.Content>
              <Radio.Control><Radio.Indicator /></Radio.Control>
              Radio B
            </Radio.Content>
          </Radio>
        </RadioGroup>
        <Switch defaultSelected>
          <Switch.Content>
            <Switch.Control><Switch.Thumb /></Switch.Control>
            Switch
          </Switch.Content>
        </Switch>
      </Section>
    </>
  )
}
