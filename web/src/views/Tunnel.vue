<template>
  <div class="wm-page tunnel-page">
    <WmSectionCard title="隧道穿透" description="ReTunnel 专属管理：本面板配套内网穿透工具（cnb.cool/hanyuxin/ReTunnel，mTLS + QUIC），一键安装、签发客户端（注册码/配对包）、隧道管理与配置编辑；同时兼容扫描 FRP 等第三方穿透工具。">
      <template #actions>
        <a-button size="small" type="primary" ghost :loading="scanning" @click="scan"><ReloadOutlined />重新扫描</a-button>
      </template>
      <template #note>
        <a href="https://cnb.cool/hanyuxin/ReTunnel" target="_blank" rel="noopener" class="tunnel-repo-link">仓库: cnb.cool/hanyuxin/ReTunnel <ExportOutlined /></a>
      </template>

      <!-- ReTunnel 专属安装区 -->
      <div class="tunnel-rt-hero">
        <div class="tunnel-rt-hero__head">
          <div class="tunnel-rt-logo">RT</div>
          <div>
            <div class="tunnel-rt-title">ReTunnel 内网穿透</div>
            <div class="tunnel-rt-sub">服务端 rtps（桥接 :7000 / QUIC :7001 / Web 管理本机 :7500）· 客户端 rtcp（无身份时自动起 127.0.0.1:8800 引导页）</div>
          </div>
        </div>
        <div class="tunnel-rt-actions">
          <a-button v-if="!installed('retunnel-server')" type="primary" @click="openInstall('retunnel-server')"><PlusOutlined />安装服务端</a-button>
          <a-tag v-else color="success">服务端已安装</a-tag>
          <a-button v-if="!installed('retunnel-client')" @click="openInstall('retunnel-client')"><PlusOutlined />安装客户端</a-button>
          <a-tag v-else color="success">客户端已安装</a-tag>
        </div>
      </div>

      <WmToolbar>
        <a-segmented v-model:value="sourceFilter" size="small" :options="sourceOptions" />
        <template #note>共 {{ items.length }} 个实例 · 上次扫描 {{ scannedAtStr }}</template>
      </WmToolbar>

      <WmTable :data="filtered" v-loading="scanning" size="small" max-height="640" empty-title="未发现隧道穿透工具" empty-description="安装 ReTunnel 或 FRP 后点击重新扫描。">
        <WmColumn label="工具" min-width="190">
          <template #default="{ row }">
            <b>{{ row.tool_name }}</b>
            <a-tag v-if="row.primary" color="cyan" style="margin-left:6px">专属</a-tag>
          </template>
        </WmColumn>
        <WmColumn prop="name" label="实例" min-width="200"><template #default="{ row }"><span class="wm-mono">{{ row.name }}</span></template></WmColumn>
        <WmColumn label="来源" width="120">
          <template #default="{ row }"><WmStatusPill :label="sourceLabel(row.source)" :tone="sourceTone(row.source)" :dot="false" outline /></template>
        </WmColumn>
        <WmColumn label="状态" width="150">
          <template #default="{ row }"><WmStatusPill :label="row.status || '未知'" :tone="statusTone(row.status)" /></template>
        </WmColumn>
        <WmColumn label="配置文件" min-width="220">
          <template #default="{ row }">
            <span v-if="row.config_files.length" class="wm-mono wm-truncate">{{ (row.config_files || []).join('、') }}</span>
            <span v-else class="wm-text-muted">未找到</span>
          </template>
        </WmColumn>
        <WmColumn label="操作" width="320" fixed="right">
          <template #default="{ row }">
            <a-button v-if="row.tool === 'retunnel-server' || row.tool === 'retunnel-client'" type="link" size="small" @click="openManage(row)">管理</a-button>
            <a-button type="link" size="small" :disabled="!(row.config_files || []).length" @click="openEdit(row, row.config_files[0])">编辑配置</a-button>
            <a-button v-if="(row.config_files || []).length > 1" type="link" size="small" @click="showFiles(row)">全部文件</a-button>
            <a-button type="link" size="small" :disabled="!row.restart_kind" @click="restart(row)">重启</a-button>
            <a-button v-if="row.source !== 'process'" type="link" size="small" danger @click="openUninstall(row)">卸载</a-button>
          </template>
        </WmColumn>
      </WmTable>
    </WmSectionCard>

    <!-- 卸载确认 -->
    <a-modal v-model:open="uniDlg" title="卸载隧道实例" width="520px" :confirm-loading="uninstalling" @ok="doUninstall">
      <p v-if="uniRow" style="margin-top:0">
        确定卸载 <b>{{ uniRow.tool_name }}</b> 实例 <span class="wm-mono">{{ uniRow.name }}</span>（来源：{{ sourceLabel(uniRow.source) }}）？
      </p>
      <a-alert v-if="uniRow?.source === 'panel'" type="warning" show-icon style="margin-bottom:12px"
        message="面板安装实例" description="将停止并移除 systemd 服务与单元文件，并从软件商店实例列表中删除。" />
      <a-checkbox v-if="uniRow?.source === 'panel' || uniRow?.source === 'system'" v-model:checked="uniPurge" style="margin-bottom:8px">
        同时删除配置与数据目录（证书/身份/隧道定义，不可恢复）
      </a-checkbox>
      <a-alert v-if="uniRow?.source === 'docker'" type="info" show-icon style="margin-bottom:12px"
        message="Docker 容器来源" description="将强制删除容器；宿主机挂载的配置文件保留，可稍后用文件管理清理。" />
      <a-alert v-if="uniRow?.source === 'system' && uniPurge" type="error" show-icon
        message="已勾选删除数据" description="服务停用并移除后，将删除其配置目录与数据目录（仅限安全路径，系统关键目录受保护）。" />
    </a-modal>

    <!-- 多文件选择 -->
    <a-modal v-model:open="filesDlg" title="配置文件" width="680px" :footer="null">
      <div v-if="filesRow">
        <p class="wm-text-muted" style="margin-top:0">{{ filesRow.tool_name }} · {{ filesRow.name }}</p>
        <div v-for="f in filesRow.config_files" :key="f" class="tunnel-file-row">
          <span class="wm-mono wm-truncate">{{ f }}</span>
          <a-button type="link" size="small" @click="openEdit(filesRow, f)">编辑</a-button>
        </div>
      </div>
    </a-modal>

    <!-- 配置编辑 -->
    <a-modal v-model:open="editDlg" :title="'编辑配置 - ' + (editRow?.tool_name || '')" width="860px">
      <p v-if="editFile" class="wm-mono" style="margin-top:0;font-size:12px;color:var(--wm-ink-2)">{{ editFile }}</p>
      <a-alert v-if="editRow?.read_only" type="warning" show-icon style="margin-bottom:12px"
        message="该工具配置仅查看" description="配置由工具自身管理（如 tailscale），修改不会生效。" />
      <a-alert v-else-if="editRow?.tool?.startsWith('retunnel')" type="info" show-icon style="margin-bottom:12px"
        message="保存时按 ReTunnel 规则校验（语法 + 必填字段 + 端口/隧道模式合法性）" description="校验失败会自动回滚，不会影响运行中的服务；勾选保存并重启可让配置立即生效。" />
      <a-alert v-else type="info" show-icon style="margin-bottom:12px"
        message="保存时自动用工具自带命令校验语法" description="校验失败会自动回滚，不会影响运行中的服务；勾选保存并重启可让配置立即生效。" />
      <a-textarea v-model:value="editContent" :rows="24" class="wm-mono" style="font-size:12px" :disabled="editRow?.read_only || !editLoaded || saving" />
      <div v-if="saveError" class="tunnel-save-error">{{ saveError }}</div>
      <template #footer>
        <a-checkbox v-model:checked="editRestart" style="float:left;margin-top:6px" :disabled="!editRow?.restart_kind">
          保存并重启{{ editRow?.restart_kind ? '' : '（该实例无法重启）' }}
        </a-checkbox>
        <a-button @click="editDlg = false">取消</a-button>
        <a-button type="primary" :loading="saving" :disabled="editRow?.read_only || !editLoaded || saving" @click="saveConf(false)">仅保存（校验）</a-button>
        <a-button type="primary" :loading="saving" :disabled="editRow?.read_only || !editLoaded || saving" @click="saveConf(true)">保存并重启</a-button>
      </template>
    </a-modal>

    <!-- ReTunnel 管理抽屉 -->
    <a-drawer v-model:open="mgrDlg" :title="mgrTitle" :width="760">
      <a-spin :spinning="mgrLoading">
        <!-- ===== 服务端 ===== -->
        <template v-if="mgrData && mgrData.tool === 'retunnel-server'">
          <div class="rt-mgr-sec">
            <div class="rt-mgr-sec__title">概览</div>
            <div class="rt-mgr-grid">
              <div class="rt-mgr-item"><span class="rt-k">Web 控制台</span><span class="wm-mono">{{ mgrData.web_addr }}<a-tag v-if="mgrData.web_tls" color="green" style="margin-left:6px">TLS</a-tag></span></div>
              <div class="rt-mgr-item"><span class="rt-k">注册码接入</span><WmStatusPill :label="mgrData.enroll_enabled ? '已开启' : '已关闭'" :tone="mgrData.enroll_enabled ? 'success' : 'muted'" /></div>
              <div class="rt-mgr-item"><span class="rt-k">数据目录</span><span class="wm-mono wm-truncate">{{ mgrData.data_dir }}</span></div>
              <div class="rt-mgr-item"><span class="rt-k">控制台探活</span>
                <a-button size="small" type="link" :loading="checkLoading" @click="doCheck">检测</a-button>
                <span v-if="checkResult" :style="{color: checkResult.ok ? 'var(--wm-success)' : 'var(--wm-danger)'}">{{ checkResult.detail }}</span>
              </div>
            </div>
            <a-alert v-if="mgrData.admin_one_time_password" type="warning" show-icon style="margin-top:10px">
              <template #message>管理员初始密码（仅显示一次，登录控制台后请立即修改）</template>
              <template #description>
                <span class="wm-mono rt-pw">{{ mgrData.admin_one_time_password }}</span>
                <a-button type="link" size="small" @click="copyText(mgrData.admin_one_time_password)">复制</a-button>
                <div class="rt-hint">首次登录 Web 控制台后必须改密；改密后此提示不再出现。Web 控制台仅本机监听，远程访问用 SSH 隧道，或在配置中改公网监听 + TLS。</div>
              </template>
            </a-alert>
            <div v-else class="rt-hint" style="margin-top:10px">
              一次性密码文件已不存在（服务重启会清除）。若 Web 管理密码丢失，
              <a-popconfirm title="将短暂停服并生成新的一次性管理员密码，确认？" @confirm="doResetPassword">
                <a-button type="link" size="small" style="padding:0">点此重置管理员密码</a-button>
              </a-popconfirm>
              <span v-if="resetPassword" class="rt-pw" style="margin-left:6px;color:var(--wm-danger)">{{ resetPassword }}</span>
            </div>
          </div>

          <div class="rt-mgr-sec">
            <div class="rt-mgr-sec__title">签发客户端（注册码 / 配对包）</div>
            <a-space>
              <a-input v-model:value="issueID" placeholder="客户端 ID（如 my-laptop）" style="width:240px" />
              <a-button type="primary" :loading="issuing" @click="doIssue">签发并生成注册码</a-button>
            </a-space>
            <div class="rt-hint" style="margin-top:6px">已填 Web 管理密码时经控制台签发（无中断）；未填时自动短暂停服走 CLI 签发（秒级窗口，服务随后自动拉起）。</div>
            <a-alert v-if="issueResult" type="success" show-icon style="margin-top:10px">
              <template #message>已签发 {{ issueResult.client_id }}</template>
              <template #description>
                <div class="rt-code-line">注册码（24 小时有效，一次性）：<b class="wm-mono rt-pw">{{ issueResult.enroll_code }}</b>
                  <a-button type="link" size="small" @click="copyText(issueResult.enroll_code)">复制</a-button></div>
                <div class="rt-actions-line">
                  <a :href="pairingURL(issueResult.zip)" target="_blank"><a-button size="small">下载配对包 ZIP</a-button></a>
                </div>
                <div class="rt-hint">{{ issueResult.hint }}</div>
              </template>
            </a-alert>
          </div>

          <div class="rt-mgr-sec">
            <div class="rt-mgr-sec__title">客户端（{{ (mgrData.clients || []).length }}）</div>
            <WmTable :data="mgrData.clients || []" size="small" max-height="220" empty-title="还没有客户端">
              <WmColumn prop="id" label="ID" min-width="140" />
              <WmColumn prop="remark" label="备注" min-width="110"><template #default="{ row }">{{ row.remark || '—' }}</template></WmColumn>
              <WmColumn label="状态" width="100">
                <template #default="{ row }"><WmStatusPill :label="row.revoked ? '已吊销' : '正常'" :tone="row.revoked ? 'error' : 'success'" /></template>
              </WmColumn>
              <WmColumn label="注册码" width="140">
                <template #default="{ row }">
                  <span v-if="row.has_code" style="color:var(--wm-success)">可用</span>
                  <span v-else class="wm-text-muted">无/过期</span>
                </template>
              </WmColumn>
              <WmColumn label="操作" width="180">
                <template #default="{ row }">
                  <a-button v-if="!row.revoked" type="link" size="small" :disabled="!consolePwd" @click="regenCode(row.id)">重生成注册码</a-button>
                  <a-popconfirm v-if="!row.revoked" title="吊销后客户端立即断开且无法重连，确认？" @confirm="clientAction(row.id, 'revoke')">
                    <a-button type="link" size="small" danger :disabled="!consolePwd">吊销</a-button>
                  </a-popconfirm>
                </template>
              </WmColumn>
            </WmTable>
          </div>

          <div class="rt-mgr-sec">
            <div class="rt-mgr-sec__title">隧道（{{ (mgrData.tunnels || []).length }}）</div>
            <WmTable :data="mgrData.tunnels || []" size="small" max-height="220" empty-title="还没有隧道">
              <WmColumn prop="id" label="ID" min-width="120" />
              <WmColumn prop="client_id" label="客户端" min-width="110" />
              <WmColumn prop="mode" label="模式" width="80" />
              <WmColumn label="公网入口" min-width="150">
                <template #default="{ row }">
                  <span v-if="row.shared" class="wm-mono">网关 · {{ row.host }}</span>
                  <span v-else class="wm-mono">:{{ row.port }}</span>
                </template>
              </WmColumn>
              <WmColumn label="状态" width="90">
                <template #default="{ row }"><WmStatusPill :label="row.disabled ? '已停用' : '启用'" :tone="row.disabled ? 'muted' : 'success'" /></template>
              </WmColumn>
            </WmTable>
            <div class="rt-hint" style="margin-top:8px">隧道的新建/启停/删除在 ReTunnel Web 控制台（{{ mgrData.web_addr }}）操作，功能更完整（监听设置/客户端绑定/热生效）。</div>
          </div>

          <div class="rt-mgr-sec">
            <div class="rt-mgr-sec__title">Web 控制台管理（可选）</div>
            <div class="rt-hint" style="margin-bottom:8px">输入 ReTunnel Web 管理密码后，签发/重生成注册码/吊销等操作将经控制台执行（无停服窗口，密码不落盘）。首次使用（仍未改过初始密码）请先在下方设置正式密码。</div>
            <a-space>
              <a-input-password v-model:value="consolePwd" placeholder="ReTunnel Web 管理密码" style="width:260px" />
              <a-button :disabled="!consolePwd" @click="loadConsole">连接控制台</a-button>
            </a-space>
            <a-space style="margin-top:8px">
              <a-input-password v-model:value="newPwd" placeholder="设置新管理密码（首次使用/改密）" style="width:260px" />
              <a-button :disabled="!consolePwd || !newPwd" @click="doChangePassword">修改密码</a-button>
            </a-space>
            <div v-if="consoleInfo" class="rt-hint" style="margin-top:8px">{{ consoleInfo }}</div>
          </div>
        </template>

        <!-- ===== 客户端 ===== -->
        <template v-else-if="mgrData && mgrData.tool === 'retunnel-client'">
          <div class="rt-mgr-sec">
            <div class="rt-mgr-sec__title">概览</div>
            <div class="rt-mgr-grid">
              <div class="rt-mgr-item"><span class="rt-k">客户端 ID</span><span class="wm-mono">{{ mgrData.client_id || '—' }}</span></div>
              <div class="rt-mgr-item"><span class="rt-k">服务端地址</span><span class="wm-mono">{{ mgrData.server_addr || '—' }}</span></div>
              <div class="rt-mgr-item"><span class="rt-k">身份证书</span><WmStatusPill :label="mgrData.identity_ready ? '已配置' : '待配对'" :tone="mgrData.identity_ready ? 'success' : 'warning'" /></div>
              <div class="rt-mgr-item"><span class="rt-k">引导页</span><span class="wm-mono">{{ mgrData.bootstrap_addr }}</span></div>
              <div class="rt-mgr-item"><span class="rt-k">连接检测</span>
                <a-button size="small" type="link" :loading="checkLoading" @click="doCheck">检测</a-button>
                <span v-if="checkResult" :style="{color: checkResult.ok ? 'var(--wm-success)' : 'var(--wm-danger)'}">{{ checkResult.detail }}</span>
              </div>
            </div>
            <a-alert v-if="!mgrData.identity_ready" type="info" show-icon style="margin-top:10px"
              message="客户端还没有身份证书" description="两种接入方式任选：① 在服务端签发客户端拿到注册码，本机浏览器打开 127.0.0.1:8800 引导页选「注册码」填服务端地址+注册码；② 在下方上传服务端下载的配对包 ZIP。" />
          </div>

          <div class="rt-mgr-sec">
            <div class="rt-mgr-sec__title">导入配对包</div>
            <a-space direction="vertical" style="width:100%">
              <a-input v-model:value="importID" placeholder="客户端 ID（需与服务端签发时一致）" />
              <a-input v-model:value="importFP" placeholder="服务端指纹（可选，用于校验 SPKI SHA-256）" />
              <input ref="fileRef" type="file" accept=".zip" class="rt-file-input" @change="onPickBundle" />
              <a-button type="primary" :loading="importing" :disabled="!bundleFile" @click="doImport">导入并重启服务</a-button>
            </a-space>
          </div>
        </template>
      </a-spin>
    </a-drawer>

    <!-- 安装抽屉 -->
    <a-drawer v-model:open="instDlg" :title="`安装 ${instTpl?.name || ''}`" :width="620">
      <a-form layout="vertical">
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">基本信息</div>
          <a-form-item label="实例名称"><a-input v-model:value="instName" placeholder="如 retunnel-server" /></a-form-item>
          <a-form-item v-if="instVersions.length" label="版本" style="margin-bottom:0">
            <a-select v-model:value="instVer" style="width:100%">
              <a-select-option v-for="v in instVersions" :key="v.version" :value="v.version">
                {{ v.version }}<template v-if="v.note">（{{ v.note }}）</template>
              </a-select-option>
            </a-select>
          </a-form-item>
          <div v-if="instTpl?.key === 'retunnel-server'" class="tunnel-rt-hint">
            安装后首启自动生成 mTLS 证书与管理员一次性密码（在实例「管理」里查看）。已默认开启注册码接入（enroll_enabled）：本机客户端可在 127.0.0.1:8800 引导页凭码接入；远程客户端需将 [web] 改为公网监听 + TLS。
          </div>
          <div v-if="instTpl?.key === 'retunnel-client'" class="tunnel-rt-hint">
            安装后客户端无身份会自动在 <code>127.0.0.1:8800</code> 起引导页：导入服务端 Web 面板签发的配对包或填注册码后开始转发。
          </div>
        </div>
        <div class="wm-form-sec" v-if="instParamsTpl.length">
          <div class="wm-form-sec__title">参数</div>
          <a-form-item v-for="p in instParamsTpl" :key="p.key" :label="p.label">
            <a-input v-model:value="instParams[p.key]" :placeholder="p.def"
              :type="p.key.includes('token') || p.key.includes('pass') || p.key === 'password' ? 'password' : 'text'" />
          </a-form-item>
        </div>
        <div class="hint">安装完成后自动出现在实例列表（来源=面板），配置文件可直接编辑。</div>
      </a-form>
      <template #footer>
        <a-button @click="instDlg = false">取消</a-button>
        <a-button type="primary" :loading="deploying" @click="deploy">安装（下载发行包可能较慢）</a-button>
      </template>
    </a-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import api from '../api'
import { ElMessage } from '../antd-compat'
import { ReloadOutlined, PlusOutlined, ExportOutlined } from '@ant-design/icons-vue'

const items = ref<any[]>([])
const scanning = ref(false)
const scannedAt = ref(0)
const sourceFilter = ref('all')

const sourceOptions = computed(() => [
  { value: 'all', label: `全部 ${items.value.length}` },
  { value: 'panel', label: `面板 ${items.value.filter((i) => i.source === 'panel').length}` },
  { value: 'system', label: `系统 ${items.value.filter((i) => i.source === 'system').length}` },
  { value: 'docker', label: `Docker ${items.value.filter((i) => i.source === 'docker').length}` },
  { value: 'process', label: `进程 ${items.value.filter((i) => i.source === 'process').length}` }
])

const filtered = computed(() => (sourceFilter.value === 'all' ? items.value : items.value.filter((i) => i.source === sourceFilter.value)))

const scannedAtStr = computed(() => (scannedAt.value ? new Date(scannedAt.value * 1000).toLocaleTimeString() : '—'))

function sourceLabel(s: string) {
  return { panel: '面板', system: '系统', docker: 'Docker', process: '进程' }[s] || s
}
function sourceTone(s: string) {
  return { panel: 'success', system: 'processing', docker: 'info', process: 'warning' }[s] || 'neutral'
}
function statusTone(s: string) {
  if (!s) return 'muted'
  if (s.startsWith('active') || s.startsWith('running') || s.includes('已安装')) return 'success'
  if (s.startsWith('inactive') || s.startsWith('exited')) return 'muted'
  if (s.startsWith('failed')) return 'error'
  return 'warning'
}

async function scan() {
  scanning.value = true
  try {
    const d: any = await api.get('/apps/tunnel/scan')
    items.value = d.items || []
    scannedAt.value = d.scanned_at || 0
  } finally {
    scanning.value = false
  }
}

function installed(key: string) {
  return items.value.some((i) => i.tool === key && i.source === 'panel')
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success('已复制')
  } catch {
    ElMessage.warning('复制失败，请手动选择复制')
  }
}

// ---- 配置编辑 ----

const editDlg = ref(false)
const editRow = ref<any>(null)
const editFile = ref('')
const editContent = ref('')
const editRestart = ref(true)
const saving = ref(false)
const saveError = ref('')
const editLoaded = ref(false)
let editSequence = 0
let editAbort: AbortController | null = null

function disposeEditor() {
  editSequence++
  editAbort?.abort()
  editAbort = null
  editLoaded.value = false
  saving.value = false
}
watch(editDlg, (open) => { if (!open) disposeEditor() }, { flush: 'sync' })
onBeforeUnmount(disposeEditor)

async function openEdit(row: any, file: string) {
  disposeEditor()
  const sequence = editSequence
  const controller = new AbortController()
  editAbort = controller
  editRow.value = { ...row }
  editFile.value = file
  editContent.value = ''
  saveError.value = ''
  editRestart.value = !!row.restart_kind
  editDlg.value = true
  try {
    const d: any = await api.get('/apps/tunnel/config', {
      params: { id: row.id, file }, signal: controller.signal, silent: true
    })
    if (sequence !== editSequence || !editDlg.value) return
    editContent.value = d.content
    if (d.read_only) editRow.value = { ...editRow.value, read_only: true }
    editLoaded.value = true
  } catch (e: any) {
    if (sequence === editSequence && !controller.signal.aborted) {
      saveError.value = e?.message || '配置读取失败，请重新打开文件后再保存'
    }
  } finally {
    if (sequence === editSequence) editAbort = null
  }
}

const filesDlg = ref(false)
const filesRow = ref<any>(null)
function showFiles(row: any) {
  filesRow.value = row
  filesDlg.value = true
}

async function saveConf(restart: boolean) {
  if (!editDlg.value || !editRow.value || !editLoaded.value || editRow.value.read_only || saving.value) return
  const sequence = editSequence
  // 保存目标与内容来自同一次成功读取，后续切文件不能改变本次请求。
  const snapshot = {
    id: editRow.value.id,
    file: editFile.value,
    content: editContent.value,
    restart: restart && !!editRow.value.restart_kind
  }
  saving.value = true
  saveError.value = ''
  try {
    const d: any = await api.post('/apps/tunnel/config', snapshot, { timeout: 120000 })
    if (sequence !== editSequence) return
    ElMessage.success('配置已保存' + (d?.restart || ''))
    editDlg.value = false
    scan()
  } catch (e: any) {
    if (sequence === editSequence) saveError.value = e?.msg || e?.message || '保存失败'
  } finally {
    if (sequence === editSequence) saving.value = false
  }
}

async function restart(row: any) {
  saving.value = true
  try {
    await api.post('/apps/tunnel/restart', { id: row.id }, { timeout: 300000 })
    ElMessage.success('已重启')
    scan()
  } finally {
    saving.value = false
  }
}

// ---- 卸载 ----

const uniDlg = ref(false)
const uniRow = ref<any>(null)
const uniPurge = ref(false)
const uninstalling = ref(false)

function openUninstall(row: any) {
  uniRow.value = row
  uniPurge.value = false
  uniDlg.value = true
}

async function doUninstall() {
  if (!uniRow.value) return
  const row = uniRow.value
  uninstalling.value = true
  try {
    if (row.source === 'panel') {
      await api.post(`/apps/${encodeURIComponent(String(row.id).replace(/^panel:/, ''))}/uninstall`, { remove_data: uniPurge.value }, { timeout: 300000 })
    } else {
      const d: any = await api.post('/apps/tunnel/retunnel/uninstall', { id: row.id, purge: uniPurge.value }, { timeout: 300000 })
      ElMessage.success(d?.detail || '已卸载')
    }
    ElMessage.success('已卸载')
    uniDlg.value = false
    if (mgrDlg.value && mgrRow.value?.id === row.id) mgrDlg.value = false
    scan()
  } finally {
    uninstalling.value = false
  }
}

// ---- ReTunnel 管理抽屉 ----

const mgrDlg = ref(false)
const mgrRow = ref<any>(null)
const mgrData = ref<any>(null)
const mgrLoading = ref(false)
const mgrTitle = computed(() => mgrData.value ? `管理 - ${mgrData.value.name}（${mgrData.value.tool === 'retunnel-server' ? '服务端' : '客户端'}）` : '管理')

async function openManage(row: any) {
  mgrRow.value = row
  mgrDlg.value = true
  await loadMgr()
}

async function loadMgr() {
  if (!mgrRow.value) return
  mgrLoading.value = true
  try {
    mgrData.value = await api.get('/apps/tunnel/retunnel/overview', { params: { id: mgrRow.value.id } })
  } finally {
    mgrLoading.value = false
  }
}

// 签发客户端
const issueID = ref('')
const issuing = ref(false)
const issueResult = ref<any>(null)

function pairingURL(zip: string) {
  return `/api/apps/tunnel/retunnel/pairing?id=${encodeURIComponent(mgrData.value.id)}&zip=${encodeURIComponent(zip)}`
}

async function doIssue() {
  const id = issueID.value.trim()
  if (!id) { ElMessage.warning('请填写客户端 ID'); return }
  issuing.value = true
  try {
    issueResult.value = await api.post('/apps/tunnel/retunnel/issue', { id: mgrData.value.id, client_id: id, password: consolePwd.value || '' })
    issueID.value = ''
    loadMgr()
  } catch { /* 错误提示由拦截器处理 */ } finally {
    issuing.value = false
  }
}

// 连接检测
const checkLoading = ref(false)
const checkResult = ref<any>(null)
async function doCheck() {
  checkLoading.value = true
  checkResult.value = null
  try {
    checkResult.value = await api.post('/apps/tunnel/retunnel/check', { id: mgrData.value.id })
  } finally {
    checkLoading.value = false
  }
}

// Web 控制台代理
const consolePwd = ref('')
const consoleInfo = ref('')
const resetPassword = ref('')
const newPwd = ref('')

async function doChangePassword() {
  if (!consolePwd.value || !newPwd.value) return
  const d: any = await consoleOp('change-password', { params: { old: consolePwd.value, new: newPwd.value } })
  if (d) {
    ElMessage.success('管理密码已更新')
    consolePwd.value = newPwd.value
    newPwd.value = ''
    loadMgr()
  }
}

async function doResetPassword() {
  const d: any = await api.post('/apps/tunnel/retunnel/reset-password', { id: mgrData.value.id }, { timeout: 180000 })
  resetPassword.value = d?.password || ''
  if (resetPassword.value) {
    copyText(resetPassword.value)
    ElMessage.success('新管理员密码已生成并复制')
  }
  loadMgr()
}

async function loadConsole() {
  if (!consolePwd.value) return
  const d: any = await api.post('/apps/tunnel/retunnel/console', { id: mgrData.value.id, password: consolePwd.value, op: 'clients' })
  const list = Array.isArray(d) ? d : d?.items || d?.clients || []
  consoleInfo.value = `控制台连接成功，当前 ${list.length} 个客户端（与本地列表一致时无需额外操作）`
}

async function consoleOp(op: string, extra: Record<string, any> = {}) {
  if (!consolePwd.value) { ElMessage.warning('请先填写 Web 管理密码'); return null }
  return await api.post('/apps/tunnel/retunnel/console', { id: mgrData.value.id, password: consolePwd.value, op, ...extra })
}

async function regenCode(clientID: string) {
  const d: any = await consoleOp('regen-code', { client_id: clientID })
  if (d?.enroll_code) {
    ElMessage.success('新注册码已生成')
    copyText(d.enroll_code)
  }
  loadMgr()
}

async function clientAction(clientID: string, action: string) {
  await consoleOp('client-action', { client_id: clientID, action })
  ElMessage.success(action === 'revoke' ? '已吊销' : '已轮换')
  loadMgr()
}

// 客户端导入配对包
const importID = ref('')
const importFP = ref('')
const importing = ref(false)
const bundleFile = ref<File | null>(null)
const fileRef = ref<HTMLInputElement | null>(null)

function onPickBundle(e: any) {
  bundleFile.value = e?.target?.files?.[0] || null
}

async function doImport() {
  if (!bundleFile.value || !importID.value.trim()) { ElMessage.warning('请填写客户端 ID 并选择配对包 zip'); return }
  importing.value = true
  try {
    const fd = new FormData()
    fd.append('id', mgrData.value.id)
    fd.append('client_id', importID.value.trim())
    if (importFP.value.trim()) fd.append('fingerprint', importFP.value.trim())
    fd.append('bundle', bundleFile.value)
    const d: any = await api.post('/apps/tunnel/retunnel/import', fd, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 180000 })
    ElMessage.success('配对包已导入' + (d?.restart || ''))
    mgrDlg.value = false
    scan()
  } finally {
    importing.value = false
  }
}

// ---- 一键安装（复用软件商店安装链路）----

const instDlg = ref(false)
const instTpl = ref<any>(null)
const instName = ref('')
const instVer = ref('')
const instVersions = ref<any[]>([])
const instParams = ref<Record<string, string>>({})
const deploying = ref(false)

const instParamsTpl = computed<any[]>(() => instTpl.value?.params || [])

const TEMPLATES: Record<string, { key: string; name: string; params: any[] }> = {
  'retunnel-server': {
    key: 'retunnel-server',
    name: 'ReTunnel 服务端',
    params: [
      { key: 'bridge_port', label: '桥接 TCP 端口', def: '7000' },
      { key: 'quic_port', label: 'QUIC UDP 端口（留空关闭）', def: '7001' },
      { key: 'web_port', label: 'Web 管理端口', def: '7500' }
    ]
  },
  'retunnel-client': {
    key: 'retunnel-client',
    name: 'ReTunnel 客户端',
    params: [
      { key: 'client_id', label: '客户端 ID（服务端面板签发时使用的 ID）' },
      { key: 'server_addr', label: '服务端地址（IP/域名:端口，如 tunnel.example.com:7000）' }
    ]
  }
}

async function openInstall(key: string) {
  const t = TEMPLATES[key]
  if (!t) return
  instTpl.value = { key: t.key, name: t.name, params: t.params }
  instName.value = key
  instVer.value = ''
  instVersions.value = []
  instParams.value = {}
  for (const p of t.params) instParams.value[p.key] = p.def || ''
  instDlg.value = true
  try {
    const d: any = await api.get('/apps/versions', { params: { key } })
    instVersions.value = d.versions || []
    if (d.default && !instVer.value) instVer.value = d.default
  } catch { /* 版本拉取失败时可安装默认版本 */ }
}

async function deploy() {
  if (!instName.value) {
    ElMessage.warning('请填写实例名称')
    return
  }
  deploying.value = true
  try {
    const d: any = await api.post('/apps', {
      app_key: instTpl.value.key,
      name: instName.value,
      version: instVer.value,
      params: { ...instParams.value }
    }, { timeout: 1900000 })
    ElMessage.success(d?.status || '安装完成')
    instDlg.value = false
    scan()
  } finally {
    deploying.value = false
  }
}

onMounted(scan)
</script>

<style scoped>
.tunnel-file-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 0;
  border-bottom: 1px dashed var(--wm-line);
}
.tunnel-file-row:last-child {
  border-bottom: none;
}
.tunnel-save-error {
  margin-top: 10px;
  padding: 8px 12px;
  border-radius: 8px;
  background: var(--wm-danger-soft);
  color: var(--wm-danger);
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-all;
}
.tunnel-repo-link {
  font-size: 12px;
}
.tunnel-rt-hero {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: 14px 16px;
  margin-bottom: 14px;
  border: 1px solid var(--wm-line);
  border-radius: 10px;
  background: linear-gradient(120deg, var(--wm-info-soft)), transparent 60%);
}
.tunnel-rt-hero__head {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.tunnel-rt-logo {
  width: 40px;
  height: 40px;
  border-radius: 8px;
  background: linear-gradient(135deg, #4096ff, #1668dc 62%, #0958d9);
  color: #fff;
  font-weight: 700;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 15px;
  flex: none;
}
.tunnel-rt-title {
  font-weight: 600;
  font-size: 15px;
}
.tunnel-rt-sub {
  font-size: 12px;
  color: var(--wm-ink-2);
  margin-top: 2px;
}
.tunnel-rt-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.tunnel-rt-hint {
  margin-top: 8px;
  padding: 8px 12px;
  border-radius: 8px;
  background: var(--wm-info-soft));
  color: var(--wm-ink-2);
  font-size: 12px;
  line-height: 1.7;
}
.tunnel-rt-hint code {
  font-family: inherit;
  background: rgba(0, 0, 0, 0.05);
  padding: 1px 5px;
  border-radius: 4px;
}
/* 管理抽屉 */
.rt-mgr-sec {
  margin-bottom: 18px;
}
.rt-mgr-sec__title {
  font-weight: 600;
  font-size: 13px;
  margin-bottom: 8px;
  padding-left: 8px;
  border-left: 3px solid var(--wm-primary);
}
.rt-mgr-grid {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.rt-mgr-item {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 13px;
  min-width: 0;
}
.rt-k {
  color: var(--wm-ink-2);
  width: 92px;
  flex: none;
}
.rt-pw {
  font-size: 14px;
  word-break: break-all;
}
.rt-hint {
  font-size: 12px;
  color: var(--wm-ink-2);
  line-height: 1.7;
}
.rt-code-line {
  margin-bottom: 6px;
}
.rt-actions-line {
  margin-bottom: 6px;
}
.rt-file-input {
  font-size: 12px;
}
</style>
