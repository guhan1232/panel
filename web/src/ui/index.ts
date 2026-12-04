/**
 * 自研组件库入口：全局注册 Ui* 组件与 v-loading 指令。
 */
import type { App, Component, Directive } from 'vue'
import * as controls from './controls'
import * as overlays from './overlays'
import * as data from './data'
import * as display from './display'
import { loadingDirective } from './feedback'

export * from './controls'
export * from './overlays'
export * from './data'
export * from './display'
export * from './feedback'
export * from './icons'

const groups: Record<string, unknown>[] = [controls, overlays, data, display]

export function installUi(app: App) {
  for (const group of groups) {
    for (const [name, component] of Object.entries(group)) {
      if (name.startsWith('Ui')) app.component(name, component as Component)
    }
  }
  app.directive('loading', loadingDirective as Directive)
}
