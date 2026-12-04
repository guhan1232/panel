<template>
  <div class="ui-page">
    <!-- 概览统计 -->
    <div class="ui-grid ui-grid--4">
      <UiStatCard
        label="组件总数"
        :value="scan ? scan.component_count : '-'"
        tone="primary"
        :loading="!loaded"
        :icon="BoxFill"
      >
        <template #sub>系统包 / Docker / 应用 / 运行时</template>
      </UiStatCard>
      <UiStatCard
        label="高危发现"
        :value="scan ? scan.high_count : '-'"
        :tone="scan && scan.high_count > 0 ? 'danger' : 'ok'"
        :loading="!loaded"
        :icon="WarningFilled"
      >
        <template #sub>含 Critical（CVSS ≥ 7）</template>
      </UiStatCard>
      <UiStatCard
        label="中危发现"
        :value="scan ? scan.med_count : '-'"
        tone="warn"
        :loading="!loaded"
        :icon="Warning"
      >
        <template #sub>CVSS 4 - 6.9 或中等影响</template>
      </UiStatCard>
      <UiStatCard
        label="低危发现"
        :value="scan ? scan.low_count : '-'"
        tone="neutral"
        :loading="!loaded"
        :icon="Shield"
      >
        <template #sub>影响有限，建议例行升级</template>
      </UiStatCard>
    </div>

    <!-- 扫描控制 -->
    <UiPanel
      title="漏洞扫描"
      description="自动盘点本机组件，联网匹配 OSV CVE 数据库，AI 补全深度风险分析"
      :icon="Search"
      dense
    >
      <template #actions>
        <UiStatusPill v-if="scanning" label="扫描中" tone="info" pulse />
        <UiButton
          v-if="auth.role !== 'viewer'"
          type="primary"
          size="sm"
          :loading="scanning"
          @click="runScan"
        >
          {{ scanning ? '扫描中…' : '立即扫描' }}
        </UiButton>
        <UiButton size="sm" :icon="Reload" @click="loadAll">刷新</UiButton>
      </template>

      <p class="ui-hint">
        <template v-if="scanning">当前步骤：{{ scanStep || '准备中' }}…（每 2 秒自动刷新）</template>
        <template v-else-if="scan && scan.finished_at">
          上次扫描 {{ fmtTime(scan.started_at) }}
          <template v-if="scan.status === 'failed'"> · <span class="ui-danger-text">{{ scan.error }}</span></template>
        </template>
        <template v-else>还没有扫描记录</template>
      </p>

      <UiAlert
        v-if="scan && scan.osv_attempted && !scan.osv_ok"
        tone="warn"
        title="OSV 数据源本轮不可用"
      >
        系统包的确定性 CVE 匹配未完成（多为 api.osv.dev 访问受限），可在下方「扫描设置」点击「测试 CVE 数据源」排查，或依赖 AI 分析结果。
      </UiAlert>

      <UiAlert v-if="scan && !aiReady" tone="info" title="未接入 AI">
        接入 AI 后可补全内核、OpenSSH、Docker 镜像等 OSV 覆盖不到的风险分析，并生成中文修复建议报告。
        <template #action>
          <UiButton type="text" size="sm" @click="goSettings">去配置</UiButton>
        </template>
      </UiAlert>
    </UiPanel>

    <!-- AI 风险报告 -->
    <UiPanel
      v-if="scan && scan.summary"
      title="风险分析报告"
      description="由 AI 生成；未配置 AI 时为确定性摘要"
      :icon="DocumentFill"
      flush
    >
      <div class="report-body">{{ scan.summary }}</div>
    </UiPanel>

    <!-- 发现列表 -->
    <UiPanel
      title="漏洞发现"
      description="按组件聚合展示，严重度排序；点击详情查看利用条件与修复建议。组件已是仓库最新版时仍有发现，多为发行版对低优先级 CVE 不回补丁（策略性保留），一键升级会将此类组件标记为「无修复版本」。"
      :icon="BugOutlined"
      flush
    >
      <div class="toolbar">
        <UiToolbar>
          <UiSegmented v-model:value="sevFilter" :options="sevOptions" @change="loadFindings" />
          <UiCheckbox v-model:checked="showIgnored" @change="loadFindings">显示已忽略</UiCheckbox>
          <template #end>
            <UiButton
              v-if="auth.role === 'admin' && fixableCount > 0"
              type="danger"
              size="sm"
              :loading="fixJob.running"
              @click="confirmFix([])"
            >一键升级修复（{{ fixableCount }} 个系统包）</UiButton>
            <UiButton v-if="auth.role === 'admin'" size="sm" @click="openFixLog">升级日志</UiButton>
          </template>
        </UiToolbar>
      </div>

      <UiTable
        :data="rows"
        v-loading="loadingRows"
        empty-title="暂无发现"
        empty-description="扫描完成后，存在已知漏洞的组件会展示在这里。"
      >
        <UiColumn label="组件" min-width="220">
          <template #default="{ row }">
            <b>{{ row.component }}</b>
            <div class="ui-row ui-row--tight ui-mt-2">
              <UiChip v-if="row.kind">{{ kindLabel(row.kind) }}</UiChip>
              <span class="ui-mono ui-muted">{{ row.version || '-' }}</span>
            </div>
          </template>
        </UiColumn>

        <UiColumn label="严重度" width="110">
          <template #default="{ row }">
            <UiStatusPill :label="sevLabel(row.severity)" :tone="sevTone(row.severity)" />
            <div v-if="row.cvss" class="ui-mono ui-muted ui-mt-2">CVSS {{ row.cvss }}</div>
          </template>
        </UiColumn>

        <UiColumn label="CVE" min-width="240">
          <template #default="{ row }">
            <div class="ui-row ui-row--tight">
              <UiChip
                v-for="cve in cveList(row.cve_ids, 3)"
                :key="cve"
                mono
                class="cve-chip"
                @click="openCve(cve)"
              >{{ cve }}</UiChip>
              <span v-if="cveCount(row.cve_ids) > 3" class="ui-hint">+{{ cveCount(row.cve_ids) - 3 }}</span>
              <span v-if="!cveCount(row.cve_ids)" class="ui-hint">-</span>
            </div>
          </template>
        </UiColumn>

        <UiColumn label="概述" min-width="260">
          <template #default="{ row }">
            <div class="clamp2">{{ row.title }}</div>
            <div class="ui-hint clamp2 ui-mt-2">{{ row.note }}</div>
          </template>
        </UiColumn>

        <UiColumn label="来源" width="90">
          <template #default="{ row }">
            <UiChip mono>{{ row.source === 'osv' ? 'OSV' : 'AI' }}</UiChip>
          </template>
        </UiColumn>

        <UiColumn
          v-if="auth.role !== 'viewer'"
          label="操作"
          :width="auth.role === 'admin' ? 190 : 140"
          align="right"
          fixed="right"
        >
          <template #default="{ row }">
            <UiButton type="text" size="sm" @click="openDetail(row)">详情</UiButton>
            <UiButton type="text" size="sm" @click="toggleIgnore(row)">{{ row.ignored ? '恢复' : '忽略' }}</UiButton>
            <UiButton
              v-if="auth.role === 'admin' && row.kind === 'system_pkg'"
              type="text"
              size="sm"
              class="ui-danger-text"
              @click="confirmFix([row.component])"
            >升级</UiButton>
          </template>
        </UiColumn>
      </UiTable>
    </UiPanel>

    <!-- 扫描历史 -->
    <UiPanel title="扫描历史" description="最近 20 次扫描记录" :icon="HistoryOutlined" flush>
      <UiTable :data="historyRows" empty-title="暂无扫描记录">
        <UiColumn label="时间" width="180">
          <template #default="{ row }"><span class="ui-mono">{{ fmtTime(row.started_at) }}</span></template>
        </UiColumn>
        <UiColumn label="状态" width="110">
          <template #default="{ row }">
            <UiStatusPill
              :label="row.status === 'done' ? '完成' : row.status === 'failed' ? '失败' : '进行中'"
              :tone="row.status === 'done' ? 'ok' : row.status === 'failed' ? 'danger' : 'info'"
            />
          </template>
        </UiColumn>
        <UiColumn label="组件" width="80" align="right">
          <template #default="{ row }"><span class="ui-mono">{{ row.component_count }}</span></template>
        </UiColumn>
        <UiColumn label="高危" width="80" align="right">
          <template #default="{ row }">
            <span class="ui-mono" :class="{ 'ui-danger-text': row.high_count > 0 }">{{ row.high_count }}</span>
          </template>
        </UiColumn>
        <UiColumn label="中危" width="80" align="right">
          <template #default="{ row }"><span class="ui-mono">{{ row.med_count }}</span></template>
        </UiColumn>
        <UiColumn label="低危" width="80" align="right">
          <template #default="{ row }"><span class="ui-mono">{{ row.low_count }}</span></template>
        </UiColumn>
        <UiColumn label="数据源" min-width="140">
          <template #default="{ row }">
            <div class="ui-row ui-row--tight">
              <UiChip v-if="row.osv_ok" mono>OSV</UiChip>
              <UiChip v-else-if="row.osv_attempted" tone="warn" mono>OSV 不可用</UiChip>
              <UiChip v-else mono>未匹配</UiChip>
              <UiChip v-if="row.summary && !row.summary.startsWith('本轮共盘点')" mono>AI 报告</UiChip>
            </div>
          </template>
        </UiColumn>
      </UiTable>
    </UiPanel>

    <!-- 扫描设置（仅 admin） -->
    <UiPanel
      v-if="auth.role === 'admin'"
      ref="settingsCard"
      title="扫描设置"
      description="AI 大模型（OpenAI 兼容协议）与自动扫描节奏"
      :icon="Setting"
    >
      <div class="ui-grid ui-grid--2">
        <UiPanel title="AI 大模型" dense>
          <UiForm layout="vertical">
            <UiFormItem label="启用 AI 分析">
              <div class="ui-row">
                <UiSwitch v-model:checked="aiForm.enabled" aria-label="启用 AI 分析" />
                <span class="ui-hint">关闭时仅做 OSV 确定性匹配</span>
              </div>
            </UiFormItem>

            <UiFormItem label="厂商预置">
              <UiSelect
                v-model="aiForm.preset"
                :options="presetOptions"
                style="width: 260px"
                @change="applyPreset"
              />
            </UiFormItem>

            <UiFormItem label="接口地址（Base URL）">
              <UiInput v-model="aiForm.base_url" placeholder="https://api.deepseek.com" />
            </UiFormItem>

            <UiFormItem label="API Key">
              <UiInputPassword
                v-model="aiForm.api_key"
                :placeholder="aiMasked ? `已保存：${aiMasked}（留空不变更）` : 'sk-...'"
                autocomplete="new-password"
              />
            </UiFormItem>

            <UiFormItem label="模型名称">
              <UiInput v-model="aiForm.model" placeholder="deepseek-chat" />
            </UiFormItem>

            <UiFormItem
              label="请求超时（秒）"
              help="非流式调用需等模型完整生成；部分思维链模型对长输入较慢，建议 300-600 秒"
            >
              <UiInputNumber v-model="aiForm.timeout_sec" :min="10" :max="900" :step="10" />
            </UiFormItem>

            <UiFormItem>
              <div class="ui-row">
                <UiButton size="sm" :loading="testingAI" @click="testAI">测试 AI 连接</UiButton>
                <UiButton size="sm" :loading="testingOSV" @click="testOSV">测试 CVE 数据源</UiButton>
              </div>
            </UiFormItem>
          </UiForm>
        </UiPanel>

        <UiPanel title="自动扫描" dense>
          <UiForm layout="vertical">
            <UiFormItem label="定时自动扫描">
              <div class="ui-row">
                <UiSwitch v-model:checked="autoForm.enabled" aria-label="定时自动扫描" />
                <span v-if="autoForm.last_auto" class="ui-hint">上次自动扫描 {{ fmtTime(autoForm.last_auto) }}</span>
              </div>
            </UiFormItem>

            <UiFormItem label="频率">
              <div class="ui-row">
                <UiRadioGroup v-model:value="autoForm.freq" :options="freqOptions" />
                <UiSelect
                  v-if="autoForm.freq === 'weekly'"
                  v-model="autoForm.weekday"
                  :options="weekdayOptions"
                  style="width: 120px"
                />
              </div>
            </UiFormItem>

            <UiFormItem label="扫描时间（0-23 点）">
              <UiInputNumber v-model="autoForm.hour" :min="0" :max="23" />
            </UiFormItem>
          </UiForm>
        </UiPanel>
      </div>

      <template #footer>
        <UiButton type="primary" :loading="savingCfg" @click="saveCfg">保存设置</UiButton>
      </template>
    </UiPanel>

    <!-- 详情抽屉 -->
    <UiDrawer
      v-model:open="detailDlg"
      :title="detail ? detail.component : '漏洞详情'"
      :width="560"
    >
      <template v-if="detail">
        <UiDescriptions>
          <UiDescriptionsItem label="组件"><b>{{ detail.component }}</b></UiDescriptionsItem>
          <UiDescriptionsItem label="版本"><span class="ui-mono">{{ detail.version || '-' }}</span></UiDescriptionsItem>
          <UiDescriptionsItem label="类型">{{ kindLabel(detail.kind) }}</UiDescriptionsItem>
          <UiDescriptionsItem label="来源">
            {{ detail.source === 'osv' ? 'OSV 数据库（确定性匹配）' : 'AI 分析（仅供参考）' }}
          </UiDescriptionsItem>
          <UiDescriptionsItem label="严重度">
            <span class="ui-row ui-row--tight">
              <UiStatusPill :label="sevLabel(detail.severity)" :tone="sevTone(detail.severity)" />
              <span v-if="detail.cvss" class="ui-mono">CVSS {{ detail.cvss }}</span>
            </span>
          </UiDescriptionsItem>
          <UiDescriptionsItem v-if="detail.ecosystem" label="生态">
            <span class="ui-mono">{{ detail.ecosystem }}</span>
          </UiDescriptionsItem>
        </UiDescriptions>

        <UiPanel title="概述" dense>
          <div>{{ detail.title || '-' }}</div>
        </UiPanel>

        <UiPanel title="关联 CVE" dense>
          <div class="ui-row ui-row--tight">
            <UiChip
              v-for="cve in cveList(detail.cve_ids, 50)"
              :key="cve"
              mono
              class="cve-chip"
              @click="openCve(cve)"
            >{{ cve }}</UiChip>
            <span v-if="!cveCount(detail.cve_ids)" class="ui-hint">无关联 CVE</span>
          </div>
          <p class="ui-hint">点击 CVE 编号可在 NVD 查看完整详情。</p>
        </UiPanel>

        <UiPanel title="利用条件 / 暴露面" dense>
          <div>{{ detail.note || '-' }}</div>
        </UiPanel>

        <UiPanel title="修复建议" dense>
          <div class="pre-wrap">{{ detail.fix || '建议将该组件升级到官方已修复的版本。' }}</div>
        </UiPanel>
      </template>

      <template #footer>
        <UiButton @click="detailDlg = false">关闭</UiButton>
        <UiButton
          v-if="auth.role !== 'viewer' && detail"
          type="primary"
          @click="toggleIgnore(detail); detailDlg = false"
        >{{ detail.ignored ? '恢复该条' : '忽略该条' }}</UiButton>
      </template>
    </UiDrawer>

    <!-- 修复任务进度弹窗 -->
    <UiModal
      v-model:open="fixDlg"
      title="漏洞组件升级任务"
      :width="640"
      :show-footer="!fixJob.running && fixJob.finished"
    >
      <div class="ui-row ui-row--between">
        <div class="ui-row">
          <UiStatusPill v-if="fixJob.running" label="进行中" tone="info" pulse />
          <UiStatusPill v-else-if="fixJob.finished" label="已完成" tone="ok" />
          <span v-if="fixJob.step" class="ui-hint">{{ fixJob.step }}</span>
        </div>
        <span class="ui-mono ui-hint">
          升级 {{ fixJob.upgraded }}/{{ fixJob.total }}<template v-if="fixJob.no_fix">，无修复版本 {{ fixJob.no_fix }}</template><template v-if="fixJob.failed">，失败 {{ fixJob.failed }}</template>
        </span>
      </div>

      <UiCodeBlock
        :content="fixJob.lines.join('\n')"
        label="upgrade.log"
        empty-text="准备中…"
      />

      <UiAlert v-if="fixJob.summary" tone="ok" title="结果摘要">{{ fixJob.summary }}</UiAlert>

      <template #footer>
        <UiButton @click="fixDlg = false">关闭</UiButton>
        <UiButton type="primary" @click="fixDlg = false; runScan()">重新扫描验证</UiButton>
      </template>
    </UiModal>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import api from '../api'
import { fmtTime } from '../utils'
import { useAuth } from '../stores/auth'
import { toast, confirmBox } from '../ui/feedback'
import {
  BoxFill,
  BugOutlined,
  DocumentFill,
  HistoryOutlined,
  Reload,
  Search,
  Setting,
  Shield,
  Warning,
  WarningFilled
} from '../ui/icons'

const auth = useAuth()

const scan = ref<any>(null)
const aiReady = ref(true)
const loaded = ref(false)
const rows = ref<any[]>([])
const historyRows = ref<any[]>([])
const loadingRows = ref(false)
const sevFilter = ref('')
const showIgnored = ref(false)
const detailDlg = ref(false)
const detail = ref<any>(null)

const sevOptions = [
  { label: '全部', value: '' },
  { label: '高危', value: 'high' },
  { label: '中危', value: 'medium' },
  { label: '低危', value: 'low' }
]

// ---- 扫描轮询 ----
const scanning = ref(false)
const scanStep = ref('')
let pollTimer: ReturnType<typeof setInterval> | null = null

function stopPoll() {
  if (pollTimer) { clearInterval(pollTimer); pollTimer = null }
}

/**
 * silent = 页面初始化时的探测：只用来接上「扫描中」的轮询，
 * 不弹「扫描完成 / 扫描失败」，也不重复拉一遍列表（loadAll 已在挂载时执行）。
 */
async function pollStatus(silent = false) {
  try {
    const d: any = await api.get('/vulnscan/status')
    if (d.status === 'running') {
      scanning.value = true
      scanStep.value = d.step || ''
      return
    }
    stopPoll()
    scanning.value = false
    scanStep.value = ''
    if (silent) return
    if (d.status === 'failed') toast.error('扫描失败：' + (d.error || '未知原因'))
    else if (d.status === 'done') toast.success('扫描完成')
    loadAll()
  } catch { /* 状态拉取失败不打断轮询 */ }
}

async function runScan() {
  try {
    await api.post('/vulnscan/run')
  } catch {
    return // 已有扫描在跑等情况，拦截器已提示
  }
  scanning.value = true
  scanStep.value = '排队中'
  if (!pollTimer) pollTimer = setInterval(pollStatus, 2000)
}

// ---- 数据加载 ----
async function loadAll() {
  loadSummary()
  loadFindings()
  loadHistory()
}

async function loadSummary() {
  try {
    const d: any = await api.get('/vulnscan/summary')
    scan.value = d.scan
    aiReady.value = d.ai_ready
    loaded.value = true
    if (d.scan && d.scan.status === 'running' && !pollTimer) {
      scanning.value = true
      scanStep.value = d.scan.step || ''
      pollTimer = setInterval(pollStatus, 2000)
    }
  } catch {
    loaded.value = true
  }
}

async function loadFindings() {
  loadingRows.value = true
  try {
    const d: any = await api.get('/vulnscan/findings', {
      params: { severity: sevFilter.value || undefined, ignored: showIgnored.value ? 1 : undefined },
    })
    rows.value = d.rows
  } finally {
    loadingRows.value = false
  }
}

async function loadHistory() {
  try {
    const d: any = await api.get('/vulnscan/history')
    historyRows.value = d.rows
  } catch { /* 静默 */ }
}

async function toggleIgnore(row: any) {
  try {
    await api.post(`/vulnscan/findings/${row.id}/ignore`, { ignored: !row.ignored })
    toast.success(row.ignored ? '已恢复' : '已忽略')
    loadFindings()
  } catch { /* 失败提示已由拦截器弹出 */ }
}

// ---- 设置（仅 admin 加载） ----
const settingsCard = ref<any>(null)
const presets = ref<any[]>([])
const aiMasked = ref('')
const aiForm = reactive({ enabled: false, preset: 'custom', base_url: '', api_key: '', model: '', timeout_sec: 120 })
const autoForm = reactive({ enabled: false, freq: 'daily', weekday: 0, hour: 3, last_auto: '' })
const weekdayNames = ['周日', '周一', '周二', '周三', '周四', '周五', '周六']
const savingCfg = ref(false)
const testingAI = ref(false)
const testingOSV = ref(false)

const presetOptions = computed(() => presets.value.map((p: any) => ({ label: p.name, value: p.key })))
const weekdayOptions = weekdayNames.map((n, i) => ({ label: n, value: i }))
const freqOptions = [
  { label: '每天', value: 'daily' },
  { label: '每周', value: 'weekly' }
]

async function loadCfg() {
  try {
    const d: any = await api.get('/vulnscan/config')
    presets.value = d.presets || []
    Object.assign(aiForm, {
      enabled: !!d.ai?.enabled, preset: d.ai?.preset || 'custom', base_url: d.ai?.base_url || '',
      api_key: '', model: d.ai?.model || '', timeout_sec: d.ai?.timeout_sec || 120,
    })
    aiMasked.value = d.ai?.api_key_masked || ''
    Object.assign(autoForm, {
      enabled: !!d.auto?.enabled, freq: d.auto?.freq || 'daily', weekday: d.auto?.weekday ?? 0,
      hour: d.auto?.hour ?? 3, last_auto: d.auto?.last_auto || '',
    })
  } catch { /* 非 admin 已被路由层隐藏 */ }
}

function applyPreset() {
  const p = presets.value.find((x: any) => x.key === aiForm.preset)
  if (p && aiForm.preset !== 'custom') {
    aiForm.base_url = p.base_url
    if (!aiForm.model) aiForm.model = p.model
  }
}

async function saveCfg() {
  savingCfg.value = true
  try {
    const payload: any = { auto: { ...autoForm } }
    payload.ai = { ...aiForm }
    if (!aiForm.api_key) delete payload.ai.api_key // 留空 = 不变更旧密钥
    await api.put('/vulnscan/config', payload)
    toast.success('设置已保存')
    loadCfg()
    loadSummary()
  } catch { /* 失败提示已由拦截器弹出 */ } finally {
    savingCfg.value = false
  }
}

async function testAI() {
  testingAI.value = true
  try {
    const body: any = { preset: aiForm.preset, base_url: aiForm.base_url, model: aiForm.model }
    if (aiForm.api_key) body.api_key = aiForm.api_key
    const d: any = await api.post('/vulnscan/ai/test', body)
    toast.success(`AI 连接正常（模型 ${d.model}）`)
  } catch { /* 失败提示已由拦截器弹出 */ } finally {
    testingAI.value = false
  }
}

async function testOSV() {
  testingOSV.value = true
  try {
    const d: any = await api.post('/vulnscan/osv/test', {})
    toast.success(`OSV 数据源连通正常（${d.latency_ms}ms）`)
  } catch { /* 失败提示已由拦截器弹出 */ } finally {
    testingOSV.value = false
  }
}

function goSettings() {
  settingsCard.value?.$el?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

// ---- 一键升级修复 ----
const fixableCount = computed(() => rows.value.filter(r => r.kind === 'system_pkg' && !r.ignored).length)
const fixDlg = ref(false)
const fixJob = reactive({ running: false, step: '', lines: [] as string[], summary: '', total: 0, upgraded: 0, no_fix: 0, failed: 0, finished: false })
let fixTimer: ReturnType<typeof setInterval> | null = null

function stopFixPoll() {
  if (fixTimer) { clearInterval(fixTimer); fixTimer = null }
}

async function confirmFix(components: string[]) {
  fixDlg.value = false // 若升级日志弹窗开着，先关闭避免遮罩误解为「点了没反应」
  const label = components.length ? `组件「${components.join('、')}」` : `${fixableCount.value} 个存在漏洞的系统包`
  try {
    await confirmBox({
      title: '确认一键升级',
      content: `将对${label}执行系统包管理器（apt/dnf）自动升级，全程可能持续数分钟。注意：内核类组件升级后需重启才能生效；升级过程中请勿在系统上手动执行 apt/dnf 操作。另外，Debian/RHEL 对部分低优先级 CVE 不回补丁——已是仓库最新版本的组件会标记「无修复版本」，升级后其发现仍会保留，属发行版策略。`,
      okText: '开始升级',
      cancelText: '取消',
      danger: true
    })
  } catch (e) {
    // cancel = 用户主动取消，静默；其余异常必须提示（此前被静默吞掉表现为点击无反应）
    if (e !== 'cancel') toast.error('无法打开确认弹窗: ' + ((e as any)?.message || e))
    return
  }
  try {
    await api.post('/vulnscan/fix', components.length ? { components } : {})
  } catch { return }
  fixDlg.value = true
  fixJob.running = true
  fixJob.finished = false
  fixJob.lines = []
  fixJob.summary = ''
  fixJob.step = ''
  fixJob.total = components.length || fixableCount.value
  fixJob.failed = 0
  stopFixPoll()
  fixTimer = setInterval(pollFix, 2000)
}

async function pollFix(silent = false) {
  try {
    const d: any = await api.get('/vulnscan/fix/status')
    fixJob.running = d.running
    fixJob.step = d.step || ''
    fixJob.lines = d.lines || []
    fixJob.summary = d.summary || ''
    fixJob.total = d.total || 0
    fixJob.upgraded = d.upgraded || 0
    fixJob.no_fix = d.no_fix || 0
    fixJob.failed = d.failed || 0
    if (!d.running && (d.lines || []).length > 0) {
      fixJob.finished = true
      stopFixPoll()
      if (!silent) {
        if (d.failed > 0) toast.warning('升级部分完成，存在失败组件，详情见日志')
        else if (d.total > 0) toast.success('升级任务已完成')
      }
    }
  } catch { /* 拉取失败不打断轮询 */ }
}

// 随时查看最近一次升级日志（任务中实时、结束后回看、面板重启读落盘文件）
async function openFixLog() {
  fixDlg.value = true
  await pollFix(true)
}

// ---- 展示工具 ----
const kindMap: Record<string, string> = {
  system_pkg: '系统包', docker_image: 'Docker 镜像', runtime: '运行时', app: '应用',
  kernel: '内核', service: '服务', library: '库', panel: '面板',
}
const kindLabel = (k: string) => kindMap[k] || k
type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'
const sevTone = (s: string): Tone => (s === 'high' ? 'danger' : s === 'medium' ? 'warn' : 'neutral')
const sevLabel = (s: string) => (s === 'high' ? '高危' : s === 'medium' ? '中危' : '低危')

function cveList(ids: string, max: number): string[] {
  return (ids || '').split(',').filter(Boolean).slice(0, max)
}
function cveCount(ids: string): number {
  return (ids || '').split(',').filter(Boolean).length
}
function openCve(cve: string) {
  window.open(`https://nvd.nist.gov/vuln/detail/${cve}`, '_blank')
}
function openDetail(row: any) {
  detail.value = row
  detailDlg.value = true
}

onMounted(() => {
  loadAll()
  pollStatus(true)
  if (auth.role === 'admin') loadCfg()
})

onBeforeUnmount(() => { stopPoll(); stopFixPoll() })
</script>

<style scoped>
/* 面板 flush 时，工具条自带内边距与发丝线分隔 */
.toolbar {
  padding: var(--ui-s3) var(--ui-s4);
  border-bottom: 1px solid var(--ui-line);
}
.report-body {
  padding: var(--ui-s4);
  white-space: pre-wrap;
  line-height: 1.75;
  font-size: var(--ui-fs-13);
}
.pre-wrap {
  white-space: pre-wrap;
  line-height: 1.7;
}
.clamp2 {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.cve-chip {
  cursor: pointer;
}
.cve-chip:hover {
  border-color: var(--ui-primary-line);
  color: var(--ui-primary);
}
</style>
