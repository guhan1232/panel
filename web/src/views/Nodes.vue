<template>
  <div class="ui-page">
    <!-- Agent 接入 -->
    <UiPanel title="Agent 接入" description="通过 WebSocket 反连，被控端无需开放端口" :icon="Share">
      <div class="ui-row">
        <UiInput
          :model-value="agentCmd"
          readonly
          class="ui-mono ui-grow"
          aria-label="Agent 接入命令"
        />
        <UiButton size="sm" @click="copyCmd">复制</UiButton>
        <UiDropdown v-if="auth.role === 'admin'" placement="bottomRight">
          <UiButton size="sm">更多<ArrowDown class="caret" /></UiButton>
          <template #overlay>
            <UiMenu>
              <UiMenuItem @click="regenToken">重置 Token</UiMenuItem>
            </UiMenu>
          </template>
        </UiDropdown>
        <UiButton v-if="auth.role === 'admin'" type="primary" size="sm" @click="openSSH">
          SSH 自动安装
        </UiButton>
        <UiButton size="sm" :icon="Reload" @click="load">刷新</UiButton>
      </div>

      <UiAlert tone="neutral">
        在目标服务器下载对应架构的 hanyuxin-agent 并运行（需面板防火墙放行面板端口）；接入后每 15 秒上报一次指标，断线自动重连。admin
        可用「SSH 自动安装」免手动部署。
      </UiAlert>
    </UiPanel>

    <!-- 节点列表 -->
    <UiPanel
      title="节点列表"
      :description="`共 ${nodes.length} 个节点 · ${onlineCount} 在线 · 在线状态依据最近心跳判定`"
      :icon="Platform"
      flush
    >
      <template #actions>
        <UiButton size="sm" :icon="Reload" @click="load">刷新</UiButton>
      </template>

      <UiTable
        :data="nodes"
        :loading="loading"
        empty-title="还没有接入节点"
        empty-description="复制上方接入命令，在目标服务器启动 Agent 后即可在此看到节点。"
      >
        <UiColumn label="节点" min-width="130">
          <template #default="{ row }"><b>{{ row.node.name }}</b></template>
        </UiColumn>
        <UiColumn label="主机" min-width="140">
          <template #default="{ row }"><span class="ui-mono">{{ row.node.hostname }}</span></template>
        </UiColumn>
        <UiColumn label="系统 / 架构" min-width="160">
          <template #default="{ row }">{{ row.node.os }} / {{ row.node.arch }}</template>
        </UiColumn>
        <UiColumn label="IP" width="140">
          <template #default="{ row }"><span class="ui-mono">{{ row.node.ip }}</span></template>
        </UiColumn>
        <UiColumn label="状态" width="100">
          <template #default="{ row }">
            <UiStatusPill :label="row.online ? '在线' : '离线'" :tone="row.online ? 'ok' : 'neutral'" :pulse="row.online" />
          </template>
        </UiColumn>
        <UiColumn label="最近心跳" width="180">
          <template #default="{ row }"><span class="ui-mono ui-muted">{{ fmtTime(row.node.last_seen) }}</span></template>
        </UiColumn>
        <UiColumn label="Agent" width="90">
          <template #default="{ row }"><span class="ui-mono">{{ row.node.version }}</span></template>
        </UiColumn>
        <UiColumn label="操作" width="230" align="right">
          <template #default="{ row }">
            <UiButton type="text" size="sm" @click="openMetrics(row)">指标</UiButton>
            <UiDropdown placement="bottomRight" :disabled="!row.online || auth.role === 'viewer'">
              <UiButton type="text" size="sm" :disabled="!row.online || auth.role === 'viewer'">
                远程<ArrowDown class="caret" />
              </UiButton>
              <template #overlay>
                <UiMenu>
                  <UiMenuItem @click="openExec(row)">命令</UiMenuItem>
                  <UiMenuItem @click="openFiles(row)">文件</UiMenuItem>
                  <UiMenuItem @click="openNodeTerm(row)">终端</UiMenuItem>
                </UiMenu>
              </template>
            </UiDropdown>
            <UiButton v-if="auth.role === 'admin'" type="danger-ghost" size="sm" @click="del(row)">删除</UiButton>
          </template>
        </UiColumn>
      </UiTable>
    </UiPanel>

    <!-- 节点指标 -->
    <UiDrawer v-model:open="mDlg" :title="`节点指标 - ${mNode?.node?.name || ''}`" wide>
      <UiToolbar>
        <UiRadioGroup v-model:value="mRange" button size="sm" @change="loadMetrics">
          <UiRadioButton value="hour">近 1 小时</UiRadioButton>
          <UiRadioButton value="month">近 30 天</UiRadioButton>
        </UiRadioGroup>
        <UiButton size="sm" :icon="Reload" @click="loadMetrics">刷新</UiButton>
        <template #note>
          {{ mRange === 'hour' ? '近 1 小时（15s 采样，保留 3 天）' : '近 30 天（小时聚合，长期保留）' }}
        </template>
      </UiToolbar>

      <UiPanel title="CPU / 内存" :icon="CpuFill" dense>
        <div ref="chartEl" style="height: 300px"></div>
      </UiPanel>
      <UiPanel v-show="mRange === 'hour'" title="网络流量" :icon="TrendFill" dense>
        <div ref="netEl" style="height: 240px"></div>
      </UiPanel>
    </UiDrawer>

    <!-- 节点文件 -->
    <UiDrawer v-model:open="fDlg" :title="`节点文件 - ${fNode?.name || ''}`" wide>
      <div class="ui-row">
        <UiInput
          v-model="fPath"
          class="ui-mono ui-grow"
          placeholder="绝对路径，如 /root"
          @press-enter="loadFiles"
        />
        <UiButton size="sm" @click="loadFiles">前往</UiButton>
        <UiButton size="sm" @click="fUp()">上级</UiButton>
        <UiUpload :before-upload="uploadFile">
          <UiButton size="sm" type="primary">上传到当前目录</UiButton>
        </UiUpload>
      </div>

      <UiPanel flush>
        <UiTable :data="files" :loading="fLoading" max-height="480" empty-title="空目录">
          <UiColumn label="名称" min-width="240">
            <template #default="{ row }">
              <a v-if="row.is_dir" class="ui-mono ui-link" @click="enterDir(row)">{{ row.name }}/</a>
              <span v-else class="ui-mono">{{ row.name }}</span>
            </template>
          </UiColumn>
          <UiColumn label="大小" width="110" align="right">
            <template #default="{ row }">
              <span class="ui-mono">{{ row.is_dir ? '-' : fmtSize(row.size) }}</span>
            </template>
          </UiColumn>
          <UiColumn label="权限" width="120">
            <template #default="{ row }"><span class="ui-mono">{{ row.mode }}</span></template>
          </UiColumn>
          <UiColumn label="修改时间" width="170">
            <template #default="{ row }"><span class="ui-mono ui-muted">{{ row.mod_time }}</span></template>
          </UiColumn>
          <UiColumn label="操作" width="150" align="right">
            <template #default="{ row }">
              <UiButton v-if="!row.is_dir" type="text" size="sm" @click="downloadFile(row)">下载</UiButton>
              <UiButton type="danger-ghost" size="sm" @click="deleteFile(row)">删除</UiButton>
            </template>
          </UiColumn>
        </UiTable>
      </UiPanel>

      <UiAlert tone="warn">远程文件操作经 Agent 通道执行并审计；删除为递归删除，请谨慎。</UiAlert>
    </UiDrawer>

    <!-- 节点终端 -->
    <UiDrawer
      v-model:open="tDlg"
      :title="`节点终端 - ${tNode?.name || ''}`"
      wide
      @close="closeNodeTerm"
    >
      <div ref="ntBox" class="term-box" style="height: 460px"></div>
    </UiDrawer>

    <!-- 远程命令 -->
    <UiModal
      v-model:open="eDlg"
      :title="`远程命令 - ${eNode?.node?.name || ''}`"
      :width="680"
      ok-text="执行"
      cancel-text="关闭"
      :confirm-loading="eRunning"
      @ok="runExec"
    >
      <UiTextarea v-model="eScript" :rows="6" class="ui-mono" placeholder="bash 命令，如：df -h" />
      <UiAlert tone="warn">超时 {{ eTimeout }}s；命令经审计记录，请确认执行内容。</UiAlert>
      <UiCodeBlock v-if="eResult" :content="eResult" label="remote exec output" />
    </UiModal>

    <!-- SSH 自动安装 Agent -->
    <UiDrawer v-model:open="sDlg" title="SSH 自动安装 Agent" :width="680">
      <UiForm layout="vertical" @submit.prevent>
        <UiPanel title="连接信息" dense>
          <UiFormItem label="目标主机">
            <UiInput v-model="sshForm.host" placeholder="IP 或主机名" />
          </UiFormItem>
          <UiFormItem label="SSH 端口">
            <UiInputNumber v-model="sshForm.port" :min="1" :max="65535" style="width: 180px" />
          </UiFormItem>
          <UiFormItem label="用户名">
            <UiInput v-model="sshForm.user" placeholder="root" />
          </UiFormItem>
        </UiPanel>

        <UiPanel title="认证" dense>
          <UiFormItem label="认证方式">
            <UiRadioGroup v-model:value="sshForm.auth_type" button>
              <UiRadioButton value="password">密码</UiRadioButton>
              <UiRadioButton value="key">私钥</UiRadioButton>
            </UiRadioGroup>
          </UiFormItem>
          <UiFormItem v-if="sshForm.auth_type === 'password'" label="密码">
            <UiInputPassword v-model="sshForm.password" placeholder="SSH 登录密码" />
          </UiFormItem>
          <template v-else>
            <UiFormItem label="私钥">
              <UiTextarea
                v-model="sshForm.private_key"
                :rows="5"
                class="ui-mono"
                placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
              />
            </UiFormItem>
            <UiFormItem label="私钥口令">
              <UiInputPassword v-model="sshForm.passphrase" placeholder="无口令留空" />
            </UiFormItem>
          </template>
        </UiPanel>

        <UiPanel title="节点信息" dense>
          <UiFormItem label="节点名">
            <UiInput v-model="sshForm.name" placeholder="留空默认取目标机主机名" />
          </UiFormItem>
          <UiFormItem label="面板地址">
            <UiInput v-model="sshForm.server" placeholder="ws://IP:端口（目标机需可达）" />
          </UiFormItem>
        </UiPanel>
      </UiForm>

      <UiAlert tone="neutral">
        流程：探测架构 → 推送 Agent（面板同目录优先，缺失时目标机从仓库下载）→ 注册 systemd 服务 → 自动上线。SSH
        凭据仅本次使用，不保存。
      </UiAlert>

      <template #footer>
        <UiButton @click="sDlg = false">取消</UiButton>
        <UiButton type="primary" :loading="sRunning" @click="runSSHInstall">安装并接入</UiButton>
      </template>
    </UiDrawer>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'

echarts.use([LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer])
import { toast, confirmBox } from '../ui/feedback'
import { ArrowDown, CpuFill, Platform, Reload, Share, TrendFill } from '../ui/icons'
import api from '../api'
import { fmtBytes, fmtTime, chartPalette, codeBg } from '../utils'
import { useAuth } from '../stores/auth'

const auth = useAuth()
const nodes = ref<any[]>([])
const loading = ref(false)
const token = ref('')
const mDlg = ref(false)
const mRange = ref<'hour' | 'month'>('hour')
const eDlg = ref(false)
const mNode = ref<any>(null)
const eNode = ref<any>(null)
const eScript = ref('')
const eTimeout = ref(120)
const eResult = ref('')
const eRunning = ref(false)
const chartEl = ref<HTMLElement>()
const netEl = ref<HTMLElement>()
let cpuChart: echarts.ECharts | null = null
let netChart: echarts.ECharts | null = null

const onlineCount = computed(() => nodes.value.filter((n) => n.online).length)

const agentCmd = computed(() =>
  `./hanyuxin-agent -s ${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host} -t ${token.value || '<token>'} -name <节点名>`
)

function fade(hex: string, alpha: number) {
  const h = hex.replace('#', '')
  const full = h.length === 3 ? h.split('').map((c) => c + c).join('') : h
  const n = parseInt(full, 16)
  return `rgba(${(n >> 16) & 255}, ${(n >> 8) & 255}, ${n & 255}, ${alpha})`
}
function grad(color: string, alpha: number) {
  return new echarts.graphic.LinearGradient(0, 0, 0, 1, [
    { offset: 0, color: fade(color, alpha) },
    { offset: 1, color: fade(color, 0.01) }
  ])
}

async function load() {
  loading.value = true
  try {
    nodes.value = (await api.get('/nodes')) as any
    if (auth.role === 'admin') {
      try {
        token.value = ((await api.get('/nodes/token')) as any).token
      } catch {
        /* 非 admin 忽略 */
      }
    }
  } finally {
    loading.value = false
  }
}

async function copyCmd() {
  try {
    await navigator.clipboard.writeText(agentCmd.value)
    toast.success('已复制')
  } catch {
    toast.warning(agentCmd.value)
  }
}

async function regenToken() {
  try {
    await confirmBox({
      title: '重置 Token',
      content: '重置后已有 Agent 将无法重新连接（在连会话保留），需用新 token 重启 Agent，继续？',
      danger: true
    })
  } catch {
    return
  }
  token.value = ((await api.post('/nodes/token/regenerate')) as any).token
  toast.success('已重置')
}

// ---- SSH 自动安装 Agent ----
const sDlg = ref(false)
const sRunning = ref(false)
const emptySSHForm = () => ({
  host: '', port: 22, user: 'root', auth_type: 'password', password: '',
  private_key: '', passphrase: '', name: '',
  server: `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}`
})
const sshForm = reactive(emptySSHForm())

function openSSH() {
  Object.assign(sshForm, emptySSHForm())
  sDlg.value = true
}

async function runSSHInstall() {
  if (!sshForm.host.trim()) {
    toast.warning('请填写目标主机')
    return
  }
  if (sshForm.auth_type === 'password' && !sshForm.password) {
    toast.warning('请填写 SSH 密码')
    return
  }
  sRunning.value = true
  try {
    const d: any = await api.post('/nodes/ssh-install', sshForm, { timeout: 900000 })
    toast.success(`节点「${d.name}」已接入（${d.arch}${d.systemd ? ' · systemd' : ''}）`)
    sDlg.value = false
    load()
  } finally {
    sRunning.value = false
  }
}

function disposeCharts() {
  cpuChart?.dispose()
  cpuChart = null
  netChart?.dispose()
  netChart = null
}

function openMetrics(row: any) {
  mNode.value = row
  mDlg.value = true
  nextTick(() => {
    if (!cpuChart && chartEl.value) cpuChart = echarts.init(chartEl.value)
    if (!netChart && netEl.value) netChart = echarts.init(netEl.value)
    loadMetrics()
  })
}

// 抽屉关闭会卸载图表容器：必须一并销毁 ECharts 实例，否则再次打开时画布已脱离文档
watch(mDlg, (open) => {
  if (!open) disposeCharts()
})

async function loadMetrics() {
  if (!mNode.value) return
  let hist: any[]
  if (mRange.value === 'month') {
    const rows: any[] = (await api.get(`/nodes/${mNode.value.node.id}/metrics/hourly?days=30`)) as any
    hist = rows.map((r: any) => [new Date(r.hour).getTime(), r])
  } else {
    const rows: any[] = (await api.get(`/nodes/${mNode.value.node.id}/metrics?limit=240`)) as any
    hist = rows.map((r) => [new Date(r.time).getTime(), r])
  }
  const p = chartPalette()
  const base = {
    tooltip: {
      trigger: 'axis' as const,
      backgroundColor: p.surface,
      borderColor: p.line,
      borderWidth: 1,
      textStyle: { color: p.ink, fontSize: 12 },
      axisPointer: { lineStyle: { color: p.line } }
    },
    legend: { top: 0, right: 0, itemWidth: 12, itemHeight: 8, textStyle: { color: p.muted, fontSize: 11 } },
    xAxis: { type: 'time' as const, axisLine: { show: false }, axisTick: { show: false }, axisLabel: { color: p.muted, fontSize: 10 } }
  }

  cpuChart?.setOption({
    ...base,
    legend: { ...base.legend, data: ['CPU %', '内存 %'] },
    grid: { left: 44, right: 12, top: 30, bottom: 24 },
    yAxis: {
      type: 'value' as const, max: 100,
      axisLabel: { color: p.muted, fontSize: 10 },
      splitLine: { lineStyle: { color: p.line, type: 'dashed' as const } }
    },
    series: [
      { name: 'CPU %', type: 'line', showSymbol: false, smooth: true, lineStyle: { width: 2.2, color: p.accent }, itemStyle: { color: p.accent }, areaStyle: { color: grad(p.accent, 0.24) }, data: hist.map(([t, r]: any) => [t, +(mRange.value === 'month' ? r.avg_cpu : r.cpu).toFixed(1)]) },
      { name: '内存 %', type: 'line', showSymbol: false, smooth: true, lineStyle: { width: 2.2, color: p.success }, itemStyle: { color: p.success }, areaStyle: { color: grad(p.success, 0.2) }, data: hist.map(([t, r]: any) => [t, +(mRange.value === 'month' ? r.avg_mem : r.mem_pct).toFixed(1)]) }
    ]
  } as any, true)
  netChart?.setOption({
    ...base,
    tooltip: { ...base.tooltip, valueFormatter: (v: number) => fmtBytes(v) + '/s' },
    legend: { ...base.legend, data: ['下载', '上传'] },
    grid: { left: 64, right: 12, top: 30, bottom: 24 },
    yAxis: {
      type: 'value' as const,
      axisLabel: { color: p.muted, fontSize: 10, formatter: (v: number) => fmtBytes(v) },
      splitLine: { lineStyle: { color: p.line, type: 'dashed' as const } }
    },
    series: [
      { name: '下载', type: 'line', showSymbol: false, smooth: true, lineStyle: { width: 2.2, color: p.accent }, itemStyle: { color: p.accent }, areaStyle: { color: grad(p.accent, 0.2) }, data: hist.map(([t, r]) => [t, r.recv]) },
      { name: '上传', type: 'line', showSymbol: false, smooth: true, lineStyle: { width: 2.2, color: p.warning }, itemStyle: { color: p.warning }, areaStyle: { color: grad(p.warning, 0.18) }, data: hist.map(([t, r]) => [t, r.sent]) }
    ]
  } as any, true)
}

function openExec(row: any) {
  eNode.value = row
  eScript.value = ''
  eResult.value = ''
  eDlg.value = true
}

async function runExec() {
  if (!eScript.value.trim()) {
    toast.warning('请输入命令')
    return
  }
  eRunning.value = true
  eResult.value = ''
  try {
    const d: any = await api.post(`/nodes/${eNode.value.node.id}/exec`, { script: eScript.value, timeout_sec: eTimeout.value }, { timeout: 600000 })
    eResult.value = (d.err ? `执行错误: ${d.err}\n` : '') + (d.output || '（无输出）') + `\n[exit ${d.exit}]`
  } finally {
    eRunning.value = false
  }
}

async function del(row: any) {
  try {
    await confirmBox({
      title: '删除节点',
      content: `确认删除节点「${row.node.name}」？其历史指标将一并删除`,
      danger: true
    })
  } catch {
    return
  }
  await api.delete(`/nodes/${row.node.id}`)
  load()
}

onBeforeUnmount(() => {
  disposeCharts()
  // N19：终端抽屉开着时经浏览器后退离开，节点 root shell 通道需主动关闭，
  // 否则残留在服务端直到空闲超时（15 分钟）
  closeNodeTerm()
})

onMounted(load)

const fDlg = ref(false)
const fNode = ref<any>(null)
const fPath = ref('/root')
const files = ref<any[]>([])
const fLoading = ref(false)
const tDlg = ref(false)
const tNode = ref<any>(null)
let ntTerm: any = null
let ntWS: WebSocket | null = null
let ntBox: any = null
let ntFit: any = null

function fmtSize(x: number) {
  if (x >= 1048576) return (x / 1048576).toFixed(1) + ' MB'
  if (x >= 1024) return (x / 1024).toFixed(1) + ' KB'
  return x + ' B'
}

function openFiles(row: any) {
  fNode.value = { id: row.node.id, name: row.node.name }
  fPath.value = '/root'
  fDlg.value = true
  loadFiles()
}

async function loadFiles() {
  fLoading.value = true
  try {
    const d: any = await api.get(`/nodes/${fNode.value.id}/files`, { params: { path: fPath.value } })
    files.value = d.entries || []
    fPath.value = d.path
  } catch (e: any) {
    toast.error(e?.msg || '目录读取失败')
  } finally {
    fLoading.value = false
  }
}

function enterDir(row: any) {
  fPath.value = (fPath.value.replace(/\/+$/, '')) + '/' + row.name
  loadFiles()
}

function fUp() {
  fPath.value = fPath.value.replace(/\/+$/, '').split('/').slice(0, -1).join('/') || '/'
  loadFiles()
}

async function downloadFile(row: any) {
  const d: any = await api.get(`/nodes/${fNode.value.id}/file`, { params: { path: fPath.value.replace(/\/+$/, '') + '/' + row.name } })
  const bin = atob(d.data)
  const arr = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) arr[i] = bin.charCodeAt(i)
  const url = URL.createObjectURL(new Blob([arr]))
  const a = document.createElement('a')
  a.href = url
  a.download = row.name
  a.click()
  URL.revokeObjectURL(url)
}

async function deleteFile(row: any) {
  try {
    await confirmBox({
      title: '删除',
      content: `确认删除远程文件「${row.name}」？（目录递归删除）`,
      danger: true
    })
  } catch { return }
  await api.delete(`/nodes/${fNode.value.id}/file`, { params: { path: fPath.value.replace(/\/+$/, '') + '/' + row.name, force: 1 } })
  toast.success('已删除')
  loadFiles()
}

async function uploadFile(file: File) {
  const reader = new FileReader()
  reader.onload = async () => {
    const b64 = btoa(new Uint8Array(reader.result as ArrayBuffer).reduce((s, b) => s + String.fromCharCode(b), ''))
    const name = fPath.value.replace(/\/+$/, '') + '/' + file.name
    await api.post(`/nodes/${fNode.value.id}/file`, { path: name, data: b64 })
    toast.success('已上传 ' + file.name)
    loadFiles()
  }
  reader.readAsArrayBuffer(file)
  return false
}

function openNodeTerm(row: any) {
  tNode.value = { id: row.node.id, name: row.node.name }
  tDlg.value = true
  setTimeout(() => {
    connectNodeTerm()
  }, 300)
}

async function connectNodeTerm() {
  if (!ntBox.value) {
    await nextTick()
  }
  const XTerm = await import('@xterm/xterm').then((m) => m.Terminal)
  const XFit = await import('@xterm/addon-fit').then((m) => m.FitAddon)
  await import('@xterm/xterm/css/xterm.css').catch(() => {})
  ntTerm = new XTerm({ cursorBlink: true, fontSize: 13, theme: { background: codeBg() } })
  ntFit = new XFit()
  ntTerm.loadAddon(ntFit)
  if (ntBox.value) {
    ntTerm.open(ntBox.value)
    ntFit.fit()
  }
  ntTerm.onData((d: string) => {
    if (ntWS && ntWS.readyState === 1) ntWS.send(d)
  })
  const proto = location.protocol === 'https:' ? 'wss' : 'ws'
  ntWS = new WebSocket(`${proto}://${location.host}/api/ws/nodeterm/${tNode.value.id}`)
  ntWS.onmessage = (ev: MessageEvent) => {
    ntTerm?.write(ev.data)
  }
  ntTerm.writeln('\x1b[36m寒语馨面板 · 节点终端\x1b[0m  连接中...')
}

function closeNodeTerm() {
  ntWS?.close()
  ntWS = null
  ntTerm?.dispose()
  ntTerm = null
}
</script>

<style scoped>
.caret {
  font-size: 10px;
  margin-left: 2px;
}
.term-box {
  background: var(--ui-code-bg);
}
</style>
