<template>
  <div class="wm-page">
    <!-- 概览统计 -->
    <div class="wm-grid-4">
      <WmStatCard label="组件总数" :value="scan ? scan.component_count : '-'" tone="info" :palette="C.blue" :loading="!loaded" sub="系统包 / Docker / 应用 / 运行时" />
      <WmStatCard label="高危发现" :value="scan ? scan.high_count : '-'" :tone="scan && scan.high_count > 0 ? 'danger' : 'success'" :palette="C.red" :loading="!loaded" sub="含 Critical（CVSS ≥ 7）" />
      <WmStatCard label="中危发现" :value="scan ? scan.med_count : '-'" tone="warning" :palette="C.amber" :loading="!loaded" sub="CVSS 4 - 6.9 或中等影响" />
      <WmStatCard label="低危发现" :value="scan ? scan.low_count : '-'" tone="neutral" :palette="C.teal" :loading="!loaded" sub="影响有限，建议例行升级" />
    </div>

    <!-- 扫描控制 -->
    <WmSectionCard title="漏洞扫描" description="自动盘点本机组件，联网匹配 OSV CVE 数据库，AI 补全深度风险分析" flush>
      <WmToolbar>
        <a-button v-if="auth.role !== 'viewer'" type="primary" size="small" :loading="scanning" @click="runScan">
          {{ scanning ? '扫描中…' : '立即扫描' }}
        </a-button>
        <a-button size="small" @click="loadAll">刷新</a-button>
        <template #note>
          <span v-if="scanning">当前步骤：{{ scanStep || '准备中' }}…（每 2 秒自动刷新）</span>
          <span v-else-if="scan && scan.finished_at">上次扫描 {{ fmtTime(scan.started_at) }}<template v-if="scan.status === 'failed'"> · <span class="scan-err">{{ scan.error }}</span></template></span>
          <span v-else>还没有扫描记录</span>
        </template>
      </WmToolbar>
      <WmNotice v-if="scan && scan.osv_attempted && !scan.osv_ok" tone="warning" title="OSV 数据源本轮不可用" style="margin: 0 12px">
        系统包的确定性 CVE 匹配未完成（多为 api.osv.dev 访问受限），可在下方「扫描设置」点击「测试 CVE 数据源」排查，或依赖 AI 分析结果。
      </WmNotice>
      <WmNotice v-if="scan && !aiReady" tone="info" title="未接入 AI" style="margin: 0 12px">
        接入 AI 后可补全内核、OpenSSH、Docker 镜像等 OSV 覆盖不到的风险分析，并生成中文修复建议报告。
        <template #action><a-button size="small" type="link" @click="goSettings">去配置</a-button></template>
      </WmNotice>
      <div style="height: 8px" />
    </WmSectionCard>

    <!-- AI 风险报告 -->
    <WmSectionCard v-if="scan && scan.summary" title="风险分析报告" description="由 AI 生成；未配置 AI 时为确定性摘要" flush>
      <div class="report-body">{{ scan.summary }}</div>
    </WmSectionCard>

    <!-- 发现列表 -->
    <WmSectionCard title="漏洞发现" description="按组件聚合展示，严重度排序；点击详情查看利用条件与修复建议。组件已是仓库最新版时仍有发现，多为发行版对低优先级 CVE 不回补丁（策略性保留），一键升级会将此类组件标记为「无修复版本」。" flush>
      <WmToolbar>
        <a-radio-group v-model:value="sevFilter" size="small" button-style="solid" @change="loadFindings">
          <a-radio-button value="">全部</a-radio-button>
          <a-radio-button value="high">高危</a-radio-button>
          <a-radio-button value="medium">中危</a-radio-button>
          <a-radio-button value="low">低危</a-radio-button>
        </a-radio-group>
        <a-checkbox v-model:checked="showIgnored" style="margin-left: 12px" @change="loadFindings">显示已忽略</a-checkbox>
        <a-button
          v-if="auth.role === 'admin' && fixableCount > 0"
          type="primary" danger size="small" style="margin-left: auto"
          :loading="fixJob.running"
          @click="confirmFix([])"
        >一键升级修复（{{ fixableCount }} 个系统包）</a-button>
        <a-button v-if="auth.role === 'admin' && fixableCount === 0" size="small" style="margin-left: auto" @click="openFixLog">升级日志</a-button>
        <a-button v-if="auth.role === 'admin' && fixableCount > 0" size="small" style="margin-left: 8px" @click="openFixLog">升级日志</a-button>
      </WmToolbar>
      <WmTable :data="rows" v-loading="loadingRows" empty-title="暂无发现" empty-description="扫描完成后，存在已知漏洞的组件会展示在这里。">
        <WmColumn label="组件" min-width="220">
          <template #default="{ row }">
            <b>{{ row.component }}</b>
            <div class="sub-line"><a-tag v-if="row.kind" style="margin-right: 6px">{{ kindLabel(row.kind) }}</a-tag><span class="wm-mono">{{ row.version || '-' }}</span></div>
          </template>
        </WmColumn>
        <WmColumn label="严重度" width="110" fixed="left">
          <template #default="{ row }">
            <a-tag :color="sevColor(row.severity)">{{ sevLabel(row.severity) }}</a-tag>
            <div v-if="row.cvss" class="sub-line wm-mono">CVSS {{ row.cvss }}</div>
          </template>
        </WmColumn>
        <WmColumn label="CVE" min-width="240">
          <template #default="{ row }">
            <a-tag v-for="cve in cveList(row.cve_ids, 3)" :key="cve" class="cve-tag" @click="openCve(cve)">{{ cve }}</a-tag>
            <span v-if="cveCount(row.cve_ids) > 3" class="cve-more">+{{ cveCount(row.cve_ids) - 3 }}</span>
          </template>
        </WmColumn>
        <WmColumn label="概述" min-width="260">
          <template #default="{ row }">
            <div class="clamp2">{{ row.title }}</div>
            <div class="sub-line dim">{{ row.note }}</div>
          </template>
        </WmColumn>
        <WmColumn label="来源" width="90">
          <template #default="{ row }"><a-tag :color="row.source === 'osv' ? 'geekblue' : 'purple'">{{ row.source === 'osv' ? 'OSV' : 'AI' }}</a-tag></template>
        </WmColumn>
        <WmColumn v-if="auth.role !== 'viewer'" label="操作" :width="auth.role === 'admin' ? 190 : 140" fixed="right">
          <template #default="{ row }">
            <a-button type="link" size="small" @click="openDetail(row)">详情</a-button>
            <a-button type="link" size="small" @click="toggleIgnore(row)">{{ row.ignored ? '恢复' : '忽略' }}</a-button>
            <a-button v-if="auth.role === 'admin' && row.kind === 'system_pkg'" type="link" size="small" danger @click="confirmFix([row.component])">升级</a-button>
          </template>
        </WmColumn>
      </WmTable>
    </WmSectionCard>

    <!-- 扫描历史 -->
    <WmSectionCard title="扫描历史" description="最近 20 次扫描记录" flush>
      <WmTable :data="historyRows" size="small" empty-title="暂无扫描记录">
        <WmColumn label="时间" width="180"><template #default="{ row }"><span class="wm-mono">{{ fmtTime(row.started_at) }}</span></template></WmColumn>
        <WmColumn label="状态" width="110">
          <template #default="{ row }">
            <a-tag :color="row.status === 'done' ? 'success' : row.status === 'failed' ? 'danger' : 'processing'">
              {{ row.status === 'done' ? '完成' : row.status === 'failed' ? '失败' : '进行中' }}
            </a-tag>
          </template>
        </WmColumn>
        <WmColumn label="组件" width="80"><template #default="{ row }"><span class="wm-mono">{{ row.component_count }}</span></template></WmColumn>
        <WmColumn label="高危" width="80"><template #default="{ row }"><span class="wm-mono" :class="{ 'count-high': row.high_count > 0 }">{{ row.high_count }}</span></template></WmColumn>
        <WmColumn label="中危" width="80"><template #default="{ row }"><span class="wm-mono">{{ row.med_count }}</span></template></WmColumn>
        <WmColumn label="低危" width="80"><template #default="{ row }"><span class="wm-mono">{{ row.low_count }}</span></template></WmColumn>
        <WmColumn label="数据源" min-width="140">
          <template #default="{ row }">
            <a-tag v-if="row.osv_ok" color="geekblue">OSV</a-tag>
            <a-tag v-else-if="row.osv_attempted" color="warning">OSV 不可用</a-tag>
            <a-tag v-else>未匹配</a-tag>
            <a-tag v-if="row.summary && !row.summary.startsWith('本轮共盘点')" color="purple">AI 报告</a-tag>
          </template>
        </WmColumn>
      </WmTable>
    </WmSectionCard>

    <!-- 扫描设置（仅 admin） -->
    <WmSectionCard v-if="auth.role === 'admin'" ref="settingsCard" title="扫描设置" description="AI 大模型（OpenAI 兼容协议）与自动扫描节奏" flush>
      <div class="settings-pad">
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">AI 大模型</div>
          <a-form layout="vertical" style="max-width: 640px">
            <a-form-item label="启用 AI 分析">
              <a-switch v-model:checked="aiForm.enabled" />
              <span class="hint" style="margin-left: 8px">关闭时仅做 OSV 确定性匹配</span>
            </a-form-item>
            <a-form-item label="厂商预置">
              <a-select v-model:value="aiForm.preset" style="width: 260px" @change="applyPreset">
                <a-select-option v-for="p in presets" :key="p.key" :value="p.key">{{ p.name }}</a-select-option>
              </a-select>
            </a-form-item>
            <a-form-item label="接口地址（Base URL）">
              <a-input v-model:value="aiForm.base_url" placeholder="https://api.deepseek.com" />
            </a-form-item>
            <a-form-item label="API Key">
              <a-input-password v-model:value="aiForm.api_key" :placeholder="aiMasked ? `已保存：${aiMasked}（留空不变更）` : 'sk-...'" autocomplete="new-password" />
            </a-form-item>
            <a-form-item label="模型名称">
              <a-input v-model:value="aiForm.model" placeholder="deepseek-chat" />
            </a-form-item>
            <a-form-item label="请求超时（秒）">
              <a-input-number v-model:value="aiForm.timeout_sec" :min="10" :max="900" :step="10" />
              <div class="hint">非流式调用需等模型完整生成；部分思维链模型对长输入较慢，建议 300-600 秒</div>
            </a-form-item>
            <a-form-item>
              <a-button size="small" :loading="testingAI" @click="testAI">测试 AI 连接</a-button>
              <a-button size="small" style="margin-left: 8px" :loading="testingOSV" @click="testOSV">测试 CVE 数据源</a-button>
            </a-form-item>
          </a-form>
        </div>
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">自动扫描</div>
          <a-form layout="vertical" style="max-width: 640px">
            <a-form-item label="定时自动扫描">
              <a-switch v-model:checked="autoForm.enabled" />
              <span v-if="autoForm.last_auto" class="hint" style="margin-left: 8px">上次自动扫描 {{ fmtTime(autoForm.last_auto) }}</span>
            </a-form-item>
            <a-form-item label="频率">
              <a-radio-group v-model:value="autoForm.freq">
                <a-radio value="daily">每天</a-radio>
                <a-radio value="weekly">每周</a-radio>
              </a-radio-group>
              <a-select v-if="autoForm.freq === 'weekly'" v-model:value="autoForm.weekday" style="width: 120px; margin-left: 12px">
                <a-select-option v-for="(n, i) in weekdayNames" :key="i" :value="i">{{ n }}</a-select-option>
              </a-select>
            </a-form-item>
            <a-form-item label="扫描时间（0-23 点）">
              <a-input-number v-model:value="autoForm.hour" :min="0" :max="23" />
            </a-form-item>
          </a-form>
        </div>
        <a-button type="primary" :loading="savingCfg" @click="saveCfg">保存设置</a-button>
      </div>
    </WmSectionCard>

    <!-- 详情抽屉 -->
    <a-drawer v-model:open="detailDlg" :title="detail ? detail.component : '漏洞详情'" :width="560">
      <template v-if="detail">
        <div class="detail-grid">
          <div class="detail-item"><span class="detail-label">组件</span><b>{{ detail.component }}</b></div>
          <div class="detail-item"><span class="detail-label">版本</span><span class="wm-mono">{{ detail.version || '-' }}</span></div>
          <div class="detail-item"><span class="detail-label">类型</span>{{ kindLabel(detail.kind) }}</div>
          <div class="detail-item"><span class="detail-label">来源</span>{{ detail.source === 'osv' ? 'OSV 数据库（确定性匹配）' : 'AI 分析（仅供参考）' }}</div>
          <div class="detail-item"><span class="detail-label">严重度</span><a-tag :color="sevColor(detail.severity)">{{ sevLabel(detail.severity) }}</a-tag><span v-if="detail.cvss" class="wm-mono">CVSS {{ detail.cvss }}</span></div>
          <div v-if="detail.ecosystem" class="detail-item"><span class="detail-label">生态</span><span class="wm-mono">{{ detail.ecosystem }}</span></div>
        </div>
        <div class="detail-sec">
          <div class="detail-title">概述</div>
          <div>{{ detail.title || '-' }}</div>
        </div>
        <div class="detail-sec">
          <div class="detail-title">关联 CVE</div>
          <div><a-tag v-for="cve in cveList(detail.cve_ids, 50)" :key="cve" class="cve-tag" @click="openCve(cve)">{{ cve }}</a-tag></div>
          <div class="hint">点击 CVE 编号可在 NVD 查看完整详情。</div>
        </div>
        <div class="detail-sec">
          <div class="detail-title">利用条件 / 暴露面</div>
          <div>{{ detail.note || '-' }}</div>
        </div>
        <div class="detail-sec">
          <div class="detail-title">修复建议</div>
          <div class="fix-body">{{ detail.fix || '建议将该组件升级到官方已修复的版本。' }}</div>
        </div>
        <a-button v-if="auth.role !== 'viewer'" style="margin-top: 16px" @click="toggleIgnore(detail); detailDlg = false">{{ detail.ignored ? '恢复该条' : '忽略该条' }}</a-button>
      </template>
    </a-drawer>

    <!-- 修复任务进度弹窗 -->
    <a-modal v-model:open="fixDlg" title="漏洞组件升级任务" :footer="null" :width="640">
      <div class="fix-status-line">
        <a-tag v-if="fixJob.running" color="processing">进行中</a-tag>
        <a-tag v-else-if="fixJob.finished" color="success">已完成</a-tag>
        <span v-if="fixJob.step">{{ fixJob.step }}</span>
        <span class="wm-mono" style="margin-left: auto">
          升级 {{ fixJob.upgraded }}/{{ fixJob.total }}<template v-if="fixJob.no_fix">，无修复版本 {{ fixJob.no_fix }}</template><template v-if="fixJob.failed">，失败 {{ fixJob.failed }}</template>
        </span>
      </div>
      <pre class="fix-log">{{ fixJob.lines.join('\n') || '准备中…' }}</pre>
      <div v-if="fixJob.summary" class="fix-summary">{{ fixJob.summary }}</div>
      <div v-if="!fixJob.running && fixJob.finished" style="margin-top: 12px; display: flex; gap: 8px; justify-content: flex-end">
        <a-button @click="fixDlg = false">关闭</a-button>
        <a-button type="primary" @click="fixDlg = false; runScan()">重新扫描验证</a-button>
      </div>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from '../antd-compat'
import api from '../api'
import { fmtTime } from '../utils'
import { useAuth } from '../stores/auth'

const auth = useAuth()
const C = {
  blue: { color: '#2563eb', soft: 'rgba(37, 99, 235, 0.12)' },
  red: { color: '#dc2626', soft: 'rgba(220, 38, 38, 0.12)' },
  amber: { color: '#d97706', soft: 'rgba(217, 119, 6, 0.12)' },
  teal: { color: '#0d9488', soft: 'rgba(13, 148, 136, 0.12)' },
}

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

// ---- 扫描轮询 ----
const scanning = ref(false)
const scanStep = ref('')
let pollTimer: ReturnType<typeof setInterval> | null = null

function stopPoll() {
  if (pollTimer) { clearInterval(pollTimer); pollTimer = null }
}

async function pollStatus() {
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
    if (d.status === 'failed') ElMessage.error('扫描失败：' + (d.error || '未知原因'))
    else if (d.status === 'done') ElMessage.success('扫描完成')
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
    ElMessage.success(row.ignored ? '已恢复' : '已忽略')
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
    ElMessage.success('设置已保存')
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
    ElMessage.success(`AI 连接正常（模型 ${d.model}）`)
  } catch { /* 失败提示已由拦截器弹出 */ } finally {
    testingAI.value = false
  }
}

async function testOSV() {
  testingOSV.value = true
  try {
    const d: any = await api.post('/vulnscan/osv/test', {})
    ElMessage.success(`OSV 数据源连通正常（${d.latency_ms}ms）`)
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
    await ElMessageBox.confirm(
      `将对${label}执行系统包管理器（apt/dnf）自动升级，全程可能持续数分钟。注意：内核类组件升级后需重启才能生效；升级过程中请勿在系统上手动执行 apt/dnf 操作。另外，Debian/RHEL 对部分低优先级 CVE 不回补丁——已是仓库最新版本的组件会标记「无修复版本」，升级后其发现仍会保留，属发行版策略。`,
      '确认一键升级',
      { type: 'warning', confirmButtonText: '开始升级', cancelButtonText: '取消' }
    )
  } catch (e) {
    // cancel = 用户主动取消，静默；其余异常必须提示（此前被静默吞掉表现为点击无反应）
    if (e !== 'cancel') ElMessage.error('无法打开确认弹窗: ' + (e?.message || e))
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
  fixJob.success = 0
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
        if (d.failed > 0) ElMessage.warning('升级部分完成，存在失败组件，详情见日志')
        else if (d.total > 0) ElMessage.success('升级任务已完成')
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
const sevColor = (s: string) => (s === 'high' ? 'red' : s === 'medium' ? 'orange' : 'blue')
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
  pollStatus()
  if (auth.role === 'admin') loadCfg()
})

onBeforeUnmount(() => { stopPoll(); stopFixPoll() })
</script>

<style scoped>
.scan-err { color: var(--wm-danger, #dc2626); }
.report-body {
  padding: 14px 16px;
  white-space: pre-wrap;
  line-height: 1.75;
  font-size: 13px;
}
.sub-line {
  margin-top: 4px;
  font-size: 12px;
  display: flex;
  align-items: center;
  gap: 4px;
}
.dim { opacity: 0.72; }
.clamp2 {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  line-height: 1.5;
}
.cve-tag { cursor: pointer; font-family: var(--wm-mono, monospace); }
.cve-more { font-size: 12px; opacity: 0.65; }
.count-high { color: var(--wm-danger, #dc2626); font-weight: 600; }
.settings-pad { padding: 4px 16px 16px; }
.detail-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px 16px;
  margin-bottom: 16px;
}
.detail-item { display: flex; align-items: center; gap: 8px; font-size: 13px; }
.detail-label { opacity: 0.6; min-width: 52px; }
.detail-sec { margin-bottom: 14px; font-size: 13px; line-height: 1.7; }
.detail-title { font-weight: 600; margin-bottom: 6px; }
.fix-body { white-space: pre-wrap; }
.fix-status-line {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 10px;
  font-size: 13px;
}
.fix-log {
  background: var(--wm-code-bg, #10162b);
  color: #d8e2f0;
  border-radius: 8px;
  padding: 12px 14px;
  font-size: 12px;
  line-height: 1.7;
  max-height: 300px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-all;
  margin: 0;
}
.fix-summary {
  margin-top: 10px;
  padding: 10px 12px;
  border-radius: 8px;
  background: rgba(13, 148, 136, 0.08);
  font-size: 13px;
  line-height: 1.7;
  white-space: pre-wrap;
}
</style>
