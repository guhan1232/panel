/**
 * 内部 provide/inject 上下文（仅供 src/ui/controls 内的组件使用）。
 */
import type { ComputedRef, InjectionKey } from 'vue'

export interface UiCheckboxGroupContext {
  value: ComputedRef<any[]>
  disabled: ComputedRef<boolean>
  toggle: (value: any) => void
}
export const checkboxGroupKey: InjectionKey<UiCheckboxGroupContext> = Symbol('UiCheckboxGroup')

export interface UiRadioGroupContext {
  value: ComputedRef<any>
  disabled: ComputedRef<boolean>
  button: ComputedRef<boolean>
  size: ComputedRef<'md' | 'sm'>
  select: (value: any) => void
}
export const radioGroupKey: InjectionKey<UiRadioGroupContext> = Symbol('UiRadioGroup')

export interface UiFormContext {
  layout: ComputedRef<'vertical' | 'inline' | 'horizontal'>
  labelWidth: ComputedRef<string | undefined>
}
export const formKey: InjectionKey<UiFormContext> = Symbol('UiForm')

/** 布尔 prop 判定：兼容无值简写（<UiOption disabled /> → ""） */
export function toBool(v: unknown): boolean {
  return v != null && v !== false && v !== 'false'
}
