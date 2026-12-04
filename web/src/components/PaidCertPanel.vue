<template>
  <div class="ui-page">
    <UiPanel
      title="付费证书"
      description="购买商业 SSL 证书（DV / OV / EV），下单扣减付费接口账户余额；签发后一键导入上方证书库并部署到网站"
      :icon="Stamp"
      flush
    >
      <template #actions>
        <UiStatusPill v-if="balanceText" :label="`余额 ${balanceText}`" tone="info" :dot="false" mono />
        <UiStatusPill :label="`${orders.length} 笔订单`" tone="neutral" :dot="false" mono />
        <UiButton size="sm" @click="loadBalance">查余额</UiButton>
        <UiButton size="sm" type="primary" @click="openProducts">申请付费证书</UiButton>
        <UiButton size="sm" @click="loadOrders">刷新</UiButton>
      </template>

      <div class="ui-panel__note">
        商业证书支持泛域名（仅 DNS 验证）；验证完成后点「触发验证」由 CA 复核签发；未签发订单取消后余额退回。
      </div>

      <div v-loading="loading">
        <UiTable
          :data="orders"
          empty-title="还没有付费证书订单"
          empty-description="点「申请付费证书」从产品目录选择套餐开始。"
        >
          <UiColumn prop="order_id" label="订单号" width="130">
            <template #default="{ row }"><b class="ui-mono">{{ row.order_id }}</b></template>
          </UiColumn>
          <UiColumn label="产品" min-width="150">
            <template #default="{ row }">
              <span>{{ row.product_name || row.product_id }}</span>
              <UiStatusPill
                v-if="row.audit_type"
                :label="row.audit_type"
                tone="info"
                :dot="false"
                mono
                style="margin-left: 6px"
              />
            </template>
          </UiColumn>
          <UiColumn label="域名" min-width="200">
            <template #default="{ row }">
              <div class="ui-mono ui-truncate" :title="parseDomains(row).join(', ')">
                {{ parseDomains(row).join(', ') }}
              </div>
            </template>
          </UiColumn>
          <UiColumn label="验证" width="80">
            <template #default="{ row }">
              <UiStatusPill :label="row.validate" tone="neutral" :dot="false" mono />
            </template>
          </UiColumn>
          <UiColumn label="状态" width="120">
            <template #default="{ row }">
              <UiStatusPill :label="row.status" :tone="statusTone(row.status)" />
            </template>
          </UiColumn>
          <UiColumn label="金额" width="90" align="right">
            <template #default="{ row }"><span class="ui-mono">{{ row.amount || '-' }}</span></template>
          </UiColumn>
          <UiColumn label="已导入" width="80">
            <template #default="{ row }">
              <UiStatusPill v-if="row.cert_dir" label="已导入" tone="ok" />
              <span v-else class="ui-muted">-</span>
            </template>
          </UiColumn>
          <UiColumn label="操作" width="270" align="right" fixed="right">
            <template #default="{ row }">
              <div class="ui-row ui-row--tight ui-row--end">
                <UiButton type="text" size="sm" @click="openChallenge(row)">验证</UiButton>
                <UiButton type="text" size="sm" @click="syncOrder(row)">同步</UiButton>
                <UiButton v-if="!row.cert_dir" type="text" size="sm" @click="importCert(row)">导入证书</UiButton>
                <UiButton v-if="row.cert_dir" type="text" size="sm" @click="downloadZip(row)">下载</UiButton>
                <UiButton
                  v-if="!isFinal(row.status)"
                  type="text"
                  size="sm"
                  class="ui-danger-text"
                  @click="cancelOrder(row)"
                >
                  取消
                </UiButton>
                <UiButton type="text" size="sm" class="ui-danger-text" @click="removeLocal(row)">删除</UiButton>
              </div>
            </template>
          </UiColumn>
        </UiTable>
      </div>
    </UiPanel>

    <!-- 产品目录 -->
    <UiDrawer v-model:open="prodDlg" title="付费证书产品目录" wide>
      <div class="ui-row">
        <UiForm layout="inline" @submit.prevent>
          <UiFormItem label="类型">
            <UiSelect v-model="prodFilter" :options="prodFilterOptions" style="width: 150px" @change="loadProducts" />
          </UiFormItem>
        </UiForm>
        <UiButton size="sm" :loading="loadingProducts" @click="loadProducts">刷新产品</UiButton>
      </div>

      <div v-loading="loadingProducts">
        <UiTable
          :data="products"
          empty-title="没有产品数据"
          empty-description="付费接口暂时不可用，请稍后重试。"
        >
          <UiColumn prop="id" label="ID" width="70">
            <template #default="{ row }"><span class="ui-mono">{{ row.id }}</span></template>
          </UiColumn>
          <UiColumn label="名称" min-width="180">
            <template #default="{ row }"><b>{{ prodField(row, 'name') }}</b></template>
          </UiColumn>
          <UiColumn label="品牌" width="110">
            <template #default="{ row }">{{ prodField(row, 'brand') || prodField(row, 'brand_key') }}</template>
          </UiColumn>
          <UiColumn label="类型" width="80">
            <template #default="{ row }">
              <UiStatusPill :label="prodField(row, 'audit_type') || '-'" tone="info" :dot="false" mono />
            </template>
          </UiColumn>
          <UiColumn label="价格" width="120" align="right">
            <template #default="{ row }"><span class="ui-mono">{{ prodField(row, 'price') || '-' }}</span></template>
          </UiColumn>
          <UiColumn label="操作" width="150" align="right">
            <template #default="{ row }">
              <div class="ui-row ui-row--tight ui-row--end">
                <UiButton type="text" size="sm" @click="quoteProduct(row)">询价</UiButton>
                <UiButton type="text" size="sm" @click="startOrder(row)">申请</UiButton>
              </div>
            </template>
          </UiColumn>
        </UiTable>
      </div>
      <div v-if="quoteText" class="ui-hint">最近询价：{{ quoteText }}</div>
    </UiDrawer>

    <!-- 申请付费证书 -->
    <UiDrawer v-model:open="orderDlg" :title="`申请付费证书${curProdName ? ' · ' + curProdName : ''}`" wide>
      <UiForm layout="vertical" @submit.prevent>
        <UiPanel title="产品与域名" dense>
          <UiFormItem label="产品">
            <UiInput :model-value="curProdName || '请从产品目录选择'" disabled />
          </UiFormItem>
          <UiFormItem
            label="域名（每行一个或逗号分隔，泛域名写 *.example.com）"
            help="通配符仅支持 DNS 验证；多域名需产品支持（SAN 数量见产品说明）。"
          >
            <UiTextarea
              v-model="orderForm.domains"
              :rows="3"
              class="mono-input"
              placeholder="example.com&#10;www.example.com"
            />
          </UiFormItem>
          <UiFormItem label="有效期（月）">
            <UiSelect v-model="orderForm.months" :options="monthOptions" style="width: 180px" />
          </UiFormItem>
          <UiFormItem
            label="验证方式"
            help="DNS：添加 TXT 记录（面板可一键写入托管解析账户）；文件：上传验证文件到网站；邮箱：接收 CA 确认邮件。泛域名必须 DNS。"
          >
            <UiRadioGroup v-model:value="orderForm.validate" button :options="validateOptions" />
          </UiFormItem>
        </UiPanel>

        <UiPanel v-if="curAuditType && curAuditType !== 'DV'" title="OV / EV 联系人与公司信息（必填）" dense>
          <div class="ui-grid ui-grid--2">
            <UiFormItem label="联系人姓名"><UiInput v-model="extra.contact_name" placeholder="张三" /></UiFormItem>
            <UiFormItem label="联系人电话"><UiInput v-model="extra.contact_phone" placeholder="手机号" /></UiFormItem>
            <UiFormItem label="联系人邮箱">
              <UiInput v-model="extra.contact_email" placeholder="name@company.com" />
            </UiFormItem>
            <UiFormItem label="公司名称"><UiInput v-model="extra.org_name" placeholder="营业执照企业全称" /></UiFormItem>
            <UiFormItem label="部门"><UiInput v-model="extra.org_unit" /></UiFormItem>
            <UiFormItem label="公司电话"><UiInput v-model="extra.org_phone" /></UiFormItem>
            <UiFormItem label="公司地址"><UiInput v-model="extra.org_address" /></UiFormItem>
            <UiFormItem label="城市"><UiInput v-model="extra.org_city" /></UiFormItem>
            <UiFormItem label="省份"><UiInput v-model="extra.org_province" /></UiFormItem>
            <UiFormItem label="国家"><UiInput v-model="extra.org_country" placeholder="CN" /></UiFormItem>
            <UiFormItem label="邮编"><UiInput v-model="extra.org_postal_code" /></UiFormItem>
          </div>
        </UiPanel>
        <UiAlert v-else tone="neutral" title="DV 证书">
          DV 证书仅需完成域名控制权验证，无需企业信息。
        </UiAlert>

        <div v-if="quoteText" class="ui-hint">询价：{{ quoteText }}</div>
      </UiForm>

      <template #footer>
        <UiButton :loading="quoting" @click="doQuote">询价</UiButton>
        <UiButton @click="orderDlg = false">取消</UiButton>
        <UiButton type="primary" :loading="submitting" @click="submitOrder">提交订单（扣余额）</UiButton>
      </template>
    </UiDrawer>

    <!-- 验证详情 -->
    <UiDrawer v-model:open="chalDlg" :title="`验证详情 · ${chalRow?.order_id || ''}`" wide>
      <template v-if="chalRow">
        <div class="ui-row">
          <UiStatusPill :label="chalRow.status" :tone="statusTone(chalRow.status)" />
          <span class="ui-hint">{{ validateLabel(chalRow.validate) }} · {{ parseDomains(chalRow).join(', ') }}</span>
        </div>

        <template v-if="chalRow.validate === 'dns'">
          <UiPanel title="DNS 记录（到域名解析处添加 TXT）" flush>
            <div v-loading="chalLoading">
              <UiTable
                :data="dnsRecords"
                empty-title="暂无 DNS 验证记录"
                empty-description="点「刷新挑战」从 XinSSL 获取最新验证数据。"
              >
                <UiColumn label="主机记录" min-width="220">
                  <template #default="{ row }"><span class="ui-mono">{{ row.host }}</span></template>
                </UiColumn>
                <UiColumn label="记录值" min-width="260">
                  <template #default="{ row }">
                    <div class="ui-mono ui-truncate" :title="row.value">{{ row.value }}</div>
                  </template>
                </UiColumn>
                <UiColumn label="操作" width="130" align="right">
                  <template #default="{ row }">
                    <UiButton type="text" size="sm" :loading="writing === row.host" @click="writeDNS(row)">
                      写入 DNS
                    </UiButton>
                  </template>
                </UiColumn>
              </UiTable>
            </div>
            <template #footer>
              <span class="ui-hint">
                「写入 DNS」自动匹配「域名解析」模块中托管该域名的账户并创建 TXT 记录（TTL 600）；也可自行到服务商控制台添加。
              </span>
            </template>
          </UiPanel>
        </template>

        <template v-else-if="chalRow.validate === 'email'">
          <UiPanel title="邮箱验证" dense>
            <UiForm layout="inline" @submit.prevent>
              <UiFormItem label="主域名">
                <UiInput v-model="emailDomain" placeholder="example.com" style="width: 220px" />
              </UiFormItem>
              <UiButton size="sm" @click="loadEmails">查可用邮箱</UiButton>
            </UiForm>
            <div v-if="emailList.length" class="ui-hint">
              CA 认可的管理员邮箱后缀：{{ emailList.join('、') }}
            </div>
            <UiForm layout="inline" @submit.prevent>
              <UiFormItem label="邮箱后缀">
                <UiSelect
                  v-model="emailSuffix"
                  :options="emailOptions"
                  clearable
                  placeholder="选择或输入"
                  style="width: 240px"
                />
              </UiFormItem>
              <UiButton size="sm" :loading="resending" @click="resendEmail">重发邮件</UiButton>
              <UiButton size="sm" @click="changeWay('dns')">改为 DNS 验证</UiButton>
              <UiButton size="sm" @click="changeWay('file')">改为文件验证</UiButton>
            </UiForm>
            <p class="ui-hint">
              CA 会向 admin@/administrator@/webmaster@ 等管理员邮箱发送确认邮件，点击邮件内链接完成验证。
            </p>
          </UiPanel>
        </template>

        <template v-else>
          <UiPanel title="文件验证" dense>
            <UiAlert tone="info">
              将 CA 给定的验证文件上传到站点指定路径（通常为 <code>/.well-known/pki-validation/</code>
              目录），保证可通过 HTTP 访问后点「触发验证」。
            </UiAlert>
            <UiCodeBlock :content="JSON.stringify(chalData, null, 2)" label="challenge.json" empty-text="暂无数据" />
          </UiPanel>
        </template>

        <UiPanel
          v-if="chalRow.validate !== 'file' && rawChal"
          title="原始挑战数据"
          dense
        >
          <UiCodeBlock :content="rawChal" label="raw.json" empty-text="暂无数据" />
        </UiPanel>
      </template>

      <template #footer>
        <template v-if="chalRow">
          <UiButton size="sm" :loading="chalLoading" @click="refreshChallenge">刷新挑战</UiButton>
          <UiButton size="sm" :loading="syncing" @click="syncOrder(chalRow, true)">同步状态</UiButton>
          <UiButton size="sm" type="primary" :loading="verifying" @click="verifyOrder">
            验证完成，触发签发
          </UiButton>
        </template>
      </template>
    </UiDrawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { toast, confirmBox } from '../ui/feedback'
import { Stamp } from '../ui/icons'
import api from '../api'

type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

// ---- 余额（付费接口内置密钥，无需前端配置） ----
const balanceText = ref('')

async function loadBalance() {
  try {
    const d: any = await api.get('/paidcert/balance')
    balanceText.value = extractBalance(d)
  } catch { balanceText.value = '' }
}

function extractBalance(d: any): string {
  if (d == null) return ''
  if (typeof d === 'number') return String(d)
  if (typeof d === 'string') return d
  if (typeof d === 'object') {
    for (const k of ['balance', 'available', 'amount', 'money', 'credit', 'total']) {
      if (d[k] != null && typeof d[k] !== 'object') return `${d[k]}${d.currency ? ' ' + d.currency : ''}`
    }
    return JSON.stringify(d)
  }
  return ''
}

// ---- 订单列表 ----
const orders = ref<any[]>([])
const loading = ref(false)

async function loadOrders() {
  loading.value = true
  try {
    orders.value = (await api.get('/paidcert/orders')) as any
  } finally {
    loading.value = false
  }
}

function parseDomains(row: any): string[] {
  try {
    const arr = JSON.parse(row.domains || '[]')
    return Array.isArray(arr) ? arr : []
  } catch { return [] }
}

function statusTone(status: string): Tone {
  const s = (status || '').toLowerCase()
  if (['issued', 'complete', 'completed', 'active', 'success'].includes(s)) return 'ok'
  if (['failed', 'rejected', 'expired', 'cancelled', 'canceled', 'refund', 'refunded'].includes(s)) return 'danger'
  if (['pending', 'pending_validation', 'validating', 'processing', 'paid'].includes(s)) return 'warn'
  return 'info'
}

function isFinal(status: string): boolean {
  const s = (status || '').toLowerCase()
  return ['issued', 'complete', 'completed', 'active', 'success', 'failed', 'rejected', 'expired', 'cancelled', 'canceled', 'refund', 'refunded'].includes(s)
}

function validateLabel(v: string): string {
  return { dns: 'DNS 验证', file: '文件验证', email: '邮箱验证' }[v] || v
}

async function syncOrder(row: any, inDrawer = false) {
  syncing.value = true
  try {
    const d: any = await api.post(`/paidcert/orders/${row.id}/sync`)
    Object.assign(row, d.order)
    if (inDrawer && chalRow.value?.id === row.id) chalRow.value = { ...chalRow.value, ...d.order }
    if (isIssued(row.status)) toast.success(`订单 ${row.order_id} 已签发` + (row.cert_dir ? '，证书已导入托管库' : '，可点「导入证书」入库'))
  } finally {
    syncing.value = false
  }
}

function isIssued(status: string): boolean {
  return ['issued', 'complete', 'completed', 'active', 'success'].includes((status || '').toLowerCase())
}

async function importCert(row: any) {
  const d: any = await api.post(`/paidcert/orders/${row.id}/import`)
  Object.assign(row, d.order)
  toast.success(`证书已导入托管库（${d.dir}），可在上方证书列表部署到网站`)
  loadOrders()
}

async function downloadZip(row: any) {
  try {
    const blob: any = await api.get(`/paidcert/orders/${row.id}/download`, { responseType: 'blob' })
    if (blob instanceof Blob && blob.type.includes('json')) {
      const text = await blob.text()
      toast.error('下载失败：' + (text.slice(0, 120) || '响应异常'))
      return
    }
    const b = blob instanceof Blob ? blob : new Blob([blob], { type: 'application/zip' })
    const url = URL.createObjectURL(b)
    const a = document.createElement('a')
    a.href = url
    a.download = `xinssl-${row.order_id}.zip`
    a.click()
    URL.revokeObjectURL(url)
  } catch {
    toast.error('下载失败')
  }
}

async function cancelOrder(row: any) {
  try {
    await confirmBox({
      title: '取消订单',
      content: `确认取消订单「${row.order_id}」？未签发订单取消后余额退回`,
      okText: '取消订单',
      cancelText: '返回',
      danger: true
    })
  } catch { return }
  await api.post(`/paidcert/orders/${row.id}/cancel`)
  toast.success('已提交取消')
  loadOrders()
}

async function removeLocal(row: any) {
  try {
    await confirmBox({
      title: '删除记录',
      content: `仅删除本地订单记录「${row.order_id}」，不影响 XinSSL 账户`,
      okText: '删除',
      cancelText: '取消',
      danger: true
    })
  } catch { return }
  await api.delete(`/paidcert/orders/${row.id}`)
  loadOrders()
}

// ---- 产品目录 ----
const prodDlg = ref(false)
const prodFilter = ref('')
const products = ref<any[]>([])
const loadingProducts = ref(false)
const quoteText = ref('')

const prodFilterOptions = [
  { value: '', label: '全部' },
  { value: 'DV', label: 'DV（域名型）' },
  { value: 'OV', label: 'OV（企业型）' },
  { value: 'EV', label: 'EV（增强型）' }
]

function openProducts() {
  prodDlg.value = true
  if (!products.value.length) loadProducts()
}

async function loadProducts() {
  loadingProducts.value = true
  try {
    // 上游 page_size 上限 50，分页拉全
    const pageSize = 50
    const all: any[] = []
    for (let page = 1; page <= 10; page++) {
      const q: any = { page, page_size: pageSize }
      if (prodFilter.value) q.audit_type = prodFilter.value
      const d: any = await api.get('/paidcert/products', { params: q })
      const list = extractList(d)
      all.push(...list)
      if (list.length < pageSize) break
    }
    products.value = all
  } catch {
    products.value = []
  } finally {
    loadingProducts.value = false
  }
}

function extractList(d: any): any[] {
  if (Array.isArray(d)) return d
  if (d && typeof d === 'object') {
    for (const k of ['list', 'items', 'data', 'products', 'rows']) {
      if (Array.isArray(d[k])) return d[k]
    }
  }
  return []
}

function prodField(row: any, kind: string): string {
  const keys: Record<string, string[]> = {
    name: ['name', 'title', 'product_name', 'brand_name'],
    brand: ['brand', 'brand_name'],
    brand_key: ['brand_key'],
    audit_type: ['audit_type', 'type', 'dv_type'],
    price: ['price', 'sale_price', 'amount', 'current_price'],
  }
  for (const k of keys[kind] || []) {
    if (row[k] != null && typeof row[k] !== 'object') return String(row[k])
  }
  return ''
}

async function quoteProduct(row: any) {
  const domains = parseDomainsOfInput(orderForm.domains)
  if (!domains.length) {
    toast.warning('请先在申请抽屉填写域名，或直接点「申请」')
    prodDlg.value = false
    startOrder(row)
    return
  }
  const d: any = await api.post('/paidcert/quote', { product_id: row.id, domains, months: orderForm.months })
  quoteText.value = summarizeQuote(row, d)
}

function summarizeQuote(row: any, d: any): string {
  const base = `${row.name || row.id} · ${orderForm.months} 个月`
  if (d == null) return base
  if (typeof d === 'object' && !Array.isArray(d)) {
    for (const k of ['amount', 'total', 'price', 'total_price', 'pay']) {
      if (d[k] != null && typeof d[k] !== 'object') return `${base} = ${d[k]}${d.currency ? ' ' + d.currency : ''}`
    }
  }
  return `${base} → ${JSON.stringify(d)}`
}

// ---- 申请付费证书 ----
const orderDlg = ref(false)
const submitting = ref(false)
const quoting = ref(false)
const curProd = ref<any>(null)
const orderForm = reactive({ domains: '', months: 12, validate: 'dns' })
const extra = reactive<Record<string, string>>({
  contact_name: '', contact_phone: '', contact_email: '',
  org_name: '', org_unit: '', org_phone: '', org_address: '', org_city: '', org_province: '', org_country: 'CN', org_postal_code: '',
})
const curProdName = computed(() => (curProd.value ? prodField(curProd.value, 'name') || `#${curProd.value.id}` : ''))
const curAuditType = computed(() => (prodField(curProd.value || {}, 'audit_type') || 'DV').toUpperCase())

const monthOptions = [1, 3, 6, 12, 24, 36].map((mo) => ({ value: mo, label: `${mo} 个月` }))
const validateOptions = [
  { value: 'dns', label: 'DNS' },
  { value: 'file', label: '文件' },
  { value: 'email', label: '邮箱' }
]

function startOrder(row: any) {
  curProd.value = row
  orderDlg.value = true
}

function parseDomainsOfInput(s: string): string[] {
  return s.split(/[,;\n\s]+/).map((x) => x.trim()).filter(Boolean)
}

async function doQuote() {
  if (!curProd.value) { toast.warning('请先选择产品'); return }
  const domains = parseDomainsOfInput(orderForm.domains)
  if (!domains.length) { toast.warning('请填写域名'); return }
  quoting.value = true
  try {
    const d: any = await api.post('/paidcert/quote', { product_id: curProd.value.id, domains, months: orderForm.months })
    quoteText.value = summarizeQuote(curProd.value, d)
  } finally {
    quoting.value = false
  }
}

async function submitOrder() {
  if (!curProd.value) { toast.warning('请先选择产品'); return }
  const domains = parseDomainsOfInput(orderForm.domains)
  if (!domains.length) { toast.warning('请填写域名'); return }
  if (domains.some((d) => d.startsWith('*')) && orderForm.validate !== 'dns') {
    toast.warning('泛域名仅支持 DNS 验证')
    return
  }
  if (curAuditType.value !== 'DV') {
    const missing: string[] = []
    if (!extra.contact_name) missing.push('联系人姓名')
    if (!extra.contact_phone) missing.push('联系人电话')
    if (!extra.contact_email) missing.push('联系人邮箱')
    if (!extra.org_name) missing.push('公司名称')
    if (missing.length) {
      toast.warning('OV/EV 证书需要填写：' + missing.join('、'))
      return
    }
  }
  submitting.value = true
  try {
    const ex: Record<string, any> = { ...extra }
    for (const k of Object.keys(ex)) if (!ex[k]) delete ex[k]
    const d: any = await api.post('/paidcert/orders', {
      product_id: curProd.value.id,
      product_name: prodField(curProd.value, 'name'),
      brand: prodField(curProd.value, 'brand'),
      audit_type: curAuditType.value,
      domains, validate: orderForm.validate, months: orderForm.months, extra: ex,
    }, { timeout: 60000 })
    toast.success(`下单成功：${d.order?.order_id || ''}，请在订单列表完成验证`)
    orderDlg.value = false
    loadOrders()
  } finally {
    submitting.value = false
  }
}

// ---- 验证详情 ----
const chalDlg = ref(false)
const chalRow = ref<any>(null)
const chalData = ref<any>(null)
const rawChal = ref('')
const chalLoading = ref(false)
const verifying = ref(false)
const syncing = ref(false)
const writing = ref('')
const emailDomain = ref('')
const emailList = ref<string[]>([])
const emailSuffix = ref('')
const resending = ref(false)
const dnsRecords = ref<{ host: string; value: string }[]>([])

const emailOptions = computed(() => emailList.value.map((e) => ({ value: e, label: e })))

async function openChallenge(row: any) {
  chalRow.value = row
  chalDlg.value = true
  await refreshChallenge()
}

async function refreshChallenge() {
  if (!chalRow.value) return
  chalLoading.value = true
  try {
    const d: any = await api.get(`/paidcert/orders/${chalRow.value.id}/challenge`)
    chalData.value = d
    rawChal.value = JSON.stringify(d, null, 2)
    dnsRecords.value = walkRecords(d)
    const doms = parseDomains(chalRow.value)
    if (!emailDomain.value && doms.length) emailDomain.value = doms[0].replace('*.', '')
  } finally {
    chalLoading.value = false
  }
}

// 从任意结构的挑战数据中提取 DNS 验证记录（host/value）
function walkRecords(node: any, out: { host: string; value: string }[] = [], depth = 0): { host: string; value: string }[] {
  if (!node || depth > 6 || typeof node !== 'object') return out
  if (Array.isArray(node)) {
    node.forEach((n) => walkRecords(n, out, depth + 1))
    return out
  }
  const host = node.host || node.dns_host || node.record_host || node.record || node.name || node.sub_domain || node.subdomain
  const value = node.value || node.dns_value || node.record_value || node.txt_value || node.txt
  if (typeof host === 'string' && typeof value === 'string' && host && value && value.length < 400) {
    out.push({ host, value })
    return out
  }
  Object.values(node).forEach((n) => walkRecords(n, out, depth + 1))
  return out
}

async function writeDNS(rec: { host: string; value: string }) {
  writing.value = rec.host
  try {
    const d: any = await api.post(`/paidcert/orders/${chalRow.value.id}/dns-record`, { host: rec.host, value: rec.value })
    toast.success(`已写入 TXT：${d.host} → ${d.zone}${d.sub ? '（子域 ' + d.sub + '）' : ''}，等待生效后点「触发验证」`)
  } finally {
    writing.value = ''
  }
}

async function verifyOrder() {
  if (!chalRow.value) return
  verifying.value = true
  try {
    const d: any = await api.post(`/paidcert/orders/${chalRow.value.id}/verify`)
    if (d.order) Object.assign(chalRow.value, d.order)
    toast.success('已提交 CA 复核，请稍后点「同步状态」查看签发结果')
    loadOrders()
  } finally {
    verifying.value = false
  }
}

async function loadEmails() {
  if (!emailDomain.value) { toast.warning('请填写主域名'); return }
  const d: any = await api.get('/paidcert/domain-emails', { params: { domain: emailDomain.value } })
  emailList.value = extractEmails(d)
  if (!emailList.value.length) toast.info('上游未返回可用邮箱列表，请参考原始数据')
}

function extractEmails(d: any): string[] {
  const out: string[] = []
  const walk = (n: any, depth: number) => {
    if (!n || depth > 6) return
    if (typeof n === 'string') {
      if (n.includes('@') && n.includes('.')) out.push(n)
      return
    }
    if (Array.isArray(n)) { n.forEach((x) => walk(x, depth + 1)); return }
    if (typeof n === 'object') {
      for (const k of ['emails', 'email_suffix', 'suffixes', 'suffix', 'list', 'items', 'data']) {
        if (n[k] != null) walk(n[k], depth + 1)
      }
      Object.values(n).forEach((x) => walk(x, depth + 1))
    }
  }
  walk(d, 0)
  return [...new Set(out)]
}

async function resendEmail() {
  resending.value = true
  try {
    await api.post(`/paidcert/orders/${chalRow.value.id}/resend-email`, { email_suffix: emailSuffix.value || '' })
    toast.success('已请求重发验证邮件')
  } finally {
    resending.value = false
  }
}

async function changeWay(v: string) {
  await api.post(`/paidcert/orders/${chalRow.value.id}/check-way`, { validate: v })
  toast.success(`已切换为${validateLabel(v)}，请刷新挑战获取新验证数据`)
  chalRow.value.validate = v
  refreshChallenge()
}

onMounted(() => {
  loadOrders()
  loadBalance()
})
</script>

<style scoped>
.ui-panel__note {
  padding: 8px var(--ui-s4);
  border-bottom: 1px solid var(--ui-line);
  font-size: var(--ui-fs-12);
  color: var(--ui-ink-3);
  line-height: 1.65;
}
.mono-input :deep(.ui-input) {
  font-family: var(--ui-mono);
  font-size: var(--ui-fs-12);
}
/* 表格行内动作：破坏性操作仍用文本按钮，只换状态色 */
.ui-btn--text.ui-danger-text { color: var(--ui-danger); }
.ui-btn--text.ui-danger-text:hover { background: var(--ui-danger-soft); }
</style>
