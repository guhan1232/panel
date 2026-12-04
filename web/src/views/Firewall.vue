<template>
  <div class="ui-page">
    <UiPanel
      title="防火墙状态"
      description="统一抽象 ufw 与 firewalld，规则由面板托管（导入/导出/同步）"
      :icon="Shield"
    >
      <template #actions>
        <template v-if="fw.tool !== 'none'">
          <UiStatusPill :label="`${rules.length} 条规则`" tone="neutral" :dot="false" mono />
          <UiStatusPill
            :label="fw.anti_scan ? '防扫描已开启' : '防扫描已关闭'"
            :tone="fw.anti_scan ? 'ok' : 'neutral'"
          />
        </template>
      </template>

      <!-- 控制条：状态 + 启用开关 + 更多操作 -->
      <div class="ui-row ui-row--between">
        <div class="ui-row">
          <UiStatusPill
            :label="toolLabel"
            :tone="fw.tool === 'none' ? 'danger' : fw.enabled ? 'ok' : 'warn'"
            :pulse="!!fw.enabled"
          />
          <UiSwitch
            v-if="fw.tool !== 'none'"
            v-model:checked="fw.enabled"
            aria-label="启用防火墙"
            @change="switchFw"
          />
          <span v-if="backendNote" class="ui-hint">{{ backendNote }}</span>
        </div>

        <div class="ui-row ui-row--tight">
          <template v-if="fw.tool !== 'none'">
            <UiDropdown placement="bottomRight">
              <UiButton size="sm">
                更多<ArrowDown />
              </UiButton>
              <template #overlay>
                <UiMenu>
                  <UiMenuItem @click="importDlg = true">导入规则</UiMenuItem>
                  <UiMenuItem @click="exportRules">导出规则</UiMenuItem>
                  <UiMenuItem :disabled="syncing" @click="syncRules">同步规则</UiMenuItem>
                  <UiMenuDivider />
                  <UiMenuItem @click="toggleAntiScan">
                    {{ fw.anti_scan ? '关闭端口防扫描' : '开启端口防扫描' }}
                  </UiMenuItem>
                </UiMenu>
              </template>
            </UiDropdown>
            <UiButton type="primary" size="sm" @click="openAdd">添加端口规则</UiButton>
          </template>
          <UiButton size="sm" :icon="Reload" @click="load">刷新</UiButton>
        </div>
      </div>

      <!-- 未安装引导 -->
      <UiAlert v-if="fw.tool === 'none'" tone="warn" title="未检测到受支持的防火墙">
        {{ fw.message || '当前系统未检测到 ufw 或 firewalld。' }}
        <div class="ui-row ui-mt-4">
          <UiButton type="primary" :loading="installing" @click="installFw">
            一键安装防火墙（默认安装）
          </UiButton>
        </div>
        <p class="ui-hint ui-mt-2">
          自动识别发行版：Debian/Ubuntu 安装 ufw，RHEL 系安装 firewalld。启用前会自动放行 SSH(22/tcp) 与面板端口，防止锁死远程访问。
        </p>
      </UiAlert>

      <!-- 规则管理 -->
      <template v-else>
        <UiAlert tone="warn">
          移除 SSH 或面板端口的放行规则可能导致失去远程访问，请谨慎操作。
        </UiAlert>

        <UiTable
          :data="rules"
          v-loading="loading"
          empty-title="暂无端口规则"
          empty-description="点击「添加端口规则」创建第一条规则。"
        >
          <template #empty>
            <UiEmpty
              compact
              title="暂无端口规则"
              description="点击「添加端口规则」创建第一条规则；启用前会自动放行 SSH 与面板端口，防止锁死远程访问。"
            >
              <template #action>
                <UiButton type="primary" size="sm" @click="openAdd">添加端口规则</UiButton>
              </template>
            </UiEmpty>
          </template>

          <UiColumn label="协议" width="90">
            <template #default="{ row }">
              <span class="ui-mono">{{ row.protocol.toUpperCase() }}</span>
            </template>
          </UiColumn>
          <UiColumn label="端口" min-width="150">
            <template #default="{ row }"><b class="ui-mono">{{ row.ports }}</b></template>
          </UiColumn>
          <UiColumn label="来源" min-width="150">
            <template #default="{ row }">
              <span class="ui-mono">{{ row.source || '所有IP' }}</span>
            </template>
          </UiColumn>
          <UiColumn label="策略" width="100">
            <template #default="{ row }">
              <UiStatusPill
                :label="row.action === 'accept' ? '放行' : '阻止'"
                :tone="row.action === 'accept' ? 'ok' : 'danger'"
                :dot="false"
              />
            </template>
          </UiColumn>
          <UiColumn label="方向" width="90">
            <template #default="{ row }">{{ row.direction === 'out' ? '出站' : '入站' }}</template>
          </UiColumn>
          <UiColumn label="备注" min-width="180">
            <template #default="{ row }">
              <span class="ui-muted">{{ row.remark || '-' }}</span>
              <UiChip v-if="row.auto" class="rule-auto">系统</UiChip>
            </template>
          </UiColumn>
          <UiColumn label="操作" width="72" align="right" fixed="right">
            <template #default="{ row }">
              <UiButton type="text" size="sm" class="ui-danger-text" @click="delRule(row)">删除</UiButton>
            </template>
          </UiColumn>
        </UiTable>
      </template>
    </UiPanel>

    <!-- 添加端口规则 -->
    <UiDrawer v-model:open="addDlg" title="添加端口规则" :width="680">
      <UiForm layout="vertical">
        <UiFormItem label="协议">
          <UiRadioGroup v-model:value="form.protocol" button :options="protocolOptions" />
        </UiFormItem>

        <UiFormItem label="端口" required :error="errors.ports">
          <UiInput
            v-model="form.ports"
            placeholder="请输入端口，如 80 或 80,88,90-99"
            :error="!!errors.ports"
          />
        </UiFormItem>

        <UiFormItem label="来源" :error="errors.source">
          <UiSelect v-model="form.sourceMode" :options="sourceModeOptions" />
          <UiInput
            v-if="form.sourceMode === 'custom'"
            v-model="form.source"
            class="ui-mt-2"
            placeholder="如 10.0.0.1 或 192.168.1.0/24"
            :error="!!errors.source"
          />
        </UiFormItem>

        <UiFormItem label="策略">
          <UiRadioGroup v-model:value="form.action" button :options="actionOptions" />
        </UiFormItem>

        <UiFormItem label="方向">
          <UiSelect v-model="form.direction" :options="directionOptions" />
        </UiFormItem>

        <UiFormItem label="备注">
          <UiInput v-model="form.remark" placeholder="请填写备注，可为空" />
        </UiFormItem>
      </UiForm>

      <div class="ui-col ui-col--tight">
        <p class="ui-hint">支持添加多个端口，如 <code class="ui-kbd">80,88</code></p>
        <p class="ui-hint">支持添加多个端口范围，如 <code class="ui-kbd">80,88,90-99,110-120</code></p>
        <p class="ui-hint">默认配置下防火墙无法管理 Docker 容器端口</p>
        <p class="ui-hint">此操作将重载防火墙，未持久化的 iptables 规则会清空，请先备份保存</p>
      </div>

      <template #footer>
        <UiButton @click="addDlg = false">取消</UiButton>
        <UiButton type="primary" @click="submitAdd">确定</UiButton>
      </template>
    </UiDrawer>

    <!-- 导入规则 -->
    <UiModal
      v-model:open="importDlg"
      title="导入规则（JSON）"
      :width="680"
      ok-text="导入"
      cancel-text="取消"
      @ok="doImport"
    >
      <p class="ui-hint">
        粘贴「导出规则」生成的 JSON 数组，或自行按字段构造：protocol / ports / source / action(accept|deny) / direction(in|out) / remark。
      </p>
      <UiTextarea
        v-model="importText"
        :rows="10"
        class="ui-mono"
        placeholder='[{"protocol":"tcp","ports":"80,443","source":"","action":"accept","direction":"in","remark":"web"}]'
      />
    </UiModal>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import api from '../api'
import { toast, confirmBox } from '../ui/feedback'
import { ArrowDown, Reload, Shield } from '../ui/icons'

const fw = ref<any>({ tool: 'none', enabled: false, anti_scan: false, ports: [], message: '' })
const rules = ref<any[]>([])
const loading = ref(false)
const installing = ref(false)
const syncing = ref(false)

const addDlg = ref(false)
const form = reactive({ protocol: 'tcp', ports: '', sourceMode: 'all', source: '', action: 'accept', direction: 'in', remark: '' })
const errors = reactive({ ports: '', source: '' })
const importDlg = ref(false)
const importText = ref('')

const protocolOptions = [
  { label: 'TCP', value: 'tcp' },
  { label: 'UDP', value: 'udp' }
]
const actionOptions = [
  { label: '放行', value: 'accept' },
  { label: '阻止', value: 'deny' }
]
const sourceModeOptions = [
  { label: '所有IP', value: 'all' },
  { label: '指定IP/网段', value: 'custom' }
]
const directionOptions = [
  { label: '入站(默认)', value: 'in' },
  { label: '出站', value: 'out' }
]

const toolLabel = computed(() => {
  if (fw.value.tool === 'none') return '未检测到防火墙'
  if (fw.value.tool === 'firewalld') return fw.value.enabled ? 'firewalld 运行中' : 'firewalld 未运行'
  return fw.value.enabled ? 'ufw 已启用' : 'ufw 未启用'
})

const backendNote = computed(() =>
  fw.value.tool === 'ufw'
    ? 'ufw（Debian/Ubuntu）'
    : fw.value.tool === 'firewalld'
      ? 'firewalld（RHEL）'
      : fw.value.message || ''
)

async function load() {
  loading.value = true
  try {
    fw.value = { ...fw.value, ...(await api.get('/firewall/status')) }
    if (fw.value.tool !== 'none') {
      rules.value = (await api.get('/firewall/rules')) as any
    }
  } finally {
    loading.value = false
  }
}

function openAdd() {
  Object.assign(form, { protocol: 'tcp', ports: '', sourceMode: 'all', source: '', action: 'accept', direction: 'in', remark: '' })
  errors.ports = ''
  errors.source = ''
  addDlg.value = true
}

async function submitAdd() {
  errors.ports = ''
  errors.source = ''
  if (!form.ports.trim()) {
    errors.ports = '请输入端口'
    toast.warning('请输入端口')
    return
  }
  if (form.sourceMode === 'custom' && !form.source.trim()) {
    errors.source = '请填写来源 IP/网段'
    toast.warning('请填写来源 IP/网段')
    return
  }
  await api.post('/firewall/rule', {
    protocol: form.protocol,
    ports: form.ports.trim(),
    source: form.sourceMode === 'custom' ? form.source.trim() : '',
    action: form.action,
    direction: form.direction,
    remark: form.remark.trim()
  })
  toast.success('规则已添加并生效')
  addDlg.value = false
  load()
}

async function delRule(row: any) {
  try {
    await confirmBox({
      title: '删除规则',
      content: `确认删除规则「${row.protocol.toUpperCase()} ${row.ports}」？`,
      okText: '删除',
      cancelText: '取消',
      danger: true
    })
  } catch {
    return
  }
  await api.delete('/firewall/rule/' + row.id)
  toast.success('已删除')
  load()
}

async function doImport() {
  let list: any
  try {
    list = JSON.parse(importText.value)
  } catch {
    toast.warning('JSON 格式不正确')
    return
  }
  if (!Array.isArray(list) || !list.length) {
    toast.warning('内容应为非空 JSON 数组')
    return
  }
  const r: any = await api.post('/firewall/rules/import', { rules: list }, { timeout: 300000 })
  toast.success(r?.message || '导入完成')
  importDlg.value = false
  importText.value = ''
  load()
}

function exportRules() {
  const blob = new Blob([JSON.stringify(rules.value.map((r: any) => ({
    protocol: r.protocol, ports: r.ports, source: r.source, action: r.action, direction: r.direction, remark: r.remark
  })), null, 2)], { type: 'application/json' })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = 'hanyuxin-firewall-rules.json'
  a.click()
  URL.revokeObjectURL(a.href)
}

async function syncRules() {
  try {
    await confirmBox({
      title: '同步规则',
      content: '将面板托管的全部规则重新下发到防火墙（防自锁端口自动保留），继续？',
      okText: '同步',
      cancelText: '取消'
    })
  } catch {
    return
  }
  syncing.value = true
  try {
    const r: any = await api.post('/firewall/sync', {}, { timeout: 600000 })
    toast.success(r?.message || '同步完成')
    load()
  } finally {
    syncing.value = false
  }
}

async function toggleAntiScan() {
  const enable = !fw.value.anti_scan
  const r: any = await api.post('/firewall/anti-scan', { enabled: enable }, { timeout: 300000 })
  toast.success(r?.message || (enable ? '防扫描已开启' : '防扫描已关闭'))
  load()
}

async function switchFw() {
  await api.post('/firewall/switch', { enabled: fw.value.enabled })
  toast.success(fw.value.enabled ? '防火墙已启用' : '防火墙已关闭')
}

async function installFw() {
  installing.value = true
  try {
    const r: any = await api.post('/firewall/install', {}, { timeout: 620000 })
    toast.success(r?.message || '安装完成')
    await load()
  } finally {
    installing.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.rule-auto {
  margin-left: 6px;
}
</style>
