// Script-setup integration harness: real Vue reactivity, simulated I/O, no DOM/browser.
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import vm from 'node:vm'
import ts from 'typescript'
import { parse, compileScript, compileTemplate } from '@vue/compiler-sfc'
import * as vue from 'vue'

export function deferred() {
  let resolve, reject
  const promise = new Promise((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}

export async function settle() {
  for (let i = 0; i < 20; i++) await Promise.resolve()
  await vue.nextTick()
}

export function fakeTimers() {
  let now = 0, id = 0
  const jobs = new Map()
  return {
    jobs,
    setTimeout(fn, delay = 0) { const key = ++id; jobs.set(key, { fn, at: now + delay, delay }); return key },
    clearTimeout(key) { jobs.delete(key) },
    async advance(ms) {
      const end = now + ms
      let runs = 0
      while (true) {
        const next = [...jobs.entries()].filter(([, job]) => job.at <= end).sort((a, b) => a[1].at - b[1].at)[0]
        if (!next) break
        if (++runs > 100) throw new Error('unbounded timer loop')
        const [key, job] = next
        jobs.delete(key)
        now = job.at
        job.fn()
        await settle()
      }
      now = end
    }
  }
}

export function mockApi(handler = () => undefined) {
  const calls = []
  const api = { calls }
  for (const method of ['get', 'post', 'put', 'delete']) {
    api[method] = (url, data, config) => {
      const call = { method, url, data, config }
      calls.push(call)
      try {
        const result = handler(call)
        // Empty lists cover background refreshes; explicit failures are supplied per test.
        return Promise.resolve(result === undefined ? [] : result)
      } catch (e) { return Promise.reject(e) }
    }
  }
  return api
}

export function fakeWebSockets() {
  return class FakeWebSocket {
    static OPEN = 1
    static instances = []
    readyState = 0
    sent = []
    closed = false
    constructor(url) { this.url = url; this.constructor.instances.push(this) }
    open() { this.readyState = 1; this.onopen?.({}) }
    message(message) { this.onmessage?.({ data: JSON.stringify(message) }) }
    disconnect() { this.closed = true; this.readyState = 3; this.onclose?.({}) }
    close() { this.closed = true; this.readyState = 3; this.onclose?.({}) }
    send(message) { if (this.readyState !== 1) throw new Error('socket is not open'); this.sent.push(message) }
  }
}

const compiled = new Map()
export function component(relative, options = {}) {
  const filename = fileURLToPath(new URL(`../src/${relative}`, import.meta.url))
  if (!compiled.has(filename)) {
    const source = readFileSync(filename, 'utf8')
    const { descriptor, errors } = parse(source, { filename })
    if (errors.length) throw new Error(errors.join('\n'))
    const script = compileScript(descriptor, { id: relative })
    const template = compileTemplate({
      source: descriptor.template.content, filename, id: relative,
      compilerOptions: { bindingMetadata: script.bindings, expressionPlugins: ['typescript'] }
    })
    if (template.errors.length) throw new Error(template.errors.join('\n'))
    compiled.set(filename, ts.transpileModule(script.content, {
      compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS }
    }).outputText)
  }
  const api = options.api || mockApi()
  const timers = options.timers || fakeTimers()
  const WebSocket = options.WebSocket || fakeWebSockets()
  const mounted = [], unmount = [], messages = []
  const attrs = vue.reactive(options.attrs || {})
  const props = vue.reactive(options.props || {})
  const slots = options.slots || {}
  const storage = new Map()
  let exposed = {}
  const noop = () => {}
  const toast = level => text => messages.push({ level, text })
  const modules = {
    vue: { ...vue, onMounted: fn => mounted.push(fn), onBeforeUnmount: fn => unmount.push(fn), useAttrs: () => attrs, useSlots: () => slots },
    'vue-router': { useRouter: () => ({ push: noop }), useRoute: () => ({ query: {} }) },
    '../api': { default: api },
    '../utils': new Proxy({}, { get: () => noop }),
    '../stores/auth': { useAuth: () => ({}) },
    '../ui/feedback': {
      toast: { success: toast('success'), warning: toast('warning'), error: toast('error'), info: toast('info') },
      confirmBox: options.confirm || (() => Promise.resolve('confirm')),
      promptBox: () => Promise.resolve({ value: '' }),
      loadingDirective: {}
    },
    '../ui/icons': new Proxy({}, { get: () => ({}) }),
    'echarts/core': { use: noop },
    'echarts/charts': {}, 'echarts/components': {}, 'echarts/renderers': {},
    '@ant-design/icons-vue': {},
    '../components/files/FileIcon.vue': { default: {} },
    '../components/files/FileTree.vue': { default: {} },
    '../components/files/RecyclePanel.vue': { default: {} },
    '../components/files/editor/VscEditor.vue': { default: {} }
  }
  const sandbox = {
    exports: {}, require: name => {
      if (!(name in modules)) throw new Error(`Unexpected test import: ${name}`)
      return modules[name]
    },
    console, AbortController, WebSocket, URL, Promise,
    setTimeout: timers.setTimeout, clearTimeout: timers.clearTimeout,
    window: { ...timers, addEventListener: noop, removeEventListener: noop },
    location: { protocol: 'http:', host: 'panel.test' },
    localStorage: { getItem: key => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value) }
  }
  vm.runInNewContext(compiled.get(filename), sandbox, { filename })
  const scope = vue.effectScope()
  const state = scope.run(() => sandbox.exports.default.setup(props, { expose: value => { exposed = value }, emit: noop }))
  return {
    state, props, attrs, exposed, api, timers, WebSocket, messages, storage,
    async mount() { await Promise.all(mounted.map(fn => fn())); await settle() },
    unmount() { unmount.forEach(fn => fn()); scope.stop() }
  }
}

export function plain(value) { return JSON.parse(JSON.stringify(value)) }
