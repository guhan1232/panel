<template>
  <div class="ui-page">
    <!-- 规则规模与最近触发 -->
    <div class="ui-grid ui-grid--4">
      <UiStatCard dense label="告警规则" :value="rules.length" :icon="Bell" :loading="loading">
        <template #sub>阈值规则每 30 秒评估一次</template>
      </UiStatCard>
      <UiStatCard dense label="启用中" :value="enabledCount" tone="ok" :icon="CircleCheckFilled" :loading="loading">
        <template #sub>触发后按冷却时间去重</template>
      </UiStatCard>
      <UiStatCard dense label="已停用" :value="disabledCount" tone="neutral" :icon="PauseCircleOutlined" :loading="loading">
        <template #sub>不再参与评估</template>
      </UiStatCard>
      <UiStatCard dense text label="最近触发" :value="lastFired" :icon="WarningFilled" :loading="loading">
        <template #sub>经「通知与存储」中配置的渠道推送</template>
      </UiStatCard>
    </div>

    <UiPanel title="告警规则" description="阈值规则每 30 秒评估一次，触发后按冷却时间去重" :icon="Bell" flush>
      <template #actions>
        <UiStatusPill :label="listSummary" tone="neutral" :dot="false" mono />
        <UiInput v-model="keyword" size="sm" clearable placeholder="搜索规则 / 指标" style="width: 220px">
          <template #prefix><Search /></template>
        </UiInput>
        <UiButton size="sm" :icon="Reload" @click="load">刷新</UiButton>
        <UiButton size="sm" type="primary" :icon="PlusOutlined" @click="openCreate">新建告警规则</UiButton>
      </template>

      <UiTable v-loading="loading" :data="filtered">
        <template #empty>
          <UiEmpty
            compact
            title="还没有告警规则"
            description="设置 CPU、内存、磁盘或负载阈值，异常时通过通知渠道推送。"
          >
            <template #action>
              <UiButton type="primary" size="sm" @click="openCreate">新建告警规则</UiButton>
            </template>
          </UiEmpty>
        </template>

        <UiColumn prop="name" label="规则" min-width="160">
          <template #default="{ row }"><b>{{ row.name }}</b></template>
        </UiColumn>
        <UiColumn label="条件" min-width="240">
          <template #default="{ row }">
            {{ metricLabel(row.metric) }} {{ row.op }} {{ row.threshold }}，持续 {{ row.duration_min }} 分钟
          </template>
        </UiColumn>
        <UiColumn label="冷却" width="90" align="right">
          <template #default="{ row }"><span class="ui-mono">{{ row.cooldown_min }} 分</span></template>
        </UiColumn>
        <UiColumn label="最近触发" width="180">
          <template #default="{ row }"><span class="ui-mono">{{ fmtTime(row.last_fired_at) }}</span></template>
        </UiColumn>
        <UiColumn label="启用" width="72">
          <template #default="{ row }">
            <UiSwitch
              size="sm"
              :checked="!!row.enabled"
              :aria-label="`启用规则 ${row.name}`"
              @change="toggle(row)"
            />
          </template>
        </UiColumn>
        <UiColumn label="操作" width="150" align="right">
          <template #default="{ row }">
            <div class="ui-row ui-row--end ui-row--tight">
              <UiButton type="text" size="sm" :icon="Edit" @click="openEdit(row)">编辑</UiButton>
              <UiButton type="danger-ghost" size="sm" :icon="Delete" @click="del(row)">删除</UiButton>
            </div>
          </template>
        </UiColumn>
      </UiTable>
    </UiPanel>

    <UiPanel title="触发历史" description="最近告警事件，按时间倒序" :icon="HistoryOutlined" flush>
      <template #actions>
        <UiStatusPill :label="`共 ${eTotal} 条`" tone="neutral" :dot="false" mono />
      </template>

      <UiTable v-loading="eLoading" :data="events" empty-title="暂无触发记录">
        <UiColumn prop="rule_name" label="规则" min-width="150" />
        <UiColumn label="指标" width="150">
          <template #default="{ row }">{{ metricLabel(row.metric) }}</template>
        </UiColumn>
        <UiColumn prop="value" label="当时值" width="110" align="right">
          <template #default="{ row }"><span class="ui-mono">{{ row.value }}</span></template>
        </UiColumn>
        <UiColumn prop="message" label="详情" min-width="320" />
        <UiColumn label="时间" width="180">
          <template #default="{ row }"><span class="ui-mono">{{ fmtTime(row.created_at) }}</span></template>
        </UiColumn>
      </UiTable>

      <template #footer>
        <UiPagination
          v-if="eTotal > eSize"
          v-model:current="ePage"
          v-model:page-size="eSize"
          :total="eTotal"
          :page-size-options="[10, 20, 50]"
          @change="loadEvents"
        />
      </template>
    </UiPanel>

    <!-- 新建 / 编辑规则 -->
    <UiDrawer v-model:open="dlg" :title="form.id ? '编辑规则' : '新建规则'" :width="680">
      <UiForm @submit.prevent>
        <UiPanel title="基本信息" :icon="Document" dense>
          <UiFormItem label="规则名称" required :error="errors.name">
            <UiInput v-model="form.name" placeholder="如 CPU 过载" />
          </UiFormItem>
          <UiFormItem label="监控对象" help="远程节点取最新上报指标判定；磁盘指标暂不支持远程节点。">
            <UiSelect v-model="form.node_id">
              <UiOption :value="0" label="本机（面板所在服务器）" />
              <UiOption v-for="nd in nodes" :key="nd.id" :value="nd.id" :label="`${nd.name}（远程）`" />
            </UiSelect>
          </UiFormItem>
          <UiFormItem label="监控指标">
            <UiSelect v-model="form.metric" :options="metricOptions" />
          </UiFormItem>
          <UiFormItem
            label="启用"
            :help="form.id ? '关闭后规则不再参与评估。' : '新建规则默认停用，保存后可在列表中直接开启。'"
          >
            <UiSwitch v-model:checked="form.enabled" />
          </UiFormItem>
        </UiPanel>

        <UiPanel title="触发与冷却" :icon="Timer" dense>
          <UiFormItem label="触发条件" required :error="errors.threshold">
            <div class="ui-row">
              <UiSelect v-model="form.op" :options="opOptions" style="width: 120px" />
              <UiInputNumber v-model="form.threshold" :precision="1" :step="5" style="width: 180px" />
            </div>
          </UiFormItem>
          <UiFormItem label="持续(分钟)" :error="errors.duration_min" help="0 = 立即触发">
            <UiInputNumber v-model="form.duration_min" :min="0" />
          </UiFormItem>
          <UiFormItem label="冷却(分钟)" :error="errors.cooldown_min" help="触发后冷却，最小 5 分钟">
            <UiInputNumber v-model="form.cooldown_min" :min="5" :step="5" />
          </UiFormItem>
        </UiPanel>
      </UiForm>

      <template #footer>
        <UiButton @click="dlg = false">取消</UiButton>
        <UiButton type="primary" :loading="saving" @click="save">保存</UiButton>
      </template>
    </UiDrawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { confirmBox, toast } from '../ui/feedback'
import {
  Bell, CircleCheckFilled, PauseCircleOutlined, WarningFilled, Document, Timer,
  Reload, PlusOutlined, HistoryOutlined, Edit, Delete, Search
} from '../ui/icons'
import api from '../api'
import { fmtTime } from '../utils'

const metricMap: Record<string, string> = { cpu: 'CPU 使用率(%)', mem: '内存使用率(%)', disk: '磁盘使用率(%)', load1: '1分钟负载' }
const metricLabel = (k: string) => metricMap[k] || k
const metricOptions = Object.entries(metricMap).map(([value, label]) => ({ value, label }))
const opOptions = [
  { value: '>', label: '大于 >' },
  { value: '<', label: '小于 <' }
]

const rules = ref<any[]>([])
const nodes = ref<any[]>([])
const events = ref<any[]>([])
const loading = ref(false)
const eLoading = ref(false)
const ePage = ref(1)
const eSize = ref(10)
const eTotal = ref(0)
const dlg = ref(false)
const saving = ref(false)
const keyword = ref('')

const enabledCount = computed(() => rules.value.filter((r: any) => r.enabled).length)
const disabledCount = computed(() => rules.value.length - enabledCount.value)
const lastFired = computed(() => {
  let latest = ''
  for (const r of rules.value) if (r.last_fired_at && String(r.last_fired_at) > latest) latest = String(r.last_fired_at)
  return fmtTime(latest || null)
})
const filtered = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  if (!q) return rules.value
  return rules.value.filter((r: any) =>
    [r.name, metricLabel(r.metric)].some((v: any) => String(v ?? '').toLowerCase().includes(q))
  )
})
const listSummary = computed(() =>
  keyword.value.trim()
    ? `${filtered.value.length} / ${rules.value.length} 条`
    : `${rules.value.length} 条 · ${enabledCount.value} 启用`
)

/* ---------- 表单 ---------- */
interface RuleForm {
  id: number
  name: string
  metric: string
  op: string
  threshold: number | null
  duration_min: number | null
  cooldown_min: number | null
  node_id: number
  enabled: boolean
}

const emptyForm = (): RuleForm => ({
  id: 0, name: '', metric: 'cpu', op: '>', threshold: 90, duration_min: 3, cooldown_min: 30, node_id: 0, enabled: false
})
const form = reactive<RuleForm>(emptyForm())
const errors = reactive<Record<string, string>>({})

function clearErrors() {
  for (const k of Object.keys(errors)) delete errors[k]
}

function validate(): boolean {
  clearErrors()
  if (!form.name.trim()) errors.name = '请填写规则名称'
  if (form.threshold == null) errors.threshold = '请填写阈值'
  if (form.duration_min == null) errors.duration_min = '请填写持续时间'
  if (form.cooldown_min == null) errors.cooldown_min = '请填写冷却时间'
  if (Object.keys(errors).length) {
    toast.warning('请先补全标红的必填项')
    return false
  }
  return true
}

async function loadNodes() {
  try {
    const list: any[] = (await api.get('/nodes')) as any
    // 过滤回环节点（agent 经 127.0.0.1/::1 回连 = 面板本机自身，与「本机」选项重复）
    nodes.value = list
      .filter((x: any) => x.node.ip !== '127.0.0.1' && x.node.ip !== '::1')
      .map((x: any) => ({ id: x.node.id, name: x.node.name }))
  } catch {
    nodes.value = []
  }
}

async function load() {
  loading.value = true
  try {
    rules.value = (await api.get('/alerts/rules')) as any
  } finally {
    loading.value = false
  }
  loadNodes()
  loadEvents()
}

async function loadEvents() {
  eLoading.value = true
  try {
    const d: any = await api.get('/alerts/events', { params: { page: ePage.value, size: eSize.value } })
    events.value = d.items
    eTotal.value = d.total
  } finally {
    eLoading.value = false
  }
}

function openCreate() {
  Object.assign(form, emptyForm())
  clearErrors()
  dlg.value = true
}

function openEdit(row: any) {
  // 只取表单字段：其余列（last_fired_at / created_at 等）不应回写到请求体
  Object.assign(form, emptyForm(), {
    id: row.id, name: row.name, metric: row.metric, op: row.op, threshold: row.threshold,
    duration_min: row.duration_min, cooldown_min: row.cooldown_min,
    node_id: row.node_id ?? 0, enabled: !!row.enabled
  })
  clearErrors()
  dlg.value = true
}

async function save() {
  if (saving.value) return
  if (!validate()) return
  saving.value = true
  try {
    if (form.id) await api.put(`/alerts/rules/${form.id}`, { ...form })
    else await api.post('/alerts/rules', { ...form })
    dlg.value = false
    toast.success('已保存')
    load()
  } finally {
    saving.value = false
  }
}

async function toggle(row: any) {
  await api.post(`/alerts/rules/${row.id}/toggle`)
  load()
}

async function del(row: any) {
  try {
    await confirmBox({
      title: '删除',
      content: `确认删除规则「${row.name}」？`,
      okText: '删除',
      cancelText: '取消',
      danger: true
    })
  } catch {
    return
  }
  await api.delete(`/alerts/rules/${row.id}`)
  load()
}

onMounted(load)
</script>
