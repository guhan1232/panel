<template>
  <div class="ui-page">
    <UiPageHeader
      title="Web 终端"
      description="多标签同时管理多台服务器；会话经登录态鉴权，全部操作审计。"
    >
      <template #actions>
        <UiButton size="sm" :icon="LinkOutlined" @click="openQuick">快速连接</UiButton>
        <UiButton size="sm" type="primary" :icon="PlusOutlined" @click="openAddHost">新增主机</UiButton>
      </template>
    </UiPageHeader>

    <!-- 主机收藏栏：本机 Shell 恒在第一行 -->
    <UiPanel title="SSH 主机" :description="hostDesc" :icon="CloudServerOutlined" flush>
      <UiTable :data="hostRows">
        <UiColumn label="主机" min-width="260">
          <template #default="{ row }">
            <div class="ui-col ui-col--tight">
              <button
                type="button"
                class="host-open"
                @click="row.__local ? openLocalTab() : openHostTab(row)"
              >
                {{ row.name || row.host }}
              </button>
              <span v-if="row.__local" class="ui-hint">面板所在服务器 · 本地 PTY，无需 SSH 凭据</span>
              <span v-else class="ui-mono ui-hint">{{ row.username }}@{{ row.host }}:{{ row.port }}</span>
            </div>
          </template>
        </UiColumn>
        <UiColumn label="认证" width="130">
          <template #default="{ row }">
            <UiStatusPill
              v-if="row.__local"
              label="本地 Shell"
              tone="ok"
              :dot="false"
            />
            <UiStatusPill
              v-else
              :label="row.auth_type === 'key' ? '私钥' : '密码'"
              tone="info"
              :dot="false"
            />
          </template>
        </UiColumn>
        <UiColumn label="排序" width="96">
          <template #default="{ row }">
            <div v-if="!row.__local" class="ui-row ui-row--tight">
              <UiButton
                size="sm"
                type="ghost"
                :icon="UpOutlined"
                :disabled="hostIndex(row) <= 0"
                title="上移"
                aria-label="上移"
                @click="moveHost(hostIndex(row), -1)"
              />
              <UiButton
                size="sm"
                type="ghost"
                :icon="DownOutlined"
                :disabled="hostIndex(row) >= hosts.length - 1"
                title="下移"
                aria-label="下移"
                @click="moveHost(hostIndex(row), 1)"
              />
            </div>
            <span v-else class="ui-hint">—</span>
          </template>
        </UiColumn>
        <UiColumn label="操作" width="200" align="right">
          <template #default="{ row }">
            <div class="ui-row ui-row--tight ui-row--end">
              <UiButton
                size="sm"
                type="text"
                @click="row.__local ? openLocalTab() : openHostTab(row)"
              >
                连接
              </UiButton>
              <template v-if="!row.__local">
                <UiButton size="sm" type="text" @click="openEditHost(row)">编辑</UiButton>
                <UiButton size="sm" type="danger-ghost" @click="removeHost(row)">删除</UiButton>
              </template>
            </div>
          </template>
        </UiColumn>
      </UiTable>
      <p v-if="!hosts.length" class="ui-hint host-empty">
        还没有收藏主机：点「新增主机」收藏常用 SSH；「快速连接」可不保存临时使用；本机 Shell 始终可用。
      </p>
    </UiPanel>

    <!-- 终端多标签 -->
    <UiPanel title="终端会话" :description="sessionDesc" :icon="Monitor">
      <template #actions>
        <UiSelect
          v-model="themeName"
          size="sm"
          style="width: 116px"
          :options="themeOptions"
          aria-label="终端配色"
          @change="applyTheme"
        />
        <UiButton size="sm" title="Ctrl+Shift+C" @click="copySel">复制</UiButton>
        <UiButton size="sm" title="Ctrl+Shift+V / 右键" @click="pasteClip">粘贴</UiButton>
        <UiButton size="sm" title="Ctrl+Shift+K" @click="clearTerm">清屏</UiButton>
        <UiButton size="sm" aria-label="减小字号" @click="fontDown">A-</UiButton>
        <UiChip mono>{{ fontSize }}px</UiChip>
        <UiButton size="sm" aria-label="增大字号" @click="fontUp">A+</UiButton>
        <UiButton size="sm" title="Ctrl+Shift+F" @click="toggleFullscreen">
          {{ fullscreen ? '退出全屏' : '全屏' }}
        </UiButton>
      </template>

      <!-- 标签条 -->
      <div class="ui-tabs__nav term-tabs" role="tablist">
        <div
          v-for="t in tabs"
          :key="t.id"
          class="ui-tab"
          :class="{ 'is-active': t.id === activeId }"
          role="tab"
          tabindex="0"
          :aria-selected="t.id === activeId"
          @click="activate(t.id)"
          @keydown.enter.prevent="activate(t.id)"
        >
          <i class="term-dot" :class="'s-' + (statusMap[t.id] || t.status)" />
          <span class="ui-tab__label">{{ t.title }}</span>
          <button
            type="button"
            class="term-tab__close"
            :aria-label="`关闭 ${t.title}`"
            @click.stop="closeTab(t.id)"
          >
            <Close />
          </button>
        </div>
        <span v-if="!tabs.length" class="ui-hint term-tabs__empty">没有打开的终端</span>
      </div>

      <!-- 终端区（所有标签 DOM 常驻，切标签时 display 切换保输出） -->
      <div class="term-area" :style="{ height: termHeight }">
        <div
          v-for="t in tabs"
          :key="t.id"
          v-show="t.id === activeId"
          class="term-pane"
          :style="{ background: paneBg }"
          :ref="(el: any) => setPane(t.id, el)"
        ></div>
        <div v-if="!tabs.length" class="term-empty">
          <UiEmpty
            title="没有打开的终端"
            description="从上方主机列表点「连接」，或使用「快速连接」临时连接；本机 Shell 始终可用。"
          />
        </div>
      </div>

      <!-- 移动端/触屏快捷键条 -->
      <div class="keybar">
        <button
          v-for="k in keyItems"
          :key="k.label"
          class="ui-btn ui-btn--sm key-btn"
          :title="k.title"
          @click="k.run"
        >
          {{ k.label }}
        </button>
        <UiButton
          size="sm"
          class="key-btn"
          :icon="Setting"
          title="自定义快捷键条"
          aria-label="自定义快捷键条"
          @click="openKeysModal"
        />
      </div>
      <p class="ui-hint">
        选中自动复制 · 右键复制/粘贴 · Ctrl+Shift+C/V 复制粘贴 · Ctrl+Shift+F 全屏 · Ctrl+Shift+K 清屏 · 空闲 10 分钟提醒、15 分钟自动断开
      </p>
    </UiPanel>

    <!-- 快速连接 / 主机编辑 抽屉 -->
    <UiDrawer v-model:open="dlgOpen" :title="dlgTitle" :width="680">
      <UiPanel title="连接信息" dense>
        <UiForm layout="vertical">
          <UiFormItem label="类型">
            <UiRadioGroup v-model:value="dlg.mode" :disabled="dlg.mode === 'edit'">
              <UiRadio value="quick">临时连接（不保存）</UiRadio>
              <UiRadio value="new">保存为收藏</UiRadio>
              <UiRadio v-if="dlg.mode === 'edit'" value="edit">编辑收藏</UiRadio>
            </UiRadioGroup>
          </UiFormItem>
          <UiFormItem v-if="dlg.mode !== 'quick'" label="备注名">
            <UiInput v-model="dlg.name" placeholder="如：生产 Web" />
          </UiFormItem>
          <UiFormItem label="主机" required>
            <UiInput v-model="dlg.host" placeholder="IP 或域名" />
          </UiFormItem>
          <UiFormItem label="端口">
            <div style="width: 168px">
              <UiInputNumber v-model="dlg.port" :min="1" :max="65535" style="width: 100%" />
            </div>
          </UiFormItem>
          <UiFormItem label="用户名" required>
            <UiInput v-model="dlg.username" placeholder="root" />
          </UiFormItem>
        </UiForm>
      </UiPanel>

      <UiPanel title="认证" dense>
        <UiForm layout="vertical">
          <UiFormItem label="认证方式">
            <UiRadioGroup v-model:value="dlg.authType">
              <UiRadio value="password">密码</UiRadio>
              <UiRadio value="key">私钥</UiRadio>
            </UiRadioGroup>
          </UiFormItem>
          <UiFormItem v-if="dlg.authType === 'password'" label="密码">
            <UiInputPassword
              v-model="dlg.password"
              :placeholder="dlg.mode === 'edit' ? '留空表示不修改' : ''"
            />
          </UiFormItem>
          <template v-else>
            <UiFormItem label="私钥（PEM）">
              <UiTextarea
                v-model="dlg.privateKey"
                :rows="4"
                class="ui-mono"
                placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
              />
            </UiFormItem>
            <UiFormItem label="私钥口令（可选）">
              <UiInputPassword v-model="dlg.passphrase" />
            </UiFormItem>
          </template>
        </UiForm>
        <UiAlert v-if="dlg.mode === 'quick'" tone="warn" title="临时连接">
          临时连接的凭据只在本次会话内存中使用，不落库、不保存。
        </UiAlert>
      </UiPanel>

      <template #footer>
        <UiButton @click="dlgOpen = false">取消</UiButton>
        <UiButton type="primary" data-testid="dlg-ok" @click="dlgOk">
          {{ dlg.mode === 'quick' ? '连接' : '保存' }}
        </UiButton>
      </template>
    </UiDrawer>

    <!-- 自定义快捷键条 -->
    <UiModal
      v-model:open="keysOpen"
      title="自定义快捷键条"
      ok-text="保存"
      cancel-text="取消"
      @ok="saveKeys"
    >
      <p class="ui-hint">
        每行一个按钮，格式 <span class="ui-kbd">显示文本:发送内容</span>，支持 \t \e（Esc）等转义；留空发送内容则只显示不可发。
      </p>
      <UiTextarea v-model="keysDraft" :rows="8" class="ui-mono" />
    </UiModal>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { confirmBox, toast } from '../ui/feedback'
import {
  Close,
  CloudServerOutlined,
  DownOutlined,
  LinkOutlined,
  Monitor,
  PlusOutlined,
  Setting,
  UpOutlined
} from '../ui/icons'
import api from '../api'
import { TermTab, THEMES, type HostInfo, type TabMsg } from './term-session'

interface HostRow extends HostInfo {
  /** 本机 Shell 行（非收藏主机，无凭据） */
  __local?: boolean
}

const hosts = ref<HostInfo[]>([])
const route = useRoute()
const router = useRouter()
const tabs = ref<TermTab[]>([])
const activeId = ref(0)
const statusMap = reactive<Record<number, string>>({})
const themeName = ref(localStorage.getItem('term_theme') || 'dark')
const fontSize = ref(14)
const fullscreen = ref(false)
const termHeight = computed(() => (fullscreen.value ? 'calc(100vh - 320px)' : '52vh'))
const panes = new Map<number, HTMLElement>()
const themeOptions = Object.entries(THEMES).map(([k, v]) => ({ value: k, label: v.name }))
// 终端容器底色随所选主题（与 xterm 实例自身主题底色一致）
const paneBg = computed(() => (THEMES[themeName.value] || THEMES.dark).bg)

const hostRows = computed<HostRow[]>(() => [
  {
    id: -1,
    name: '本机（面板所在服务器）',
    host: '',
    port: 0,
    username: '',
    auth_type: 'password',
    has_password: false,
    has_key: false,
    sort: -1,
    __local: true
  },
  ...hosts.value
])

const hostDesc = computed(() =>
  hosts.value.length
    ? `已收藏 ${hosts.value.length} 台 · 凭据云端 AES 加密存储，点击即开新标签连接；支持上/下移排序`
    : '本机 Shell 始终可用；收藏主机凭据云端 AES 加密存储'
)

const sessionDesc = computed(() =>
  tabs.value.length
    ? `${tabs.value.length} 个会话 · 多标签并行 · 会话经登录态鉴权，操作全部审计`
    : '多标签并行 · 会话经登录态鉴权，操作全部审计'
)

function hostIndex(row: HostRow): number {
  return hosts.value.findIndex((h) => h.id === row.id)
}

function setPane(id: number, el: any) {
  if (el) panes.set(id, el as HTMLElement)
  else panes.delete(id)
}

// ---- 快捷键条（可自定义，localStorage 持久化） ----
const DEFAULT_KEYS = 'Esc:\\e\nTab:\\t\nCtrl+C:\\x03\nCtrl+D:\\x04\nCtrl+U:\\x15\nCtrl+W:\\x17\n↑:\\e[A\n↓:\\e[B\n←:\\e[D\n→:\\e[C'
const keyItems = ref<{ label: string; title?: string; seq?: string; run: () => void }[]>([])
const keysOpen = ref(false)
const keysDraft = ref('')

function parseKeys(raw: string) {
  const items: { label: string; title?: string; seq?: string; run: () => void }[] = []
  for (const line of raw.split('\n')) {
    const s = line.trim()
    if (!s) continue
    const idx = s.indexOf(':')
    if (idx <= 0) continue
    const label = s.slice(0, idx).trim()
    let seq = s.slice(idx + 1)
    if (seq === undefined) seq = ''
    const decoded = seq.replace(/\\t/g, '\t').replace(/\\e/g, '\x1b').replace(/\\x([0-9a-fA-F]{2})/g, (_, h) => String.fromCharCode(parseInt(h, 16))).replace(/\\n/g, '\n')
    items.push({
      label,
      title: seq || undefined,
      seq: seq === '' ? undefined : decoded,
      run: () => {
        const t = activeTab()
        if (!t) return
        if (decoded !== '') t.send({ type: 'input', data: decoded })
        t.term.focus()
      }
    })
  }
  return items
}

function loadKeys() {
  const raw = localStorage.getItem('term_keys') || DEFAULT_KEYS
  keysDraft.value = raw
  keyItems.value = parseKeys(raw)
}

function openKeysModal() {
  keysOpen.value = true
}

function saveKeys() {
  localStorage.setItem('term_keys', keysDraft.value)
  keyItems.value = parseKeys(keysDraft.value)
  keysOpen.value = false
  toast.success('快捷键条已保存')
}

// ---- 空闲提醒 ----
async function handleIdle(t: TermTab, msg: string) {
  try {
    await confirmBox({ title: '会话空闲', content: msg, okText: '继续会话', cancelText: '断开' })
    t.keepAlive()
    toast.success('会话已保持')
  } catch {
    t.send({ type: 'input', data: 'exit\n' })
  }
}

// ---- 标签管理 ----
function activeTab() {
  return tabs.value.find((t) => t.id === activeId.value) || null
}

function activate(id: number) {
  activeId.value = id
  const t = tabs.value.find((x) => x.id === id)
  if (t) {
    requestAnimationFrame(() => {
      t.fitNow()
      t.term.focus()
    })
  }
}

function addTab(t: TermTab) {
  tabs.value.push(t)
  statusMap[t.id] = t.status
  t.onStatus = (id, s) => {
    statusMap[id] = s
  }
  t.onClose = (id) => {
    /* 保留标签显示断开状态，由用户手动关闭 */
  }
  t.onIdle = (msg) => handleIdle(t, msg)
  activeId.value = t.id
  requestAnimationFrame(() => {
    const el = panes.get(t.id)
    if (el && !el.dataset.mounted) {
      t.mount(el)
      el.dataset.mounted = '1'
    }
    t.fitNow()
    t.connect(t.pendingCred)
    t.term.focus()
  })
}

function closeTab(id: number) {
  const t = tabs.value.find((x) => x.id === id)
  if (t) t.destroy()
  delete statusMap[id]
  tabs.value = tabs.value.filter((x) => x.id !== id)
  if (activeId.value === id) activeId.value = tabs.value.length ? tabs.value[tabs.value.length - 1].id : 0
}

// ---- 连接入口 ----
function openHostTab(h: HostInfo) {
  const t = new TermTab({ title: h.name || h.host, hostId: h.id, hostLabel: h.username + '@' + h.host, theme: themeName.value, fontSize: fontSize.value })
  addTab(t)
}

// 本机 Shell（面板所在服务器，无需凭据）
function openLocalTab() {
  const t = new TermTab({ title: '本机', hostId: null, hostLabel: 'local', theme: themeName.value, fontSize: fontSize.value, mode: 'local' })
  addTab(t)
}

// 容器终端（docker exec 交互；DockerStore「终端」按钮跳转带 ?container= 自动开标签）
function openDockerTab(name: string) {
  const t = new TermTab({ title: name, hostId: null, hostLabel: 'docker', theme: themeName.value, fontSize: fontSize.value, mode: 'docker', container: name })
  addTab(t)
}

let dlg = reactive({ mode: 'quick' as 'quick' | 'new' | 'edit', id: 0, name: '', host: '', port: 22, username: 'root', authType: 'password' as 'password' | 'key', password: '', privateKey: '', passphrase: '' })
const dlgOpen = ref(false)
const dlgTitle = computed(() => (dlg.mode === 'edit' ? '编辑主机' : dlg.mode === 'quick' ? '快速连接（不保存）' : '新增收藏主机'))

function openQuick() {
  Object.assign(dlg, { mode: 'quick', id: 0, name: '', host: '', port: 22, username: 'root', authType: 'password', password: '', privateKey: '', passphrase: '' })
  dlgOpen.value = true
}

function openAddHost() {
  Object.assign(dlg, { mode: 'new', id: 0, name: '', host: '', port: 22, username: 'root', authType: 'password', password: '', privateKey: '', passphrase: '' })
  dlgOpen.value = true
}

function openEditHost(h: HostInfo) {
  Object.assign(dlg, { mode: 'edit', id: h.id, name: h.name, host: h.host, port: h.port, username: h.username, authType: h.auth_type, password: '', privateKey: '', passphrase: '' })
  dlgOpen.value = true
}

async function dlgOk() {
  if (!dlg.host || !dlg.username) {
    toast.warning('请填写主机与用户名')
    return
  }
  if (dlg.mode === 'quick') {
    const cred: TabMsg = { type: 'cred', host: dlg.host, port: dlg.port, username: dlg.username, auth_type: dlg.authType, password: dlg.password, private_key: dlg.privateKey, passphrase: dlg.passphrase }
    const t = new TermTab({ title: dlg.host, hostId: null, hostLabel: dlg.username + '@' + dlg.host, theme: themeName.value, fontSize: fontSize.value })
    t.pendingCred = cred
    addTab(t)
    dlgOpen.value = false
    return
  }
  const payload: any = { name: dlg.name, host: dlg.host, port: dlg.port, username: dlg.username, auth_type: dlg.authType }
  if (dlg.authType === 'password') payload.password = dlg.password
  else {
    payload.private_key = dlg.privateKey
    payload.passphrase = dlg.passphrase
  }
  if (dlg.mode === 'edit') {
    await api.put('/term/hosts/' + dlg.id, payload)
  } else {
    await api.post('/term/hosts', payload)
  }
  dlgOpen.value = false
  toast.success('已保存')
  loadHosts()
}

// ---- 主机 CRUD / 排序 ----
async function loadHosts(): Promise<HostInfo[]> {
  try {
    hosts.value = (await api.get('/term/hosts')) as any
  } catch {
    hosts.value = []
  }
  return hosts.value
}

async function moveHost(i: number, d: number) {
  if (i < 0) return
  const arr = [...hosts.value]
  const [it] = arr.splice(i, 1)
  arr.splice(i + d, 0, it)
  hosts.value = arr
  await api.post('/term/hosts/reorder', { ids: arr.map((h) => h.id) })
}

async function removeHost(h: HostInfo) {
  try {
    await confirmBox({
      title: '删除收藏主机',
      content: `确认删除收藏「${h.name || h.host}」？`,
      okText: '删除',
      cancelText: '取消',
      danger: true
    })
  } catch {
    return
  }
  await api.delete('/term/hosts/' + h.id)
  loadHosts()
}

// ---- 终端操作 ----
function copySel() {
  const t = activeTab()
  if (!t) return
  const sel = t.term.getSelection()
  if (sel && navigator.clipboard) navigator.clipboard.writeText(sel).catch(() => {})
}

async function pasteClip() {
  const t = activeTab()
  if (!t) return
  try {
    const text = await navigator.clipboard.readText()
    t.paste(text)
  } catch {
    toast.warning('浏览器拒绝了剪贴板权限，请使用 Ctrl+Shift+V 或右键粘贴')
  }
}

function clearTerm() {
  activeTab()?.term.clear()
}

function fontUp() {
  if (fontSize.value >= 28) return
  fontSize.value++
  applyFont()
}

function fontDown() {
  if (fontSize.value <= 10) return
  fontSize.value--
  applyFont()
}

function applyFont() {
  for (const t of tabs.value) {
    t.term.options.fontSize = fontSize.value
    t.fitNow()
  }
}

function applyTheme() {
  localStorage.setItem('term_theme', themeName.value)
  const th = THEMES[themeName.value]
  for (const t of tabs.value) t.term.options.theme = { background: th.bg, foreground: th.fg, cursor: th.cursor, selectionBackground: th.sel }
}

function toggleFullscreen() {
  fullscreen.value = !fullscreen.value
  requestAnimationFrame(() => activeTab()?.fitNow())
}

function onKey(e: KeyboardEvent) {
  if (!e.ctrlKey || !e.shiftKey) return
  const k = e.key.toLowerCase()
  if (k === 'v') {
    e.preventDefault()
    pasteClip()
  } else if (k === 'c') {
    const t = activeTab()
    if (t?.term.hasSelection()) e.preventDefault()
  } else if (k === 'f') {
    e.preventDefault()
    toggleFullscreen()
  } else if (k === 'k') {
    e.preventDefault()
    clearTerm()
  } else if (/^[1-9]$/.test(k) && e.altKey) {
    // Ctrl+Shift+1..9 切标签
    e.preventDefault()
    const idx = parseInt(k) - 1
    if (tabs.value[idx]) activate(tabs.value[idx].id)
  }
}

let mounted = true // N20：onMounted 是 async，loadHosts 返回前卸载则不再建连

onMounted(async () => {
  window.addEventListener('keydown', onKey)
  loadKeys()
  // 容器终端直连：/terminal?container=xxx（来自 DockerStore）只开该容器终端
  const ct = String(route.query.container || '')
  if (ct) {
    openDockerTab(ct)
    router.replace({ query: {} })
    return
  }
  // 默认连接：有收藏主机时自动连第一台（SSH）；否则默认连本机 Shell
  const list = await loadHosts()
  if (!mounted) return
  if (list.length) openHostTab(list[0])
  else openLocalTab()
})

onBeforeUnmount(() => {
  mounted = false
  window.removeEventListener('keydown', onKey)
  for (const t of tabs.value) t.destroy()
})
</script>

<style scoped>
/* 主机名：整行点击建连，视觉仍是链接 */
.host-open {
  border: 0;
  background: transparent;
  padding: 0;
  font: inherit;
  font-weight: 600;
  color: var(--ui-ink);
  text-align: left;
  cursor: pointer;
}
.host-open:hover {
  color: var(--ui-primary);
}
.host-empty {
  padding: 10px var(--ui-s4);
  border-top: 1px solid var(--ui-line);
}

/* 标签条：复用 .ui-tabs__nav / .ui-tab，只补状态点与关闭钮 */
.term-tabs {
  align-items: center;
}
.term-tabs__empty {
  padding: 7px 12px;
}
.term-dot {
  width: 7px;
  height: 7px;
  flex: 0 0 7px;
  border-radius: 50%;
  background: var(--ui-ink-4);
}
.term-dot.s-connecting {
  background: var(--ui-warn);
}
.term-dot.s-connected {
  background: var(--ui-ok);
}
.term-tab__close {
  display: inline-flex;
  border: 0;
  background: transparent;
  padding: 2px;
  border-radius: var(--ui-r-xs);
  color: var(--ui-ink-3);
  font-size: 11px;
  cursor: pointer;
}
.term-tab__close:hover {
  background: var(--ui-sunken);
  color: var(--ui-ink);
}

/* 终端区：画布保持代码底色 */
.term-area {
  position: relative;
  min-height: 300px;
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-r-md);
  overflow: hidden;
  background: var(--ui-code-bg);
}
.term-pane {
  width: 100%;
  height: 100%;
  padding: 8px 10px;
}
.term-empty {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  background: var(--ui-raised);
}

/* 快捷键条（移动端友好：横向滚动） */
.keybar {
  display: flex;
  gap: 6px;
  overflow-x: auto;
  padding-bottom: 2px;
}
.key-btn {
  min-width: 52px;
  font-family: var(--ui-mono);
}
</style>
