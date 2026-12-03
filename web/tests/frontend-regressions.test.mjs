import test from 'node:test'
import assert from 'node:assert/strict'
import { watch } from 'vue'
import { component, deferred, fakeTimers, fakeWebSockets, mockApi, plain, settle } from './component-harness.mjs'

const node = id => ({ node: { id, name: `node-${id}` }, online: true })
const task = { id: 12, name: 'remote job', type: 'shell', spec: '@daily', command: 'pwd', node_id: 7 }
const site = (id, name) => ({ id, name, type: 'static', domains: `${name}.test`, root: `/www/${name}`, access_mode: 'none', locations: '[]' })
const instance = id => ({ server: { id, name: `mc-${id}`, status: 'stopped' }, running: false })

function use(t, file, options) {
  const h = component(file, options)
  t.after(() => h.unmount())
  return h
}

test('M18: renaming a remote task preserves node_id in the actual PUT', async t => {
  const api = mockApi(({ url }) => url === '/nodes' ? [node(7)] : [])
  const { state: s } = use(t, 'views/Cron.vue', { api })
  s.openEdit(task)
  await settle()
  s.form.name = 'renamed'
  await s.save()
  const put = api.calls.find(c => c.method === 'put')
  assert.equal(put.url, '/tasks/12')
  assert.equal(put.data.node_id, 7)
  assert.equal(put.data.name, 'renamed')
})

test('M18: deleted/unverifiable nodes block saving, never silently select local', async t => {
  let failed = false
  const api = mockApi(({ url }) => {
    if (url === '/nodes' && failed) throw new Error('offline')
    return []
  })
  const { state: s } = use(t, 'views/Cron.vue', { api })
  s.openEdit(task)
  await settle()
  assert.match(s.nodeIssue.value, /失效/)
  await s.save()
  assert.equal(s.form.node_id, 7)
  assert.equal(api.calls.filter(c => c.method === 'put').length, 0)
  failed = true
  await s.loadNodes()
  assert.match(s.nodeIssue.value, /无法确认/)
  await s.save()
  assert.equal(api.calls.filter(c => c.method === 'put').length, 0)
  s.form.node_id = 0 // Explicit user choice is the only local fallback.
  await s.save()
  assert.equal(api.calls.find(c => c.method === 'put').data.node_id, 0)
})

test('M19: stable path keys survive sorting; data replacement reconciles selection', async t => {
  const selected = []
  const h = use(t, 'components/WmTable.vue', {
    props: { data: [{ path: '/A/a' }, { path: '/A/b' }], rowKey: 'path' },
    attrs: { onSelectionChange: rows => selected.push(plain(rows)) },
    slots: { default: () => [{ type: {}, props: { type: 'selection' } }] }
  })
  const s = h.state
  s.rowSelection.value.onChange(['/A/b'], [s.rows.value[1]])
  h.props.data = [{ path: '/A/b' }, { path: '/A/a' }]
  assert.equal(s.rowKey(s.rows.value[0]), '/A/b')
  assert.deepEqual(plain(s.selectedKeys.value), ['/A/b'])
  h.props.data = [{ path: '/B/b' }]
  assert.deepEqual(plain(s.selectedKeys.value), [])
  assert.deepEqual(selected.at(-1), [])
  h.exposed.clearSelection()
  assert.deepEqual(selected.at(-1), [])
})

test('M19: navigating A → B clears both parent and table selection before reading', async t => {
  const reading = deferred()
  const api = mockApi(({ url }) => url === '/files/list' ? reading.promise : undefined)
  const { state: s } = use(t, 'views/Files.vue', { api })
  const table = use(t, 'components/WmTable.vue', {
    props: { data: [{ path: '/A/file' }], rowKey: 'path' },
    attrs: { onSelectionChange: rows => { s.selection.value = rows } },
    slots: { default: () => [{ type: {}, props: { type: 'selection' } }] }
  })
  s.fileTable.value = table.exposed
  s.items.value = [{ path: '/A/file' }]
  s.path.value = '/A'
  const stop = watch(s.items, rows => { table.props.data = rows }, { flush: 'sync' })
  t.after(stop)
  table.state.rowSelection.value.onChange(['/A/file'], table.state.rows.value)
  s.goPath('/B')
  assert.deepEqual(plain(s.selection.value), [])
  assert.deepEqual(plain(table.state.selectedKeys.value), [])
  assert.deepEqual(plain(s.items.value), [])
  await s.delSelected()
  await s.compress('zip')
  assert.equal(api.calls.filter(c => c.method === 'post').length, 0)
  reading.resolve({ path: '/B', items: [{ path: '/B/file' }] })
  await settle()
  assert.equal(s.items.value[0].path, '/B/file')
})

test('M19: confirmation keeps the displayed batch snapshot, not later selection', async t => {
  const confirmation = deferred()
  const api = mockApi(({ url }) => url === '/files/list' ? { path: '/B', items: [] } : {})
  const { state: s } = use(t, 'views/Files.vue', { api, confirm: () => confirmation.promise })
  s.selection.value = [{ path: '/A/confirmed' }]
  const deleting = s.delSelected()
  s.selection.value = [{ path: '/B/not-confirmed' }]
  confirmation.resolve()
  await deleting
  assert.deepEqual(plain(api.calls.find(c => c.url === '/files/delete').data.paths), ['/A/confirmed'])
})

test('M19: reverse directory responses cannot repopulate the old directory', async t => {
  const a = deferred(), b = deferred()
  const api = mockApi(({ data }) => data.params.path === '/A' ? a.promise : b.promise)
  const { state: s } = use(t, 'views/Files.vue', { api })
  s.goPath('/A')
  s.goPath('/B')
  b.resolve({ path: '/B', items: [{ path: '/B/new' }] })
  await settle()
  a.resolve({ path: '/A', items: [{ path: '/A/old' }] })
  await settle()
  assert.equal(s.path.value, '/B')
  assert.equal(s.items.value[0].path, '/B/new')
})

test('M20: delayed save/DNS/certificate use frozen A context and cannot close/change B', async t => {
  const firstSave = deferred(), dns = deferred(), issue = deferred(), saveB = deferred()
  const api = mockApi(({ method, url }) => {
    if (method === 'put' && url === '/sites/2') return saveB.promise
    if (method === 'put' && url === '/sites/1' && !api.calls.some(c => c.url === '/certs/issue-account')) return firstSave.promise
    if (url === '/dns/resolve-site') return dns.promise
    if (url === '/certs/issue-account') return issue.promise
    return []
  })
  const { state: s } = use(t, 'views/Website.vue', { api })
  s.openEdit(site(1, 'alpha'))
  Object.assign(s.form, { access_mode: 'direct', dns_account_id: 7, ssl_cert: '__auto__', extra: [{ prefix: '/a', target: '/alpha' }] })
  s.certEmail.value = 'a@example.test'
  const savingA = s.save()
  // Switch before the first request finishes, then save B while A is still issuing.
  s.openEdit(site(2, 'beta'))
  s.form.extra = [{ prefix: '/b', target: '/beta' }]
  s.certEmail.value = 'b@example.test'
  const savingB = s.save()
  firstSave.resolve({})
  await settle()
  const resolve = api.calls.find(c => c.url === '/dns/resolve-site')
  assert.deepEqual(plain(resolve.data), { site_id: 1, dns_account_id: 7 })
  dns.resolve([{ domain: 'alpha.test', status: 'success', value: '192.0.2.1', action: 'create' }])
  await settle()
  const issuing = api.calls.find(c => c.url === '/certs/issue-account')
  assert.deepEqual(plain(issuing.data), { domains: ['alpha.test'], email: 'a@example.test', dns_account_id: 7 })
  issue.resolve({ dir: '/certs/alpha.test' })
  await savingA
  const binding = api.calls.filter(c => c.method === 'put' && c.url === '/sites/1').at(-1)
  assert.equal(binding.data.name, 'alpha')
  assert.equal(binding.data.domains, 'alpha.test')
  assert.equal(binding.data.root, '/www/alpha')
  assert.equal(binding.data.dns_account_id, 7)
  assert.equal(binding.data.locations, '[{"prefix":"/a","target":"/alpha"}]')
  assert.equal(binding.data.ssl_cert, '/certs/alpha.test/fullchain.pem')
  assert.equal(s.form.name, 'beta')
  assert.equal(s.dlg.value, true)
  assert.equal(s.saving.value, true)
  assert.equal(s.arCert.value, null)
  assert.equal(s.arDlg.value, false)
  saveB.resolve({})
  await savingB
})

test('M20: CDN settings are captured before the first await without mutating the next editor', async t => {
  const first = deferred()
  const api = mockApi(({ method, url }) => method === 'put' ? first.promise : url === '/cdn/sites/1' ? { items: [] } : [])
  const { state: s } = use(t, 'views/Website.vue', { api })
  s.openEdit(site(1, 'alpha'))
  Object.assign(s.form, { access_mode: 'cdn', dns_account_id: 7 })
  Object.assign(s.cdnCfg, { package_id: 8, origin_addr: '192.0.2.1', origin_protocol: 'https', force_https: true })
  s.cdnStatus.value = { valid: true }
  const saving = s.save()
  s.openEdit(site(2, 'beta'))
  Object.assign(s.cdnCfg, { package_id: 9, origin_addr: '192.0.2.2', dns_account_id: 99 })
  first.resolve({})
  await saving
  const cdn = api.calls.find(c => c.url === '/cdn/sites/1')
  assert.deepEqual(plain(cdn.data), { package_id: 8, origin_addr: '192.0.2.1', origin_protocol: 'https', force_https: true, dns_account_id: 7 })
  assert.equal(s.cdnCfg.dns_account_id, 99)
  assert.equal(s.dlg.value, true)
})

test('M20: current-editor signing failure reports failure without binding a certificate', async t => {
  const api = mockApi(({ url }) => { if (url === '/certs/issue-account') throw new Error('issuance failed'); return [] })
  const { state: s } = use(t, 'views/Website.vue', { api })
  s.openEdit(site(1, 'alpha'))
  Object.assign(s.form, { ssl_cert: '__auto__', dns_account_id: 7 })
  await s.save()
  assert.equal(api.calls.filter(c => c.method === 'put').length, 1)
  assert.equal(s.arCert.value.ok, false)
  assert.match(s.arCert.value.text, /issuance failed/)
  assert.equal(s.saving.value, false)
})

test('M21: reverse file loads ignore old content/read-only and saving is gated until loaded', async t => {
  const a = deferred(), b = deferred()
  const api = mockApi(({ method, data }) => method === 'get' ? (data.params.file === 'a.toml' ? a.promise : b.promise) : {})
  const { state: s } = use(t, 'views/Tunnel.vue', { api })
  const row = { id: 'rt:1', restart_kind: 'systemd', read_only: false }
  const loadingA = s.openEdit(row, 'a.toml')
  await s.saveConf(true)
  assert.equal(api.calls.filter(c => c.method === 'post').length, 0)
  const loadingB = s.openEdit(row, 'b.toml')
  assert.equal(api.calls[0].data.signal.aborted, true)
  b.resolve({ content: 'B', read_only: false })
  await loadingB
  a.resolve({ content: 'A', read_only: true })
  await loadingA
  assert.equal(s.editContent.value, 'B')
  assert.equal(s.editRow.value.read_only, false)
  assert.equal(s.editLoaded.value, true)
})

test('M21: read failure, close and unmount keep the editor unsaveable', async t => {
  const reading = deferred()
  let fail = true
  const api = mockApi(({ method }) => { if (method === 'get') { if (fail) throw new Error('read failed'); return reading.promise } return {} })
  const h = use(t, 'views/Tunnel.vue', { api })
  const s = h.state
  await s.openEdit({ id: 'rt:1' }, 'bad.toml')
  assert.equal(s.editLoaded.value, false)
  assert.match(s.saveError.value, /read failed/)
  await s.saveConf(false)
  fail = false
  const pending = s.openEdit({ id: 'rt:1' }, 'slow.toml')
  s.editDlg.value = false
  h.unmount()
  reading.resolve({ content: 'late' })
  await pending
  assert.equal(s.editContent.value, '')
  assert.equal(s.editLoaded.value, false)
  assert.equal(api.calls.filter(c => c.method === 'post').length, 0)
})

test('M21: save uses file/content snapshot; old success cannot close a newer file', async t => {
  const writing = deferred()
  const api = mockApi(({ method, data }) => method === 'get' ? { content: data.params.file, read_only: false } : writing.promise)
  const { state: s } = use(t, 'views/Tunnel.vue', { api })
  const row = { id: 'rt:1', restart_kind: 'systemd' }
  await s.openEdit(row, 'a.toml')
  s.editContent.value = 'edited A'
  const save = s.saveConf(true)
  await s.openEdit({ ...row, id: 'rt:2' }, 'b.toml')
  writing.resolve({})
  await save
  const post = api.calls.find(c => c.method === 'post')
  assert.deepEqual(plain(post.data), { id: 'rt:1', file: 'a.toml', content: 'edited A', restart: true })
  assert.equal(s.editDlg.value, true)
  assert.equal(s.editFile.value, 'b.toml')
  assert.equal(s.editContent.value, 'b.toml')
  assert.equal(s.saving.value, false)
})

test('M22: terminal installation never recursively refreshes; polling starts after completion', async t => {
  const firstList = deferred()
  let first = true
  const api = mockApi(({ url }) => {
    if (url === '/mcservers') { if (first) { first = false; return firstList.promise } return [instance(1)] }
    if (url === '/mcservers/meta') return { cores: [] }
    if (url === '/mcservers/tasks') return [{ server_id: 1, status: 'done', logs: [], progress: 100 }]
  })
  const { state: s, timers } = use(t, 'views/McServer.vue', { api })
  s.instDlg.value = true
  s.instServerId.value = 1
  const pending = s.loadAll()
  await s.loadAll()
  await timers.advance(20000)
  assert.equal(api.calls.filter(c => c.url === '/mcservers').length, 1)
  assert.equal(timers.jobs.size, 0)
  firstList.resolve([instance(1)])
  await pending
  assert.equal(s.instTask.value.status, 'done')
  assert.equal(s.instDlg.value, true)
  assert.equal(api.calls.filter(c => c.url === '/mcservers').length, 1)
  await timers.advance(7999)
  assert.equal(api.calls.filter(c => c.url === '/mcservers').length, 1)
  await timers.advance(1)
  assert.equal(api.calls.filter(c => c.url === '/mcservers').length, 2)
  assert.equal(api.calls.filter(c => c.url === '/mcservers/tasks').length, 1)
})

test('M22/M23: one failed request waits for its sibling; unmount cancels and prevents rescheduling', async t => {
  const meta = deferred()
  const api = mockApi(({ url }) => { if (url === '/mcservers') throw new Error('list failed'); return meta.promise })
  const h = use(t, 'views/McServer.vue', { api })
  const pending = h.state.loadAll()
  await settle()
  await h.state.loadAll()
  assert.equal(api.calls.length, 2)
  assert.equal(h.timers.jobs.size, 0)
  h.unmount()
  assert.equal(api.calls[0].data.signal.aborted, true)
  meta.resolve({ cores: [] })
  await pending
  await h.timers.advance(20000)
  assert.equal(h.timers.jobs.size, 0)
  assert.equal(api.calls.length, 2)
})

test('M23: close cancels reconnection; switch keeps one new socket and ignores queued old events', async t => {
  const WebSocket = fakeWebSockets()
  const timers = fakeTimers()
  const { state: s } = use(t, 'views/McServer.vue', { WebSocket, timers })
  s.openConsole(instance(1))
  const first = WebSocket.instances[0]
  first.open()
  const lateMessage = first.onmessage, lateOpen = first.onopen, lateClose = first.onclose
  first.disconnect()
  const queuedReconnect = [...timers.jobs.values()][0].fn
  s.consoleDlg.value = false
  assert.equal(timers.jobs.size, 0)
  await timers.advance(2000)
  assert.equal(WebSocket.instances.length, 1)
  s.openConsole(instance(2))
  const second = WebSocket.instances[1]
  queuedReconnect() // A callback already queued before clearTimeout is also invalid.
  lateOpen({})
  lateClose({})
  lateMessage({ data: JSON.stringify({ type: 'log', data: 'old instance' }) })
  assert.equal(WebSocket.instances.length, 2)
  assert.equal(s.consoleRunning.value, false)
  assert.deepEqual(plain(s.consoleLines.value), [])
  second.open()
  second.message({ type: 'log', data: 'new instance' })
  s.consoleInput.value = 'list'
  s.sendCmd()
  assert.equal(second.sent.length, 1)
  assert.deepEqual(plain(s.consoleLines.value), ['new instance'])
  s.openConsole(instance(3))
  assert.equal(second.closed, true)
  assert.equal(WebSocket.instances.filter(ws => !ws.closed).length, 1)
  s.consoleDlg.value = false
  assert.equal(WebSocket.instances.filter(ws => !ws.closed).length, 0)
})

test('M23: unmount clears polling/action/reconnect timers and active sockets', async t => {
  const api = mockApi(({ url }) => url === '/mcservers' ? [instance(1)] : { cores: [] })
  const h = use(t, 'views/McServer.vue', { api })
  await h.state.loadAll()
  await h.state.act(instance(1), 'start')
  h.state.openConsole(instance(1))
  h.WebSocket.instances[0].disconnect()
  assert.equal(h.timers.jobs.size, 3)
  h.unmount()
  const count = api.calls.length
  await h.timers.advance(30000)
  assert.equal(api.calls.length, count)
  assert.equal(h.timers.jobs.size, 0)
  assert.equal(h.WebSocket.instances.filter(ws => !ws.closed).length, 0)
})
