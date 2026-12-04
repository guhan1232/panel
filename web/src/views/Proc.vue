<template>
  <div class="ui-page">
    <header class="ui-page__head">
      <div>
        <h1 class="ui-page__title">进程与服务</h1>
        <p class="ui-page__desc">实时列表与 systemd 单元控制</p>
      </div>
      <div class="ui-page__actions">
        <UiSegmented v-model:value="tab" :options="TABS" />
      </div>
    </header>

    <template v-if="tab === 'procs'">
      <UiPanel dense>
        <UiToolbar>
          <UiSegmented v-model:value="sortBy" :options="SORTS" @change="loadProcs" />
          <span class="ui-row ui-row--tight">
            <UiSwitch v-model:checked="auto" size="sm" aria-label="自动刷新" />
            <span class="ui-hint">自动刷新</span>
          </span>
          <template #end>
            <UiButton size="sm" :icon="Reload" @click="loadProcs">刷新</UiButton>
          </template>
          <template #note>共 {{ procs.length }} 个进程 · 开启自动刷新后每 5 秒采样</template>
        </UiToolbar>
      </UiPanel>

      <UiPanel flush>
        <UiTable
          :data="procs"
          :loading="pLoading"
          :max-height="620"
          empty-title="暂无进程数据"
        >
          <UiColumn prop="pid" label="PID" :width="100">
            <template #default="{ row }"><span class="ui-mono">{{ row.pid }}</span></template>
          </UiColumn>
          <UiColumn prop="name" label="进程名" :min-width="220" />
          <UiColumn label="CPU%" :width="120" align="right">
            <template #default="{ row }">
              <span class="ui-mono" :class="{ 'ui-danger-text': row.cpu > 60 }">{{ row.cpu.toFixed(1) }}</span>
            </template>
          </UiColumn>
          <UiColumn label="内存%" :width="120" align="right">
            <template #default="{ row }"><span class="ui-mono">{{ row.mem_pct.toFixed(1) }}</span></template>
          </UiColumn>
          <UiColumn label="操作" :width="130" align="right">
            <template #default="{ row }">
              <span class="ui-row ui-row--tight" style="justify-content: flex-end">
                <UiButton type="text" size="sm" @click="kill(row, false)">结束</UiButton>
                <UiButton type="danger-ghost" size="sm" @click="kill(row, true)">强杀</UiButton>
              </span>
            </template>
          </UiColumn>
        </UiTable>
      </UiPanel>
    </template>

    <template v-else>
      <UiPanel dense>
        <UiToolbar>
          <template #end>
            <UiButton size="sm" :icon="Reload" @click="loadSvcs">刷新</UiButton>
          </template>
          <template #note>共 {{ svcs.length }} 个服务单元</template>
        </UiToolbar>
      </UiPanel>

      <UiPanel flush>
        <UiTable
          :data="svcs"
          :loading="sLoading"
          :max-height="620"
          empty-title="暂无服务数据"
        >
          <UiColumn prop="unit" label="服务" :min-width="230">
            <template #default="{ row }"><span class="ui-mono">{{ row.unit }}</span></template>
          </UiColumn>
          <UiColumn prop="active" label="状态" :width="110">
            <template #default="{ row }">
              <UiStatusPill :label="row.active" :tone="svcTone(row.active)" />
            </template>
          </UiColumn>
          <UiColumn prop="sub" label="子状态" :width="110" />
          <UiColumn prop="enabled" label="自启" :width="110">
            <template #default="{ row }"><span class="ui-mono">{{ row.enabled }}</span></template>
          </UiColumn>
          <UiColumn prop="description" label="描述" :min-width="230" />
          <UiColumn label="操作" :width="210" align="right">
            <template #default="{ row }">
              <span class="ui-row ui-row--tight" style="justify-content: flex-end">
                <UiButton type="text" size="sm" :disabled="row.active === 'active'" @click="svcAction(row, 'start')">
                  启动
                </UiButton>
                <UiButton type="text" size="sm" :disabled="row.active !== 'active'" @click="svcAction(row, 'stop')">
                  停止
                </UiButton>
                <UiDropdown placement="bottomRight">
                  <UiButton type="text" size="sm">
                    更多<ArrowDown style="font-size: 10px; margin-left: 4px" />
                  </UiButton>
                  <template #overlay>
                    <UiMenu>
                      <UiMenuItem @click="svcAction(row, 'restart')">重启</UiMenuItem>
                      <UiMenuItem @click="svcAction(row, 'enable')">设为自启</UiMenuItem>
                      <UiMenuItem danger @click="svcAction(row, 'disable')">禁用自启</UiMenuItem>
                    </UiMenu>
                  </template>
                </UiDropdown>
              </span>
            </template>
          </UiColumn>
        </UiTable>
      </UiPanel>
    </template>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { toast, confirmBox } from '../ui/feedback'
import { Reload, ArrowDown } from '../ui/icons'
import api from '../api'

type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

const TABS = [
  { value: 'procs', label: '进程' },
  { value: 'services', label: 'systemd 服务' }
]
const SORTS = [
  { value: 'cpu', label: '按 CPU' },
  { value: 'mem', label: '按内存' }
]

const tab = ref('procs')
const procs = ref<any[]>([])
const pLoading = ref(false)
const sortBy = ref('cpu')
const auto = ref(true)
const svcs = ref<any[]>([])
const sLoading = ref(false)
let timer: number | null = null

/** systemd ActiveState → 状态色（未知值回落到中性，不猜语义） */
function svcTone(active: string): Tone {
  if (active === 'active') return 'ok'
  if (active === 'failed') return 'danger'
  if (active === 'activating' || active === 'deactivating' || active === 'reloading') return 'warn'
  return 'neutral'
}

async function loadProcs() {
  pLoading.value = true
  try {
    procs.value = (await api.get('/proc/list', { params: { sort: sortBy.value } })) as any
  } finally {
    pLoading.value = false
  }
}

async function loadSvcs() {
  sLoading.value = true
  try {
    svcs.value = (await api.get('/proc/services')) as any
  } finally {
    sLoading.value = false
  }
}

async function kill(row: any, force: boolean) {
  try {
    await confirmBox({
      title: '确认',
      content: `确认${force ? '强制杀死' : '结束'}进程 ${row.pid} (${row.name})？`,
      okText: force ? '强杀' : '结束',
      cancelText: '取消',
      danger: force
    })
  } catch {
    return
  }
  await api.post('/proc/kill', { pid: row.pid, force })
  toast.success('已发送信号')
  setTimeout(loadProcs, 500)
}

async function svcAction(row: any, action: string) {
  try {
    await confirmBox({
      title: '确认',
      content: `确认对服务 ${row.unit} 执行 ${action}？`,
      okText: '执行',
      cancelText: '取消',
      danger: action === 'stop' || action === 'disable' || action === 'restart'
    })
  } catch {
    return
  }
  await api.post('/proc/service', { name: row.unit, action })
  toast.success('已执行')
  setTimeout(loadSvcs, 800)
}

watch(tab, (t) => {
  if (t === 'services' && !svcs.value.length) loadSvcs()
})

onMounted(() => {
  loadProcs()
  timer = window.setInterval(() => {
    if (auto.value && tab.value === 'procs') loadProcs()
  }, 5000)
})

onBeforeUnmount(() => {
  if (timer) window.clearInterval(timer)
})
</script>
