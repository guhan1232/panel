<template>
  <div class="ui-page">
    <!-- 运行概览：任务规模 / 启用状态 / 上次执行结果 -->
    <div class="ui-grid ui-grid--4">
      <UiStatCard dense label="任务总数" :value="tasks.length" :icon="Timer" :loading="loading">
        <template #sub>内置调度引擎 · 不写入系统 crontab</template>
      </UiStatCard>
      <UiStatCard dense label="启用中" :value="enabledCount" tone="ok" :icon="CircleCheckFilled" :loading="loading">
        <template #sub>按 cron 表达式自动触发</template>
      </UiStatCard>
      <UiStatCard dense label="已停用" :value="disabledCount" tone="neutral" :icon="PauseCircleOutlined" :loading="loading">
        <template #sub>调度器跳过，可随时恢复</template>
      </UiStatCard>
      <UiStatCard
        dense
        label="上次异常"
        :value="abnormalCount"
        :tone="abnormalCount ? 'danger' : 'neutral'"
        :icon="WarningFilled"
        :loading="loading"
      >
        <template #sub>上次执行失败或超时的任务</template>
      </UiStatCard>
    </div>

    <UiPanel title="任务列表" description="任务定义持久化于面板数据库，重启后自动恢复调度" :icon="Timer" flush>
      <template #actions>
        <UiStatusPill :label="listSummary" tone="neutral" :dot="false" mono />
        <UiInput v-model="keyword" size="sm" clearable placeholder="搜索名称 / 周期 / 类型" style="width: 220px">
          <template #prefix><Search /></template>
        </UiInput>
        <UiButton size="sm" :icon="Reload" @click="load">刷新</UiButton>
        <UiButton size="sm" type="primary" :icon="PlusOutlined" @click="openCreate">新建任务</UiButton>
      </template>

      <UiTable v-loading="loading" :data="filtered">
        <template #empty>
          <UiEmpty
            compact
            title="还没有计划任务"
            description="新建一条任务，按 cron 表达式或预设周期自动执行；支持 Shell、备份、日志切割等类型。"
          >
            <template #action>
              <UiButton type="primary" size="sm" @click="openCreate">新建任务</UiButton>
            </template>
          </UiEmpty>
        </template>

        <UiColumn prop="id" label="ID" width="64">
          <template #default="{ row }"><span class="ui-mono">{{ row.id }}</span></template>
        </UiColumn>
        <UiColumn prop="name" label="任务名称" min-width="160">
          <template #default="{ row }"><b>{{ row.name }}</b></template>
        </UiColumn>
        <UiColumn label="类型" width="120">
          <template #default="{ row }"><UiChip>{{ typeLabel(row.type) }}</UiChip></template>
        </UiColumn>
        <UiColumn prop="spec" label="执行周期" width="150">
          <template #default="{ row }"><span class="ui-mono">{{ row.spec }}</span></template>
        </UiColumn>
        <UiColumn label="下次执行" width="180">
          <template #default="{ row }">
            <span class="ui-mono">{{ row.enabled ? fmtTime(row.next_run) : '-' }}</span>
          </template>
        </UiColumn>
        <UiColumn label="上次状态" width="110">
          <template #default="{ row }">
            <UiStatusPill
              v-if="row.last_status"
              :label="row.last_status"
              :pulse="row.last_status === 'running'"
            />
            <span v-else class="ui-muted">—</span>
          </template>
        </UiColumn>
        <UiColumn label="启用" width="72">
          <template #default="{ row }">
            <UiSwitch
              size="sm"
              :checked="!!row.enabled"
              :aria-label="`启用任务 ${row.name}`"
              @change="toggle(row)"
            />
          </template>
        </UiColumn>
        <UiColumn label="操作" width="230" align="right">
          <template #default="{ row }">
            <div class="ui-row ui-row--end ui-row--tight">
              <UiButton type="text" size="sm" :icon="PlayCircleOutlined" @click="runNow(row)">执行</UiButton>
              <UiButton type="text" size="sm" :icon="HistoryOutlined" @click="openLogs(row)">日志</UiButton>
              <UiButton type="text" size="sm" :icon="Edit" @click="openEdit(row)">编辑</UiButton>
              <UiButton type="danger-ghost" size="sm" :icon="Delete" @click="del(row)">删除</UiButton>
            </div>
          </template>
        </UiColumn>
      </UiTable>
    </UiPanel>

    <!-- 新建 / 编辑 -->
    <UiDrawer v-model:open="dlg" :title="form.id ? '编辑任务' : '新建任务'" :width="680">
      <UiAlert tone="neutral">
        周期支持 5 段 cron、带秒 6 段与 @daily 等描述符；同一任务默认防重叠执行。
      </UiAlert>

      <UiForm @submit.prevent>
        <UiPanel title="基本信息" :icon="Document" dense>
          <UiFormItem label="任务名称" required :error="errors.name">
            <UiInput v-model="form.name" placeholder="如：每日备份数据库" />
          </UiFormItem>
          <UiFormItem label="任务类型">
            <UiSelect v-model="form.type" :options="typeOptions" />
          </UiFormItem>
          <UiFormItem
            label="执行周期"
            required
            :error="errors.spec"
            help="分 时 日 月 周，如 */5 * * * *；支持 @daily 等描述符"
          >
            <UiInput v-model="form.spec" placeholder="*/5 * * * *" />
            <div class="ui-row ui-row--tight">
              <button
                v-for="p in presets"
                :key="p.v"
                type="button"
                class="ui-chip"
                :class="{ 'ui-chip--primary': form.spec === p.v }"
                style="cursor: pointer"
                @click="form.spec = p.v"
              >
                {{ p.k }}
              </button>
            </div>
          </UiFormItem>
        </UiPanel>

        <UiPanel title="任务配置" :icon="Monitor" dense>
          <template v-if="form.type === 'shell'">
            <UiFormItem label="执行位置" help="远程执行经 Agent 通道下发；离线节点任务会执行失败。">
              <UiSelect v-model="form.node_id">
                <UiOption :value="0" label="本机（面板所在服务器）" />
                <UiOption
                  v-if="form.node_id && !nodes.some(nd => nd.id === form.node_id)"
                  :value="form.node_id"
                  :label="`原节点 #${form.node_id}（待验证或已失效）`"
                  disabled
                />
                <UiOption
                  v-for="nd in nodes"
                  :key="nd.id"
                  :value="nd.id"
                  :label="`${nd.name}（远程${nd.online ? '' : '，离线'}）`"
                />
              </UiSelect>
            </UiFormItem>
            <UiAlert v-if="nodeIssue" tone="warn">
              {{ nodeIssue }} 请刷新节点或明确选择执行位置，不会自动改为本机。
              <template #action>
                <UiButton type="text" size="sm" :icon="Reload" @click="loadNodes">刷新节点</UiButton>
              </template>
            </UiAlert>
            <UiFormItem label="脚本内容" required :error="errors.command">
              <UiTextarea
                v-model="form.command"
                :rows="8"
                placeholder="bash 命令，如：&#10;tar -czf /tmp/backup.tar.gz /data"
              />
            </UiFormItem>
          </template>

          <template v-else-if="form.type === 'backup_dir'">
            <UiFormItem label="备份目录" required :error="errors.source">
              <UiInput v-model="form.source" placeholder="/data/www" />
            </UiFormItem>
            <UiFormItem label="保留份数" :error="errors.keep" help="超出自动清理，0=永久保留">
              <UiInputNumber v-model="form.keep" :min="0" />
            </UiFormItem>
          </template>

          <template v-else-if="form.type === 'visit_url'">
            <UiFormItem label="访问 URL" required :error="errors.url" help="非 2xx/3xx 视为失败">
              <UiInput v-model="form.url" placeholder="https://example.com/health" />
            </UiFormItem>
          </template>

          <template v-else-if="form.type === 'backup_db'">
            <UiFormItem label="数据库类型">
              <UiRadioGroup v-model:value="form.db_engine" button :options="dbEngineOptions" />
            </UiFormItem>
            <UiFormItem label="数据库名" required :error="errors.db_name">
              <UiInput v-model="form.db_name" placeholder="mydb" />
            </UiFormItem>
            <UiFormItem label="保留份数" :error="errors.keep" help="连接凭据使用「数据库」页面保存的配置">
              <UiInputNumber v-model="form.keep" :min="0" />
            </UiFormItem>
          </template>

          <template v-else-if="form.type === 'log_rotate'">
            <UiFormItem label="日志匹配" required :error="errors.pattern" help="路径中不含空格">
              <UiInput v-model="form.pattern" placeholder="/var/log/nginx/*.log" />
            </UiFormItem>
            <UiFormItem label="切割阈值(MB)" :error="errors.size_mb">
              <UiInputNumber v-model="form.size_mb" :min="1" />
            </UiFormItem>
            <UiFormItem label="保留天数" :error="errors.keep_days">
              <UiInputNumber v-model="form.keep_days" :min="1" />
            </UiFormItem>
          </template>

          <template v-else-if="form.type === 'docker_prune'">
            <UiFormItem label="清理范围">
              <UiSelect v-model="form.prune_mode" :options="pruneModeOptions" />
            </UiFormItem>
            <UiFormItem
              label="保留窗口(分钟)"
              :error="errors.keep_minutes"
              help="仅清理创建超过该时长的资源，默认 1440（1 天）"
            >
              <UiInputNumber v-model="form.keep_minutes" :min="1" />
            </UiFormItem>
          </template>

          <UiAlert v-if="form.type === 'sys_update'" tone="warn" title="请在低峰期执行">
            将执行 apt-get upgrade / dnf upgrade 全量系统更新。
          </UiAlert>

          <p v-if="form.type === 'sys_update'" class="ui-hint">
            系统更新无需额外参数，保存后按周期自动执行。
          </p>
        </UiPanel>

        <UiPanel title="执行策略" :icon="Setting" dense>
          <UiFormItem label="超时(秒)" :error="errors.timeout_sec" help="0 = 不限制">
            <UiInputNumber v-model="form.timeout_sec" :min="0" :step="60" />
          </UiFormItem>
          <UiFormItem label="允许并发" help="关闭时上一次未结束则跳过本次">
            <UiSwitch v-model:checked="form.concurrent" />
          </UiFormItem>
          <UiFormItem label="失败告警" :error="errors.notify_fail" help="连续失败 N 次后告警，0=不告警">
            <UiInputNumber v-model="form.notify_fail" :min="0" />
          </UiFormItem>
        </UiPanel>
      </UiForm>

      <template #footer>
        <UiButton @click="dlg = false">取消</UiButton>
        <UiButton type="primary" :loading="saving" :disabled="!!nodeIssue" @click="save">保存</UiButton>
      </template>
    </UiDrawer>

    <!-- 执行日志 -->
    <UiDrawer v-model:open="logsDlg" wide :title="`执行日志 - ${logsTask?.name || ''}`">
      <UiAlert tone="neutral">
        每次执行记录状态、耗时、退出码与输出；历史保留 90 天后自动清理。
      </UiAlert>

      <div class="ui-row ui-row--between">
        <div class="ui-row">
          <UiButton type="danger-ghost" size="sm" :icon="StopOutlined" @click="stopRun">终止运行中实例</UiButton>
        </div>
        <UiButton size="sm" :icon="Reload" @click="loadLogs">刷新</UiButton>
      </div>

      <UiTable v-loading="logsLoading" :data="logItems" empty-title="暂无执行记录">
        <UiColumn label="状态" width="100">
          <template #default="{ row }"><UiStatusPill :label="row.status" /></template>
        </UiColumn>
        <UiColumn prop="trigger" label="触发" width="90" />
        <UiColumn label="开始时间" width="180">
          <template #default="{ row }"><span class="ui-mono">{{ fmtTime(row.start_at) }}</span></template>
        </UiColumn>
        <UiColumn label="耗时" width="100" align="right">
          <template #default="{ row }"><span class="ui-mono">{{ fmtCost(row.cost_ms) }}</span></template>
        </UiColumn>
        <UiColumn label="退出码" width="90" align="right">
          <template #default="{ row }"><span class="ui-mono">{{ row.exit_code }}</span></template>
        </UiColumn>
        <UiColumn label="操作" width="90" align="right">
          <template #default="{ row }">
            <UiButton size="sm" @click="viewLog(row)">输出</UiButton>
          </template>
        </UiColumn>
      </UiTable>

      <UiPagination
        v-if="logTotal > logSize"
        v-model:current="logPage"
        v-model:page-size="logSize"
        :total="logTotal"
        :page-size-options="[10, 20, 50]"
        @change="loadLogs"
      />
    </UiDrawer>

    <UiModal
      v-model:open="outDlg"
      title="任务输出"
      :width="680"
      :show-cancel="false"
      ok-text="关闭"
      @ok="outDlg = false"
    >
      <UiCodeBlock :content="outContent" label="task output" />
    </UiModal>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { confirmBox, toast } from '../ui/feedback'
import {
  Timer, CircleCheckFilled, PauseCircleOutlined, WarningFilled, Document, Monitor, Setting,
  Reload, PlusOutlined, PlayCircleOutlined, HistoryOutlined, Edit, Delete, StopOutlined, Search
} from '../ui/icons'
import api from '../api'
import { fmtCost, fmtTime } from '../utils'

const typeMap: Record<string, string> = {
  shell: 'Shell 脚本', backup_dir: '目录备份', visit_url: '访问 URL',
  backup_db: '数据库备份', log_rotate: '日志切割', sys_update: '系统更新', docker_prune: 'Docker 清理'
}
const typeLabel = (t: string) => typeMap[t] || t
const typeOptions = Object.entries(typeMap).map(([value, label]) => ({ value, label }))
const dbEngineOptions = [
  { value: 'mysql', label: 'MySQL' },
  { value: 'pg', label: 'PostgreSQL' }
]
const pruneModeOptions = [
  { value: 'images', label: '仅未使用镜像（安全）' },
  { value: 'all', label: '深度清理（镜像+已停容器+网络+卷）' }
]

const presets = [
  { k: '每分钟', v: '* * * * *' },
  { k: '每5分钟', v: '*/5 * * * *' },
  { k: '每小时', v: '0 * * * *' },
  { k: '每天 03:00', v: '0 3 * * *' },
  { k: '每周日 03:00', v: '0 3 * * 0' },
  { k: '每月1日 03:00', v: '0 3 1 * *' }
]

const tasks = ref<any[]>([])
const loading = ref(false)
const dlg = ref(false)
const saving = ref(false)
const keyword = ref('')

const enabledCount = computed(() => tasks.value.filter((t: any) => t.enabled).length)
const disabledCount = computed(() => tasks.value.length - enabledCount.value)
const abnormalCount = computed(
  () => tasks.value.filter((t: any) => t.last_status === 'failed' || t.last_status === 'timeout').length
)
const filtered = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  if (!q) return tasks.value
  return tasks.value.filter((t: any) =>
    [t.name, t.spec, typeLabel(t.type)].some((v: any) => String(v ?? '').toLowerCase().includes(q))
  )
})
const listSummary = computed(() =>
  keyword.value.trim()
    ? `${filtered.value.length} / ${tasks.value.length} 条`
    : `${tasks.value.length} 条 · ${enabledCount.value} 启用`
)

/* ---------- 表单 ---------- */
interface TaskForm {
  id: number
  name: string
  type: string
  spec: string
  command: string
  source: string
  keep: number | null
  url: string
  db_engine: string
  db_name: string
  pattern: string
  size_mb: number | null
  keep_days: number | null
  prune_mode: string
  keep_minutes: number | null
  timeout_sec: number | null
  concurrent: boolean
  notify_fail: number | null
  node_id: number
}

const emptyForm = (): TaskForm => ({
  id: 0, name: '', type: 'shell', spec: '*/5 * * * *', command: '', source: '', keep: 1, url: '',
  db_engine: 'mysql', db_name: '', pattern: '', size_mb: 50, keep_days: 30, prune_mode: 'images',
  keep_minutes: 1440, timeout_sec: 0, concurrent: false, notify_fail: 0, node_id: 0
})
const form = reactive<TaskForm>(emptyForm())
const errors = reactive<Record<string, string>>({})

const nodes = ref<any[]>([])
const nodesLoaded = ref(false)
const nodesLoading = ref(false)
const nodeIssue = computed(() => {
  if (!form.node_id) return ''
  if (nodesLoading.value) return '正在验证原执行节点。'
  if (!nodesLoaded.value) return '节点列表读取失败，无法确认原执行节点。'
  if (!nodes.value.some(nd => nd.id === form.node_id)) return `原执行节点 #${form.node_id} 已失效。`
  return ''
})

async function loadNodes() {
  if (nodesLoading.value) return
  nodesLoading.value = true
  try {
    const list: any[] = (await api.get('/nodes')) as any
    nodes.value = list.map((x: any) => ({ id: x.node.id, name: x.node.name, online: x.online }))
    nodesLoaded.value = true
  } catch {
    nodes.value = []
    nodesLoaded.value = false
  } finally {
    nodesLoading.value = false
  }
}

async function load() {
  loading.value = true
  try {
    tasks.value = (await api.get('/tasks')) as any
  } finally {
    loading.value = false
  }
}

function clearErrors() {
  for (const k of Object.keys(errors)) delete errors[k]
}

/** 表单自校验：必填文本 + 数值不能为空（空值会以 null 提交给后端） */
function validate(): boolean {
  clearErrors()
  if (!form.name.trim()) errors.name = '请填写任务名称'
  if (!form.spec.trim()) errors.spec = '请填写执行周期'
  if (form.type === 'shell' && !form.command.trim()) errors.command = '请填写脚本内容'
  if (form.type === 'backup_dir') {
    if (!form.source.trim()) errors.source = '请填写备份目录'
    if (form.keep == null) errors.keep = '请填写保留份数'
  }
  if (form.type === 'visit_url' && !form.url.trim()) errors.url = '请填写访问 URL'
  if (form.type === 'backup_db') {
    if (!form.db_name.trim()) errors.db_name = '请填写数据库名'
    if (form.keep == null) errors.keep = '请填写保留份数'
  }
  if (form.type === 'log_rotate') {
    if (!form.pattern.trim()) errors.pattern = '请填写日志匹配'
    if (form.size_mb == null) errors.size_mb = '请填写切割阈值'
    if (form.keep_days == null) errors.keep_days = '请填写保留天数'
  }
  if (form.type === 'docker_prune' && form.keep_minutes == null) errors.keep_minutes = '请填写保留窗口'
  if (form.timeout_sec == null) errors.timeout_sec = '请填写超时时间'
  if (form.notify_fail == null) errors.notify_fail = '请填写失败告警次数'
  if (Object.keys(errors).length) {
    toast.warning('请先补全标红的必填项')
    return false
  }
  return true
}

function openCreate() {
  Object.assign(form, emptyForm())
  clearErrors()
  dlg.value = true
}

function openEdit(row: any) {
  loadNodes()
  Object.assign(form, emptyForm(), {
    id: row.id, name: row.name, type: row.type, spec: row.spec, command: row.command, node_id: row.node_id ?? 0,
    timeout_sec: row.timeout_sec, concurrent: row.concurrent, notify_fail: row.notify_fail
  })
  try {
    const p = row.params ? JSON.parse(row.params) : {}
    form.source = p.source || ''
    form.keep = p.keep ?? 1
    form.url = p.url || ''
    form.db_engine = p.engine || 'mysql'
    form.db_name = p.database || ''
    form.pattern = p.pattern || ''
    form.size_mb = p.size_mb || 50
    form.keep_days = p.keep_days || 30
    form.prune_mode = p.mode || 'images'
    form.keep_minutes = p.keep_minutes || 1440
  } catch {
    /* ignore */
  }
  clearErrors()
  dlg.value = true
}

function payload() {
  const base: any = { name: form.name, type: form.type, spec: form.spec, timeout_sec: form.timeout_sec, concurrent: form.concurrent, notify_fail: form.notify_fail, node_id: form.node_id }
  if (form.type === 'shell') base.command = form.command
  else if (form.type === 'backup_dir') base.params = JSON.stringify({ source: form.source, keep: form.keep })
  else if (form.type === 'visit_url') base.params = JSON.stringify({ url: form.url })
  else if (form.type === 'backup_db') base.params = JSON.stringify({ engine: form.db_engine, database: form.db_name, keep: form.keep })
  else if (form.type === 'log_rotate') base.params = JSON.stringify({ pattern: form.pattern, size_mb: form.size_mb, keep_days: form.keep_days })
  else if (form.type === 'docker_prune') base.params = JSON.stringify({ mode: form.prune_mode || 'images', keep_minutes: form.keep_minutes || 1440 })
  return base
}

async function save() {
  if (saving.value) return
  if (nodeIssue.value) { toast.warning(nodeIssue.value); return }
  if (!validate()) return
  saving.value = true
  try {
    if (form.id) await api.put(`/tasks/${form.id}`, payload())
    else await api.post('/tasks', payload())
    dlg.value = false
    toast.success('已保存')
    load()
  } finally {
    saving.value = false
  }
}

async function toggle(row: any) {
  await api.post(`/tasks/${row.id}/toggle`)
  load()
}

async function runNow(row: any) {
  await api.post(`/tasks/${row.id}/run`)
  toast.success('已触发执行')
  setTimeout(load, 800)
}

async function del(row: any) {
  try {
    await confirmBox({
      title: '删除任务',
      content: `确认删除任务「${row.name}」？执行历史将一并删除`,
      okText: '删除',
      cancelText: '取消',
      danger: true
    })
  } catch {
    return
  }
  await api.delete(`/tasks/${row.id}`)
  load()
}

/* ---------- 执行日志 ---------- */
const logsDlg = ref(false)
const logsTask = ref<any>(null)
const logItems = ref<any[]>([])
const logsLoading = ref(false)
const logPage = ref(1)
const logSize = ref(10)
const logTotal = ref(0)
const outDlg = ref(false)
const outContent = ref('')

function openLogs(row: any) {
  logsTask.value = row
  logsDlg.value = true
  logPage.value = 1
  loadLogs()
}

async function loadLogs() {
  if (!logsTask.value) return
  logsLoading.value = true
  try {
    const d: any = await api.get(`/tasks/${logsTask.value.id}/logs`, { params: { page: logPage.value, size: logSize.value } })
    logItems.value = d.items
    logTotal.value = d.total
  } finally {
    logsLoading.value = false
  }
}

async function viewLog(row: any) {
  const d: any = await api.get(`/task-logs/${row.id}`)
  outContent.value = d.output || '（无输出）'
  outDlg.value = true
}

async function stopRun() {
  if (!logsTask.value) return
  await api.delete(`/tasks/${logsTask.value.id}/running`)
  toast.success('已发送终止信号')
  setTimeout(loadLogs, 800)
}

onMounted(loadNodes)
onMounted(load)
</script>
