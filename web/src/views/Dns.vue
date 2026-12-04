<template>
  <div class="ui-page">
    <UiTabs v-model:activeKey="tab">
      <!-- 解析账户 -->
      <UiTabPane key="accounts" tab="解析账户" :count="accounts.length">
        <div class="ui-page">
          <UiPanel
            title="云服务商解析账户"
            description="托管 DNS API 凭据（AES-GCM 加密落库），供手动解析与建站自动解析使用"
            :icon="Aim"
            flush
          >
            <template #actions>
              <UiButton size="sm" @click="openCdnCfg">CDN 配置</UiButton>
              <UiButton size="sm" type="primary" @click="openAddAccount">添加账户</UiButton>
              <UiButton size="sm" :icon="Reload" @click="loadAccounts">刷新</UiButton>
            </template>

            <UiTable
              :data="accounts"
              :loading="accLoading"
              empty-title="还没有解析账户"
              empty-description="添加一个云服务商账户后即可管理解析记录、建站自动解析。"
            >
              <template #empty>
                <UiEmpty
                  compact
                  title="还没有解析账户"
                  description="添加阿里云、腾讯云、Cloudflare 等云服务商的 API 凭据，即可在面板内直接管理域名解析。"
                >
                  <template #action>
                    <UiButton type="primary" @click="openAddAccount">添加账户</UiButton>
                  </template>
                </UiEmpty>
              </template>

              <UiColumn label="名称" min-width="160">
                <template #default="{ row }"><b>{{ row.name }}</b></template>
              </UiColumn>
              <UiColumn label="服务商" min-width="180">
                <template #default="{ row }">
                  <UiStatusPill :label="providerName(row.provider)" tone="info" :dot="false" />
                </template>
              </UiColumn>
              <UiColumn label="添加时间" width="180">
                <template #default="{ row }">
                  <span class="ui-mono ui-muted">{{ fmtTime(row.created_at) }}</span>
                </template>
              </UiColumn>
              <UiColumn label="操作" width="210" align="right">
                <template #default="{ row }">
                  <UiButton type="text" size="sm" :loading="testing === row.id" @click="testAccount(row)">
                    测试
                  </UiButton>
                  <UiButton type="text" size="sm" @click="openEditAccount(row)">编辑</UiButton>
                  <UiButton type="danger-ghost" size="sm" @click="delAccount(row)">删除</UiButton>
                </template>
              </UiColumn>
            </UiTable>
          </UiPanel>

          <p class="ui-hint">
            阿里云 / 腾讯云 DNSPod / 华为云 / 百度云 / 火山引擎 / 京东云 / Azure / AWS Route 53 / Cloudflare，均走官方 SDK。
          </p>
        </div>
      </UiTabPane>

      <!-- 解析记录 -->
      <UiTabPane key="records" tab="解析记录" :count="records.length">
        <div class="ui-page">
          <UiPanel
            title="解析记录管理"
            description="按账户与主域名查看 / 新增 / 修改 / 删除解析记录"
            :icon="Aim"
            flush
          >
            <template #actions>
              <UiSelect
                v-model="recAccountId"
                size="sm"
                filterable
                placeholder="选择解析账户"
                style="width: 220px"
                @change="loadZones"
              >
                <UiOption
                  v-for="a in accounts"
                  :key="a.id"
                  :value="a.id"
                  :label="`${a.name}（${providerName(a.provider)}）`"
                />
              </UiSelect>
              <UiSelect
                v-model="recZone"
                size="sm"
                filterable
                placeholder="选择主域名"
                style="width: 220px"
                :disabled="!recAccountId"
                :loading="zoneLoading"
                @change="loadRecords"
              >
                <UiOption v-for="z in zones" :key="z.id" :value="z.name" :label="z.name" />
              </UiSelect>
              <UiButton
                size="sm"
                type="primary"
                :disabled="!recAccountId || !recZone"
                @click="openAddRecord"
              >
                添加记录
              </UiButton>
              <UiButton size="sm" :icon="Reload" :disabled="!recAccountId || !recZone" @click="loadRecords">
                刷新
              </UiButton>
            </template>

            <UiTable
              :data="records"
              :loading="recLoading"
              empty-title="暂无解析记录"
              empty-description="选择账户与主域名后查看记录，或直接添加。"
            >
              <UiColumn label="主机记录" min-width="200">
                <template #default="{ row }"><b class="ui-mono">{{ row.name }}</b></template>
              </UiColumn>
              <UiColumn label="类型" width="90">
                <template #default="{ row }">
                  <UiStatusPill :label="row.type" tone="info" :dot="false" mono />
                </template>
              </UiColumn>
              <UiColumn label="记录值" min-width="220">
                <template #default="{ row }"><span class="ui-mono">{{ row.value }}</span></template>
              </UiColumn>
              <UiColumn label="TTL" width="90" align="right">
                <template #default="{ row }"><span class="ui-mono">{{ row.ttl }}</span></template>
              </UiColumn>
              <UiColumn label="线路" width="100">
                <template #default="{ row }"><span class="ui-muted">{{ row.line || '默认' }}</span></template>
              </UiColumn>
              <UiColumn label="操作" width="150" align="right">
                <template #default="{ row }">
                  <UiButton type="text" size="sm" @click="openEditRecord(row)">编辑</UiButton>
                  <UiButton type="danger-ghost" size="sm" @click="delRecord(row)">删除</UiButton>
                </template>
              </UiColumn>
            </UiTable>
          </UiPanel>

          <p class="ui-hint">支持 A / AAAA / CNAME / TXT / MX / NS；服务商侧需已添加主域名。</p>
        </div>
      </UiTabPane>

      <!-- 解析日志 -->
      <UiTabPane key="logs" tab="解析日志" :count="logs.length">
        <div class="ui-page">
          <UiPanel
            title="解析操作日志"
            description="建站自动解析与手动操作留痕，失败自动记录原因"
            :icon="Document"
            flush
          >
            <template #actions>
              <UiButton size="sm" :icon="Reload" @click="loadLogs">刷新</UiButton>
              <UiButton type="danger-ghost" size="sm" :disabled="!logs.length" @click="clearLogs">
                清空日志
              </UiButton>
            </template>

            <UiTable
              :data="logs"
              :loading="logLoading"
              empty-title="暂无解析日志"
              empty-description="建站自动解析与手动解析操作会记录在此。"
            >
              <UiColumn label="时间" width="180">
                <template #default="{ row }">
                  <span class="ui-mono ui-muted">{{ fmtTime(row.created_at) }}</span>
                </template>
              </UiColumn>
              <UiColumn label="来源" width="120">
                <template #default="{ row }">
                  <UiStatusPill v-if="row.site" :label="row.site" tone="neutral" :dot="false" mono />
                  <span v-else class="ui-muted">手动</span>
                </template>
              </UiColumn>
              <UiColumn label="域名" min-width="200">
                <template #default="{ row }"><b class="ui-mono">{{ row.domain }}</b></template>
              </UiColumn>
              <UiColumn label="类型" width="80">
                <template #default="{ row }"><span class="ui-mono">{{ row.record_type }}</span></template>
              </UiColumn>
              <UiColumn label="记录值" min-width="160">
                <template #default="{ row }"><span class="ui-mono">{{ row.value }}</span></template>
              </UiColumn>
              <UiColumn label="动作" width="100">
                <template #default="{ row }">
                  <UiStatusPill
                    :label="ACTION_NAME[row.action] || row.action"
                    :tone="row.action === 'skip' ? 'neutral' : 'info'"
                    :dot="false"
                  />
                </template>
              </UiColumn>
              <UiColumn label="状态" width="100">
                <template #default="{ row }">
                  <UiStatusPill
                    :label="row.status === 'success' ? '成功' : '失败'"
                    :tone="row.status === 'success' ? 'ok' : 'danger'"
                  />
                </template>
              </UiColumn>
              <UiColumn label="说明" min-width="180">
                <template #default="{ row }"><span class="ui-muted">{{ row.message }}</span></template>
              </UiColumn>
            </UiTable>
          </UiPanel>

          <p class="ui-hint">建站时开启「自动解析」后，绑定域名会自动写入 A 记录指向服务器公网 IP。</p>
        </div>
      </UiTabPane>
    </UiTabs>

    <!-- 添加/编辑账户 -->
    <UiDrawer
      v-model:open="accDlg"
      :title="accForm.id ? '编辑解析账户' : '添加解析账户'"
      :width="560"
    >
      <UiForm layout="vertical" @submit.prevent>
        <UiPanel title="服务商" dense>
          <UiFormItem label="DNS 服务商">
            <UiSelect
              v-model="accForm.provider"
              :disabled="!!accForm.id"
              style="width: 100%"
              @change="accForm.fields = {}"
            >
              <UiOption
                v-for="p in providers"
                :key="p.id"
                :value="p.id"
                :label="p.name + (p.supported ? '' : '（暂不支持）')"
                :disabled="!p.supported"
              />
            </UiSelect>
            <UiAlert v-if="curProvider && !curProvider.supported" tone="warn" class="ui-mt-2">
              {{ curProvider.doc }}
            </UiAlert>
            <div v-else-if="curProvider" class="ui-hint">官方 SDK：{{ curProvider.sdk }}</div>
          </UiFormItem>
          <UiFormItem label="备注名">
            <UiInput v-model="accForm.name" placeholder="如：阿里云主账号" />
          </UiFormItem>
        </UiPanel>

        <UiPanel v-if="curProvider?.supported" title="API 凭据" dense>
          <UiFormItem
            v-for="f in curProvider.fields"
            :key="f.key"
            :label="f.label + (f.required ? '' : '（可选）')"
          >
            <UiInputPassword
              v-if="f.secret"
              v-model="accForm.fields[f.key]"
              :placeholder="f.placeholder"
            />
            <UiInput v-else v-model="accForm.fields[f.key]" :placeholder="f.placeholder" />
          </UiFormItem>
          <UiAlert tone="neutral">
            凭据仅用于调用对应云厂商解析 API，AES-GCM 加密存储，不回传前端。
          </UiAlert>
        </UiPanel>
      </UiForm>

      <template #footer>
        <UiButton @click="accDlg = false">取消</UiButton>
        <UiButton
          type="primary"
          :loading="accSaving"
          :disabled="!curProvider?.supported"
          @click="saveAccount"
        >
          保存
        </UiButton>
      </template>
    </UiDrawer>

    <!-- 添加/编辑记录 -->
    <UiModal
      v-model:open="recDlg"
      :title="recForm.id ? '编辑记录' : '添加记录'"
      :width="520"
      ok-text="保存"
      :confirm-loading="recSaving"
      @ok="saveRecord"
    >
      <UiForm layout="horizontal" label-width="90px" @submit.prevent>
        <UiFormItem label="主机记录">
          <UiInput v-model="recForm.sub" class="ui-mono" placeholder="留空或 @ 表示根域名；如 www、api" />
          <div class="ui-hint">完整记录名：<span class="ui-mono">{{ recFullName }}</span></div>
        </UiFormItem>
        <UiFormItem label="类型">
          <UiSelect v-model="recForm.type" style="width: 160px">
            <UiOption v-for="t in REC_TYPES" :key="t" :value="t" :label="t" />
          </UiSelect>
        </UiFormItem>
        <UiFormItem label="记录值">
          <UiInput v-model="recForm.value" class="ui-mono" :placeholder="recValueHint" />
        </UiFormItem>
        <UiFormItem label="TTL">
          <UiInputNumber v-model="recForm.ttl" :min="60" :max="604800" style="width: 180px" />
        </UiFormItem>
      </UiForm>
    </UiModal>

    <!-- CDN 配置（恒枢云 SCDN） -->
    <UiModal v-model:open="cdnDlg" title="CDN 配置（恒枢云 SCDN）" :width="620" :show-footer="false">
      <UiDescriptions>
        <UiDescriptionsItem label="API 密钥">
          <UiStatusPill v-if="cdnStatus.configured && cdnStatus.valid" label="已配置 · 有效" tone="ok" :dot="false" />
          <UiStatusPill v-else-if="cdnStatus.configured" label="已配置 · 已失效" tone="danger" :dot="false" />
          <UiStatusPill v-else label="未配置" tone="neutral" :dot="false" />
        </UiDescriptionsItem>
        <UiDescriptionsItem v-if="cdnStatus.username" label="绑定账号">
          <span class="ui-mono">{{ cdnStatus.username }}</span>
        </UiDescriptionsItem>
        <UiDescriptionsItem v-if="cdnStatus.configured && !cdnStatus.valid" label="失效原因">
          <span class="ui-muted">{{ cdnStatus.error }}</span>
        </UiDescriptionsItem>
        <UiDescriptionsItem v-if="cdnStatus.server_ip" label="服务器公网 IPv4">
          <span class="ui-mono">{{ cdnStatus.server_ip }}</span>
        </UiDescriptionsItem>
      </UiDescriptions>

      <UiForm layout="vertical" class="ui-mt-4" @submit.prevent>
        <UiFormItem
          label="API 密钥"
          help="保存时即到恒枢云校验有效性；用于网站创建/编辑时一键接入 CDN 加速。完整状态另见「系统设置 → 接入与扩展」。"
        >
          <UiInputPassword
            v-model="cdnKeyForm.key"
            placeholder="恒枢云控制台 →「API 密钥」复制（64 位十六进制）"
          />
        </UiFormItem>
      </UiForm>

      <div class="ui-row">
        <UiButton type="primary" :loading="cdnKeySaving" @click="saveCdnKey">保存并验证</UiButton>
        <UiButton v-if="cdnStatus.configured" type="danger" :loading="cdnKeySaving" @click="clearCdnKey">
          清除密钥
        </UiButton>
      </div>
    </UiModal>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { toast, confirmBox } from '../ui/feedback'
import { Aim, Document, Reload } from '../ui/icons'
import api from '../api'

const tab = ref('accounts')
const ACTION_NAME: Record<string, string> = { create: '新建', update: '更新', skip: '已一致', delete: '删除' }
const REC_TYPES = ['A', 'AAAA', 'CNAME', 'TXT', 'MX', 'NS']

const fmtTime = (t?: string) => (t ? String(t).replace('T', ' ').slice(0, 19) : '')

// ---- CDN 配置（恒枢云 SCDN）：查看/保存/清理 API 密钥 ----
const cdnDlg = ref(false)
const cdnStatus = ref<any>({})
const cdnKeyForm = reactive({ key: '' })
const cdnKeySaving = ref(false)

function openCdnCfg() {
  cdnDlg.value = true
  loadCdnStatus()
}

async function loadCdnStatus() {
  try { cdnStatus.value = (await api.get('/cdn/status')) as any } catch { cdnStatus.value = {} }
}

async function saveCdnKey() {
  const key = cdnKeyForm.key.trim()
  if (!key) { toast.warning('请填写 API 密钥'); return }
  cdnKeySaving.value = true
  try {
    await api.post('/cdn/key', { key })
    cdnKeyForm.key = ''
    toast.success('API 密钥已保存并验证通过')
    loadCdnStatus()
  } finally { cdnKeySaving.value = false }
}

async function clearCdnKey() {
  try {
    await confirmBox({
      title: '清除 CDN 密钥',
      content: '清除后网站将无法新接入 CDN（已开通的恒枢云站点不受影响），继续？',
      danger: true
    })
  } catch { return }
  cdnKeySaving.value = true
  try {
    await api.delete('/cdn/key')
    toast.success('已清除 CDN API 密钥')
    loadCdnStatus()
  } finally { cdnKeySaving.value = false }
}

// ---- 服务商元数据 ----
const providers = ref<any[]>([])
const providerName = (id: string) => providers.value.find((p: any) => p.id === id)?.name || id

async function loadProviders() {
  try {
    providers.value = (await api.get('/dns/providers')) as any
  } catch {
    providers.value = []
  }
}

// ---- 账户 ----
const accounts = ref<any[]>([])
const accLoading = ref(false)
const testing = ref<number | null>(null)

async function loadAccounts() {
  accLoading.value = true
  try {
    accounts.value = (await api.get('/dns/accounts')) as any
  } finally {
    accLoading.value = false
  }
}

const accDlg = ref(false)
const accSaving = ref(false)
const accForm = reactive({ id: 0, name: '', provider: 'aliyun', fields: {} as Record<string, string> })
const curProvider = computed(() => providers.value.find((p: any) => p.id === accForm.provider))

function openAddAccount() {
  accForm.id = 0
  accForm.name = ''
  accForm.provider = 'aliyun'
  accForm.fields = {}
  accDlg.value = true
}

function openEditAccount(row: any) {
  accForm.id = row.id
  accForm.name = row.name
  accForm.provider = row.provider
  accForm.fields = {}
  accDlg.value = true
}

async function saveAccount() {
  if (!accForm.name.trim()) {
    toast.warning('请填写备注名')
    return
  }
  accSaving.value = true
  try {
    if (accForm.id) {
      await api.put(`/dns/accounts/${accForm.id}`, { name: accForm.name, fields: accForm.fields })
      toast.success('已保存（编辑时重新填写凭据将覆盖旧值）')
    } else {
      await api.post('/dns/accounts', { name: accForm.name, provider: accForm.provider, fields: accForm.fields })
      toast.success('已添加账户')
    }
    accDlg.value = false
    loadAccounts()
  } finally {
    accSaving.value = false
  }
}

async function testAccount(row: any) {
  testing.value = row.id
  try {
    const d: any = await api.post(`/dns/accounts/${row.id}/test`, {}, { timeout: 60000 })
    toast.success(`连接成功，账户内 ${d.count} 个主域名`)
    tab.value = 'records'
    recAccountId.value = row.id
    loadZones()
  } catch {
    // 错误已由 axios 拦截器提示
  } finally {
    testing.value = null
  }
}

async function delAccount(row: any) {
  try {
    await confirmBox({
      title: '删除账户',
      content: `确认删除账户「${row.name}」？（不影响云端已有解析记录）`,
      danger: true
    })
  } catch {
    return
  }
  await api.delete(`/dns/accounts/${row.id}`)
  loadAccounts()
}

// ---- 解析记录 ----
const recAccountId = ref<number | null>(null)
const recZone = ref('')
const zones = ref<any[]>([])
const zoneLoading = ref(false)
const records = ref<any[]>([])
const recLoading = ref(false)

async function loadZones() {
  recZone.value = ''
  records.value = []
  if (!recAccountId.value) return
  zoneLoading.value = true
  try {
    zones.value = (await api.get(`/dns/accounts/${recAccountId.value}/zones`, { timeout: 60000 })) as any
  } catch {
    zones.value = []
  } finally {
    zoneLoading.value = false
  }
}

async function loadRecords() {
  if (!recAccountId.value || !recZone.value) return
  recLoading.value = true
  try {
    records.value = (await api.get(`/dns/accounts/${recAccountId.value}/records`, { params: { zone: recZone.value }, timeout: 60000 })) as any
  } catch {
    records.value = []
  } finally {
    recLoading.value = false
  }
}

const recDlg = ref(false)
const recSaving = ref(false)
const recForm = reactive({ id: '', sub: '', type: 'A', value: '', ttl: 600 })
const recFullName = computed(() => {
  const sub = recForm.sub.trim().replace(/\.$/, '')
  if (!recZone.value) return '—'
  if (!sub || sub === '@') return recZone.value
  return sub + '.' + recZone.value
})
const recValueHint = computed(() => {
  switch (recForm.type) {
    case 'A': return '如 1.2.3.4'
    case 'AAAA': return '如 2001:db8::1'
    case 'CNAME': return '目标域名，如 example.com'
    case 'TXT': return '文本内容'
    case 'MX': return '邮件服务器域名'
    default: return '记录值'
  }
})

function openAddRecord() {
  recForm.id = ''
  recForm.sub = ''
  recForm.type = 'A'
  recForm.value = ''
  recForm.ttl = 600
  recDlg.value = true
}

function openEditRecord(row: any) {
  recForm.id = row.id
  recForm.sub = row.name === recZone.value ? '@' : row.name.replace(new RegExp('\\.' + recZone.value.replace(/\./g, '\\.') + '$'), '')
  recForm.type = row.type
  recForm.value = row.value
  recForm.ttl = row.ttl || 600
  recDlg.value = true
}

async function saveRecord() {
  if (!recForm.value.trim()) {
    toast.warning('请填写记录值')
    return
  }
  recSaving.value = true
  try {
    const body = { zone: recZone.value, sub: recForm.sub, type: recForm.type, value: recForm.value, ttl: recForm.ttl }
    if (recForm.id) await api.put(`/dns/accounts/${recAccountId.value}/records/${encodeURIComponent(recForm.id)}`, body, { timeout: 60000 })
    else await api.post(`/dns/accounts/${recAccountId.value}/records`, body, { timeout: 60000 })
    toast.success(recForm.id ? '已更新' : '已创建')
    recDlg.value = false
    loadRecords()
    loadLogs()
  } finally {
    recSaving.value = false
  }
}

async function delRecord(row: any) {
  try {
    await confirmBox({
      title: '删除记录',
      content: `确认删除记录 ${row.name}（${row.type} → ${row.value}）？`,
      danger: true
    })
  } catch {
    return
  }
  await api.delete(`/dns/accounts/${recAccountId.value}/records/${encodeURIComponent(row.id)}`, { params: { zone: recZone.value }, timeout: 60000 })
  loadRecords()
}

// ---- 日志 ----
const logs = ref<any[]>([])
const logLoading = ref(false)

async function loadLogs() {
  logLoading.value = true
  try {
    logs.value = (await api.get('/dns/logs')) as any
  } catch {
    logs.value = []
  } finally {
    logLoading.value = false
  }
}

async function clearLogs() {
  try {
    await confirmBox({ title: '清空日志', content: '确认清空全部解析日志？', danger: true })
  } catch {
    return
  }
  await api.delete('/dns/logs')
  loadLogs()
}

onMounted(() => {
  loadProviders()
  loadAccounts()
  loadLogs()
})
</script>
