<template>
  <div class="ui-page">
    <UiPanel
      title="证书列表"
      description="ACME 证书剩余 30 天内自动续期，到期前推送告警"
      :icon="Stamp"
      flush
    >
      <template #actions>
        <UiStatusPill :label="`${certs.length} 张证书`" tone="neutral" :dot="false" mono />
        <UiStatusPill
          :label="`${expiringCount} 张即将到期`"
          :tone="expiringCount ? 'warn' : 'ok'"
          :dot="false"
          mono
        />
        <UiButton size="sm" @click="upDlg = true">上传证书</UiButton>
        <UiButton size="sm" type="primary" @click="openIssue">申请证书</UiButton>
        <UiButton size="sm" @click="load">刷新</UiButton>
      </template>

      <div v-loading="loading">
        <UiTable
          :data="certs"
          empty-title="还没有托管证书"
          empty-description="上传已有证书，或通过 Let's Encrypt 自动签发。"
        >
          <template #empty>
            <UiEmpty
              compact
              title="还没有托管证书"
              description="上传已有证书，或通过 Let's Encrypt 自动签发；ACME 证书剩余 30 天内自动续期。"
            >
              <template #action>
                <UiButton type="primary" @click="openIssue">申请证书</UiButton>
              </template>
            </UiEmpty>
          </template>

          <UiColumn prop="domain" label="主域名" min-width="170">
            <template #default="{ row }"><b class="ui-mono">{{ row.domain }}</b></template>
          </UiColumn>
          <UiColumn label="包含域名" min-width="250">
            <template #default="{ row }">
              <div class="ui-mono ui-truncate" :title="(row.domains || []).join(', ')">
                {{ (row.domains || []).join(', ') }}
              </div>
            </template>
          </UiColumn>
          <UiColumn label="到期时间" width="130">
            <template #default="{ row }"><span class="ui-mono">{{ row.not_after?.slice(0, 10) }}</span></template>
          </UiColumn>
          <UiColumn label="剩余" width="110">
            <template #default="{ row }">
              <UiStatusPill
                :label="`${row.days_left} 天`"
                :tone="row.days_left < 15 ? 'danger' : row.days_left < 30 ? 'warn' : 'ok'"
              />
            </template>
          </UiColumn>
          <UiColumn label="来源" width="100">
            <template #default="{ row }">
              <UiStatusPill
                :label="sourceLabel(row.source)"
                :tone="row.source === 'upload' ? 'neutral' : 'info'"
                :dot="false"
                mono
              />
            </template>
          </UiColumn>
          <UiColumn label="操作" width="150" align="right">
            <template #default="{ row }">
              <div class="ui-row ui-row--tight ui-row--end">
                <UiButton type="text" size="sm" @click="openDeploy(row)">部署</UiButton>
                <UiButton type="text" size="sm" class="ui-danger-text" @click="del(row)">删除</UiButton>
              </div>
            </template>
          </UiColumn>
        </UiTable>
      </div>
    </UiPanel>

    <!-- 付费证书（XinSSL 商业 SSL）：账户配置 / 产品下单 / 验证 / 导入 -->
    <PaidCertPanel />

    <!-- 申请免费证书（ACME） -->
    <UiDrawer v-model:open="issueDlg" title="申请免费证书（ACME）" wide>
      <UiForm layout="vertical" @submit.prevent>
        <UiPanel title="基本信息" dense>
          <UiFormItem label="证书 CA" :help="curCA?.doc || ''">
            <UiSelect v-model="issue.ca" :options="caOptions" />
          </UiFormItem>
          <UiFormItem label="域名 / IP">
            <UiInput
              v-model="issue.domains"
              placeholder="example.com, www.example.com 或公网 IP（如 1.2.3.4）"
              class="mono-input"
            />
          </UiFormItem>
          <UiAlert v-if="isIPCert" tone="warn">
            检测到 IP 地址：IP 证书仅 Let's Encrypt 支持，强制使用 shortlived 短有效期（约 6 天，自动续期）；仅支持
            HTTP-01（占用 80 端口）或 TLS-ALPN-01（占用 443 端口）验证，不支持 DNS
            验证；签发期间对应端口必须可达且未被占用（如 nginx 正占用请临时停用）。
          </UiAlert>
          <UiFormItem label="邮箱">
            <UiInput v-model="issue.email" placeholder="用于 ACME 账户注册" />
          </UiFormItem>
        </UiPanel>

        <UiPanel
          v-if="curCA && curCA.eab"
          :title="`EAB 外部账户绑定${curCA.eab === 'required' ? '（必填）' : '（可选）'}`"
          dense
        >
          <UiFormItem label="EAB KeyID">
            <UiInput
              v-model="issue.eab_kid"
              class="mono-input"
              :placeholder="curCA.eab === 'required' ? '必填' : '可选'"
            />
          </UiFormItem>
          <UiFormItem label="EAB HMAC Key">
            <UiInputPassword
              v-model="issue.eab_hmac"
              class="mono-input"
              :placeholder="curCA.eab === 'required' ? '必填（base64url 字符串）' : '可选'"
            />
          </UiFormItem>
        </UiPanel>

        <UiPanel title="校验方式" dense>
          <UiFormItem
            label="挑战类型"
            help="HTTP-01 需 80 端口可达；TLS-ALPN-01 需 443 端口可达（临时占用）；泛域名（*.example.com）必须使用 DNS-01"
          >
            <UiRadioGroup v-model:value="issue.challenge" button :options="challengeOptions" />
          </UiFormItem>

          <template v-if="issue.challenge === 'dns01'">
            <UiFormItem label="DNS 服务商">
              <UiSelect v-model="issue.dns_provider" :options="dnsOptions" filterable />
            </UiFormItem>
            <UiFormItem
              v-for="f in curDnsFields"
              :key="f.key"
              :label="f.required ? f.label : (f.label.includes('可选') ? f.label : f.label + '（可选）')"
            >
              <UiTextarea
                v-if="f.textarea"
                v-model="issue.dns_fields[f.key]"
                :rows="4"
                class="mono-input"
                :placeholder="f.placeholder"
              />
              <UiInputPassword
                v-else-if="f.secret"
                v-model="issue.dns_fields[f.key]"
                :placeholder="f.placeholder"
              />
              <UiInput v-else v-model="issue.dns_fields[f.key]" :placeholder="f.placeholder" />
            </UiFormItem>
          </template>

          <UiFormItem
            label="测试环境"
            :help="curCA && curCA.has_staging ? 'staging 速率限制宽松，验证流程可用后再切正式' : '该 CA 无公开测试环境'"
          >
            <UiSwitch
              v-model:checked="issue.staging"
              :disabled="!curCA || !curCA.has_staging"
              aria-label="测试环境"
            />
          </UiFormItem>
        </UiPanel>
      </UiForm>

      <template #footer>
        <UiButton @click="issueDlg = false">取消</UiButton>
        <UiButton type="primary" :loading="issuing" @click="doIssue">开始签发（最长 3 分钟）</UiButton>
      </template>
    </UiDrawer>

    <!-- 部署到网站 -->
    <UiModal v-model:open="deployDlg" :title="`部署 ${deployRow?.domain || ''} 到网站`">
      <UiForm layout="vertical" @submit.prevent>
        <UiFormItem
          label="目标网站"
          help="部署后站点将启用 HTTPS 并强制跳转；证书域名需与站点域名匹配。"
        >
          <UiSelect v-model="deploySite" :options="siteOptions" placeholder="选择目标网站" />
        </UiFormItem>
      </UiForm>
      <template #footer>
        <UiButton @click="deployDlg = false">取消</UiButton>
        <UiButton type="primary" :loading="deploying" @click="doDeploy">部署并启用 HTTPS</UiButton>
      </template>
    </UiModal>

    <!-- 上传证书 -->
    <UiModal v-model:open="upDlg" title="上传证书" wide>
      <UiAlert tone="neutral">上传后将校验证书与私钥是否配对；fullchain 与私钥需同时提供。</UiAlert>
      <UiForm layout="vertical" @submit.prevent>
        <UiFormItem label="证书 PEM">
          <UiTextarea
            v-model="up.cert"
            :rows="7"
            class="mono-input"
            placeholder="-----BEGIN CERTIFICATE-----（fullchain）"
          />
        </UiFormItem>
        <UiFormItem label="私钥 PEM">
          <UiTextarea v-model="up.key" :rows="5" class="mono-input" placeholder="-----BEGIN PRIVATE KEY-----" />
        </UiFormItem>
      </UiForm>
      <template #footer>
        <UiButton @click="upDlg = false">取消</UiButton>
        <UiButton type="primary" @click="doUpload">上传</UiButton>
      </template>
    </UiModal>
  </div>
</template>

<script setup lang="ts">
import { computed, watch, onMounted, reactive, ref } from 'vue'
import { toast, confirmBox } from '../ui/feedback'
import { Stamp } from '../ui/icons'
import api from '../api'
import PaidCertPanel from '../components/PaidCertPanel.vue'

// 来源列显示：upload（上传）/ acme（免费签发）/ xinssl（付费证书导入）
function sourceLabel(s: string): string {
  return { upload: '上传', acme: 'ACME', xinssl: '付费' }[s] || s
}

const certs = ref<any[]>([])
const loading = ref(false)
const issueDlg = ref(false)
const issuing = ref(false)
const upDlg = ref(false)
const expiringCount = computed(() => certs.value.filter((c: any) => (c.days_left ?? 999) < 30).length)

const issue = reactive({ domains: '', email: '', staging: true, ca: 'letsencrypt', eab_kid: '', eab_hmac: '', challenge: 'http01', dns_provider: 'alidns', dns_api_key: '', dns_api_secret: '', dns_fields: {} as Record<string, string> })
const dnsProviders = ref<any[]>([])
const curDnsFields = computed(() => dnsProviders.value.find((sp: any) => sp.id === issue.dns_provider)?.fields || [])

// ACME CA 列表（/certs/cas）
const cas = ref<any[]>([])
const curCA = computed(() => cas.value.find((c: any) => c.id === issue.ca))
const caOptions = computed(() => cas.value.map((c: any) => ({ value: c.id, label: c.name })))
const dnsOptions = computed(() => dnsProviders.value.map((sp: any) => ({ value: sp.id, label: sp.name })))
// IP 检测：IPv4（每段 ≤255）或 IPv6（含冒号的十六进制串）
const isIPStr = (s: string) => {
  const t = s.trim()
  if (!t) return false
  const m = t.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/)
  if (m) return m.slice(1).every((o) => Number(o) <= 255)
  return t.includes(':') && /^[0-9a-fA-F:]+$/.test(t) && t.length >= 2
}
// 标识中包含 IP（IP 证书：仅 LE、短有效期、仅 http01/tlsalpn01）
const isIPCert = computed(() => issue.domains.split(/[,;\s]+/).filter(Boolean).some(isIPStr))

// IP 证书禁用 DNS-01
const challengeOptions = computed(() => [
  { label: 'HTTP-01', value: 'http01' },
  { label: 'TLS-ALPN-01', value: 'tlsalpn01' },
  { label: 'DNS-01', value: 'dns01', disabled: isIPCert.value }
])

// 域名/IP 输入含 IP 时：强制 LE，禁用 DNS 验证
watch(isIPCert, (v) => {
  if (v) {
    issue.ca = 'letsencrypt'
    if (issue.challenge === 'dns01') issue.challenge = 'http01'
  }
})

async function loadCAs() {
  try {
    cas.value = (await api.get('/certs/cas')) as any
  } catch {
    cas.value = []
  }
}

// CA 切换：无测试环境的 CA 关闭 staging；EAB 必填 CA 清空占位
watch(() => issue.ca, () => {
  issue.dns_fields = {}
  const ca = curCA.value
  if (ca && !ca.has_staging) issue.staging = false
})

async function loadDnsProviders() {
  try {
    dnsProviders.value = (await api.get('/certs/dns-providers')) as any
  } catch {
    dnsProviders.value = []
  }
}
watch(() => issue.dns_provider, () => { issue.dns_fields = {} })

function openIssue() {
  if (!dnsProviders.value.length) loadDnsProviders()
  if (!cas.value.length) loadCAs()
  issueDlg.value = true
}

const deployDlg = ref(false)
const deployRow = ref<any>(null)
const deploySite = ref<number | null>(null)
const sites = ref<any[]>([])
const deploying = ref(false)
const siteOptions = computed(() =>
  sites.value.map((st: any) => ({ value: st.id, label: `${st.name}（${st.domains}）` }))
)

async function openDeploy(row: any) {
  deployRow.value = row
  deploySite.value = null
  try {
    sites.value = (await api.get('/sites')) as any
  } catch {
    sites.value = []
  }
  deployDlg.value = true
}

async function doDeploy() {
  if (!deploySite.value) {
    toast.warning('请选择目标网站')
    return
  }
  deploying.value = true
  try {
    const d: any = await api.post('/sites/apply-cert', { site_id: deploySite.value, cert_domain: deployRow.value.domain })
    toast.success('已部署到站点 ' + (d.site || '') + ' 并启用 HTTPS')
    deployDlg.value = false
  } finally {
    deploying.value = false
  }
}
const up = reactive({ cert: '', key: '' })

async function load() {
  loading.value = true
  try {
    certs.value = (await api.get('/certs')) as any
  } finally {
    loading.value = false
  }
}

async function doIssue() {
  if (!issue.domains || !issue.email) {
    toast.warning('请填写域名与邮箱')
    return
  }
  issuing.value = true
  try {
    await api.post('/certs/issue', {
      domains: issue.domains.split(/[,;\s]+/).filter(Boolean), email: issue.email, staging: issue.staging,
      ca: issue.ca, eab_kid: issue.eab_kid || '', eab_hmac: issue.eab_hmac || '',
      challenge: isIPCert.value && issue.challenge === 'dns01' ? 'http01' : issue.challenge
    }, { timeout: 200000 })
    toast.success('签发成功')
    issueDlg.value = false
    load()
  } finally {
    issuing.value = false
  }
}

async function doUpload() {
  if (!up.cert || !up.key) {
    toast.warning('请填写证书与私钥')
    return
  }
  await api.post('/certs/upload', { cert_pem: up.cert, key_pem: up.key })
  toast.success('已上传')
  upDlg.value = false
  up.cert = up.key = ''
  load()
}

async function del(row: any) {
  try {
    await confirmBox({
      title: '删除证书',
      content: `确认删除证书「${row.domain}」？引用它的站点需手动更换证书`,
      okText: '删除',
      cancelText: '取消',
      danger: true
    })
  } catch {
    return
  }
  await api.delete(`/certs/${row.domain}`)
  load()
}

onMounted(load)
</script>

<style scoped>
.mono-input :deep(.ui-input) {
  font-family: var(--ui-mono);
  font-size: var(--ui-fs-12);
}
/* 表格行内动作：破坏性操作仍用文本按钮，只换状态色 */
.ui-btn--text.ui-danger-text { color: var(--ui-danger); }
.ui-btn--text.ui-danger-text:hover { background: var(--ui-danger-soft); }
</style>
