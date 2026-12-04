<template>
  <div class="ui-page" v-loading="!loaded">
    <!-- 运行状态条：健康结论 + 关键指标 + 监控对象切换 -->
    <section class="ui-panel">
      <div class="ui-panel__body ui-panel__body--dense">
        <div class="ui-row ui-row--between">
          <div class="ui-row">
            <UiStatusPill :label="health.text" :tone="health.tone" :pulse="loaded && health.tone === 'ok'" />
            <span class="ui-hint">
              <template v-if="remote">远程节点 · Agent 每 15 秒上报一次</template>
              <template v-else>本机（面板所在服务器）· 每 3 秒采样</template>
              <template v-if="!remote && host.uptime"> · 已运行 {{ fmtDuration(host.uptime) }}</template>
              <template v-if="remote && current.time"> · 最近上报 {{ fmtTime(current.time) }}</template>
            </span>
          </div>
          <div class="ui-row ui-row--tight">
            <UiSelect v-model="nodeSel" size="sm" style="width: 220px" aria-label="监控对象">
              <UiOption value="local" label="本机（面板所在服务器）">本机（面板所在服务器）</UiOption>
              <UiOption
                v-for="n in remoteNodes"
                :key="n.node.id"
                :value="String(n.node.id)"
                :label="`${n.node.name}${n.online ? '' : '（离线）'}`"
              >
                {{ n.node.name }}{{ n.online ? '' : '（离线）' }}
              </UiOption>
            </UiSelect>
            <UiButton size="sm" @click="bindDlg = true">绑定 APP</UiButton>
          </div>
        </div>

        <div class="ui-row ui-row--tight ui-mt-2">
          <UiStatusPill :label="`CPU ${fix(current.cpu)}%`" :tone="pctTone(current.cpu)" mono />
          <UiStatusPill :label="`内存 ${fix(current.mem_pct)}%`" :tone="pctTone(current.mem_pct)" mono />
          <UiStatusPill :label="`负载 ${current.load1 != null ? current.load1.toFixed(2) : '-'}`" :tone="loadTone" mono />
          <UiStatusPill v-if="!remote && diskMax != null" :label="`磁盘 ${diskMax}%`" :tone="pctTone(diskMax)" mono />
        </div>

        <p v-if="remote" class="ui-hint ui-mt-2">
          远程节点仅采集基础指标；磁盘与进程请用「节点管理」或终端。
        </p>
      </div>
    </section>

    <div class="ui-grid ui-grid--4">
      <UiStatCard
        label="CPU 使用率"
        :value="fix(current.cpu)"
        unit="%"
        :tone="(current.cpu || 0) > 85 ? 'danger' : 'primary'"
        :progress="Math.min(100, current.cpu || 0)"
        :loading="!loaded"
        :icon="CpuFill"
      >
        <template #sub>实时占用 · 阈值 85% 告警</template>
      </UiStatCard>

      <UiStatCard
        label="内存"
        :value="fmtBytes(current.mem_used)"
        :tone="(current.mem_pct || 0) > 85 ? 'danger' : 'primary'"
        :progress="Math.min(100, current.mem_pct || 0)"
        :loading="!loaded"
        :icon="MemoFill"
      >
        <template #sub>共 {{ fmtBytes(current.mem_total) }} · 使用率 {{ fix(current.mem_pct) }}%</template>
      </UiStatCard>

      <UiStatCard
        label="1 分钟负载"
        :value="current.load1 != null ? current.load1.toFixed(2) : '-'"
        :tone="loadTone === 'ok' ? 'primary' : loadTone"
        :loading="!loaded"
        :icon="TrendFill"
      >
        <template #sub>网络 ↓ {{ fmtBytes(current.recv) }}/s · ↑ {{ fmtBytes(current.sent) }}/s</template>
      </UiStatCard>

      <UiStatCard
        label="系统环境"
        text
        :value="[host.platform, host.platform_version].filter(Boolean).join(' ') || '-'"
        tone="neutral"
        :loading="!loaded"
        :icon="PlatformFill"
      >
        <template #sub>
          <template v-if="remote">远程节点 · {{ host.hostname || '-' }}</template>
          <template v-else>
            {{ host.hostname || '本机' }}<span v-if="host.kernel_version"> · 内核 {{ host.kernel_version }} ({{ host.kernel_arch }})</span>
          </template>
        </template>
      </UiStatCard>
    </div>

    <div class="ui-grid ui-grid--2">
      <UiPanel title="CPU / 内存走势" description="实时曲线 · 百分比" :icon="CpuFill">
        <div ref="cpuEl" style="height: 272px"></div>
      </UiPanel>
      <UiPanel title="网络流量" description="下载 / 上传 每秒速率" :icon="TrendFill">
        <div ref="netEl" style="height: 272px"></div>
      </UiPanel>
    </div>

    <div v-if="!remote" class="ui-split">
      <UiPanel title="磁盘" :description="diskDesc" :icon="DatabaseFill" flush>
        <UiTable :data="disks" empty-title="未检测到磁盘信息">
          <UiColumn prop="mount" label="挂载点" min-width="110" />
          <UiColumn label="用量" min-width="150">
            <template #default="{ row }">
              <UiProgress
                :percent="Math.min(100, Math.round(row.used_pct))"
                :tone="row.used_pct > 90 ? 'danger' : row.used_pct > 75 ? 'warn' : 'primary'"
              />
            </template>
          </UiColumn>
          <UiColumn label="已用 / 总量" width="150">
            <template #default="{ row }">
              <span class="ui-mono">{{ fmtBytes(row.used) }} / {{ fmtBytes(row.total) }}</span>
            </template>
          </UiColumn>
        </UiTable>
      </UiPanel>

      <UiPanel title="CPU 占用 Top 进程" description="按当前占用排序" :icon="CpuFill" flush>
        <UiTable :data="procs" empty-title="暂无进程数据">
          <UiColumn prop="pid" label="PID" width="90">
            <template #default="{ row }"><span class="ui-mono">{{ row.pid }}</span></template>
          </UiColumn>
          <UiColumn prop="name" label="进程" min-width="180" />
          <UiColumn label="CPU%" width="100" align="right">
            <template #default="{ row }">
              <span class="ui-mono" :class="{ 'ui-danger-text': row.cpu > 60 }">{{ row.cpu.toFixed(1) }}</span>
            </template>
          </UiColumn>
          <UiColumn label="内存%" width="100" align="right">
            <template #default="{ row }"><span class="ui-mono">{{ row.mem_pct.toFixed(1) }}</span></template>
          </UiColumn>
        </UiTable>
      </UiPanel>
    </div>

    <AppBindDialog v-model:open="bindDlg" />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch, nextTick } from 'vue'
import * as echarts from 'echarts/core'
import { LineChart, BarChart, PieChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent, DataZoomComponent, TitleComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'

echarts.use([LineChart, BarChart, PieChart, GridComponent, LegendComponent, TooltipComponent, DataZoomComponent, TitleComponent, CanvasRenderer])
import { CpuFill, MemoFill, TrendFill, PlatformFill, DatabaseFill } from '../ui/icons'
import AppBindDialog from '../components/AppBindDialog.vue'
import api from '../api'
import { fmtBytes, fmtDuration, fmtTime, chartPalette } from '../utils'

type Tone = 'ok' | 'warn' | 'danger' | 'neutral'

const current = ref<any>({})
const host = ref<any>({})
const disks = ref<any[]>([])
const procs = ref<any[]>([])
const loaded = ref(false)
const remote = ref(false)
const nodes = ref<any[]>([])
// 监控对象下拉：过滤回环节点（agent 经 127.0.0.1/::1 回连 = 面板本机自身，与「本机」重复）
const remoteNodes = computed(() =>
  nodes.value.filter((n) => n.node.ip !== '127.0.0.1' && n.node.ip !== '::1')
)
const nodeSel = ref('local')
const bindDlg = ref(false)

const cpuEl = ref<HTMLElement>()
const netEl = ref<HTMLElement>()
let cpuChart: echarts.ECharts | null = null
let netChart: echarts.ECharts | null = null
let timer: number | null = null

function fix(v?: number) { return v == null ? '-' : v.toFixed(1) }

/* ---- 健康总览：综合 CPU / 内存 / 负载 / 磁盘的阈值判定 ---- */
const diskMax = computed<number | null>(() => {
  if (!disks.value.length) return null
  return Math.round(Math.max(...disks.value.map((d) => Number(d.used_pct) || 0)))
})
const diskDesc = computed(() =>
  disks.value.length ? `挂载点用量 · 共 ${disks.value.length} 个挂载点` : '挂载点用量'
)
function pctTone(v?: number): Tone {
  const n = Number(v) || 0
  if (n > 85) return 'danger'
  if (n > 70) return 'warn'
  return 'ok'
}
const loadTone = computed<Tone>(() => {
  const l = Number(current.value.load1) || 0
  if (l > 2) return 'danger'
  if (l > 1) return 'warn'
  return 'ok'
})
const health = computed<{ tone: Tone; text: string }>(() => {
  if (!loaded.value) return { tone: 'neutral', text: '正在采集系统指标…' }
  const loadPenalty = (Number(current.value.load1) || 0) > 2 ? 90 : (Number(current.value.load1) || 0) > 1 ? 75 : 0
  const worst = Math.max(Number(current.value.cpu) || 0, Number(current.value.mem_pct) || 0, diskMax.value || 0, loadPenalty)
  if (worst > 85) return { tone: 'danger', text: '资源占用告警' }
  if (worst > 70) return { tone: 'warn', text: '资源占用偏高' }
  return { tone: 'ok', text: '系统运行正常' }
})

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

async function refresh() {
  let hist: any[] = []
  if (nodeSel.value === 'local') {
    const d: any = await api.get('/dashboard/summary')
    current.value = d.current || {}
    host.value = d.host || {}
    disks.value = d.disks || []
    procs.value = d.procs || []
    remote.value = false
    hist = (d.history || []).map((s: any) => [s.time * 1000, s])
  } else {
    const rows: any[] = (await api.get(`/nodes/${nodeSel.value}/metrics?limit=120`)) as any
    hist = rows.map((r) => [new Date(r.time).getTime(), r])
    const n: any = nodes.value.find((x) => String(x.node.id) === nodeSel.value)
    host.value = {
      hostname: n?.node.name || '远程节点',
      platform: n?.node.os || '',
      platform_version: n?.node.arch || '',
      kernel_version: ''
    }
    if (rows.length) {
      const last = rows[rows.length - 1]
      current.value = {
        cpu: last.cpu, mem_pct: last.mem_pct, mem_used: last.mem_used,
        mem_total: last.mem_total, recv: last.recv, sent: last.sent,
        load1: last.load1, time: last.time
      }
    } else {
      current.value = {}
    }
    disks.value = []
    procs.value = []
    remote.value = true
  }
  loaded.value = true
  await nextTick()
  updateCharts(hist)
}

function updateCharts(hist: any[]) {
  if (!cpuChart && cpuEl.value) cpuChart = echarts.init(cpuEl.value)
  if (!netChart && netEl.value) netChart = echarts.init(netEl.value)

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
    xAxis: {
      type: 'time' as const,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: p.muted, fontSize: 10 },
      splitLine: { show: false }
    }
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
      {
        name: 'CPU %', type: 'line', showSymbol: false, smooth: true,
        lineStyle: { width: 2.2, color: p.accent }, itemStyle: { color: p.accent },
        areaStyle: { color: grad(p.accent, 0.26) },
        data: hist.map(([t, s]) => [t, +Number(s.cpu).toFixed(1)])
      },
      {
        name: '内存 %', type: 'line', showSymbol: false, smooth: true,
        lineStyle: { width: 2.2, color: p.success }, itemStyle: { color: p.success },
        areaStyle: { color: grad(p.success, 0.22) },
        data: hist.map(([t, s]) => [t, +Number(s.mem_pct).toFixed(1)])
      }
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
      {
        name: '下载', type: 'line', showSymbol: false, smooth: true,
        lineStyle: { width: 2.2, color: p.accent }, itemStyle: { color: p.accent },
        areaStyle: { color: grad(p.accent, 0.22) },
        data: hist.map(([t, s]) => [t, s.recv])
      },
      {
        name: '上传', type: 'line', showSymbol: false, smooth: true,
        lineStyle: { width: 2.2, color: p.warning }, itemStyle: { color: p.warning },
        areaStyle: { color: grad(p.warning, 0.2) },
        data: hist.map(([t, s]) => [t, s.sent])
      }
    ]
  } as any, true)
}

async function loadNodes() {
  try {
    nodes.value = (await api.get('/nodes')) as any
  } catch {
    nodes.value = []
  }
}

function onResize() {
  cpuChart?.resize()
  netChart?.resize()
}

onMounted(() => {
  loadNodes()
  refresh()
  timer = window.setInterval(refresh, 3000)
  window.addEventListener('resize', onResize)
})

watch(nodeSel, () => refresh())

onBeforeUnmount(() => {
  if (timer) window.clearInterval(timer)
  window.removeEventListener('resize', onResize)
  cpuChart?.dispose()
  netChart?.dispose()
})
</script>
