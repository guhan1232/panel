<template>
  <div class="wm-page">
    <WmSectionCard title="MC 开服" description="一键部署 Minecraft Java 版 / 基岩版服务端：镜像源下载核心、自动 Java 环境、进程守护与 Web 控制台；联动防火墙、计划任务、文件管理与隧道穿透。">
      <WmToolbar>
        <a-segmented v-model:value="tab" :options="[{ value: 'servers', label: '实例' }, { value: 'javas', label: 'Java 环境' }]" @change="onTab" />
        <span class="wm-text-muted mc-hint">开服三步：选核心 → 选版本 → 一键安装；公网联机可配合「隧道穿透」</span>
        <template #end>
          <a-button size="small" @click="loadAll">刷新</a-button>
          <a-button type="primary" size="small" @click="openCreate">新建实例</a-button>
        </template>
        <template #note>共 {{ servers.length }} 个实例 · {{ runningCount }} 个运行中</template>
      </WmToolbar>

      <!-- 实例卡片 -->
      <template v-if="tab === 'servers'">
        <div v-if="!servers.length && !loading" class="mc-empty">
          <p>还没有实例。点击「新建实例」，选一个服务端核心（原版 / Paper / Purpur / Fabric / Forge / 基岩版），</p>
          <p>面板会自动准备 Java 环境、下载核心并写好配置，几分钟内即可开服。</p>
        </div>
        <div class="mc-grid">
          <div v-for="it in servers" :key="it.server.id" class="mc-card" :class="{ 'is-running': it.running }">
            <div class="mc-card__head">
              <span class="mc-card__name">{{ it.server.name }}</span>
              <WmStatusPill :label="statusLabel(it)" :tone="statusTone(it)" />
            </div>
            <div class="mc-card__meta">
              <span class="wm-mono">{{ coreName(it.server.core) }} · {{ it.server.mc_version }}<template v-if="it.server.core_version"> ({{ it.server.core_version }})</template></span>
              <span class="wm-mono">端口 {{ it.server.port }}{{ it.server.kind === 'bedrock' ? ' (UDP)' : '' }} · 内存 {{ it.server.max_mem }}M</span>
              <span class="wm-mono mc-dir" :title="it.server.dir">{{ it.server.dir }}</span>
            </div>
            <a-progress v-if="it.task" :percent="it.task.progress" size="small" status="active" :show-info="true" />
            <div class="mc-card__step" v-if="it.task">{{ it.task.step }}</div>
            <div class="mc-card__step is-err" v-else-if="it.server.status === 'error'">{{ it.server.last_exit }}</div>
            <div class="mc-card__step" v-else-if="it.running">已运行 {{ fmtUptime(it.uptime) }}<template v-if="it.server.auto_restart"> · 崩溃守护中</template></div>
            <div class="mc-card__step" v-else-if="it.server.last_exit">{{ it.server.last_exit }}</div>

            <div class="mc-card__ops">
              <template v-if="it.running">
                <a-button type="link" size="small" @click="act(it, 'stop')">停止</a-button>
                <a-button type="link" size="small" @click="act(it, 'restart')">重启</a-button>
              </template>
              <a-button v-else type="link" size="small" :disabled="!!it.task || it.server.status === 'installing'" @click="act(it, 'start')">启动</a-button>
              <a-button type="link" size="small" @click="openConsole(it)">控制台</a-button>
              <a-dropdown>
                <a-button type="link" size="small">更多<ArrowDown class="mc-dd" /></a-button>
                <template #overlay>
                  <a-menu @click="({ key }: any) => onMore(String(key), it)">
                    <a-menu-item key="edit">编辑配置</a-menu-item>
                    <a-menu-item key="files">文件管理（实例目录）</a-menu-item>
                    <a-menu-item key="firewall">放行防火墙端口</a-menu-item>
                    <a-menu-item key="backup">一键定时备份</a-menu-item>
                    <a-menu-item key="proxy">状态页反代（网站）</a-menu-item>
                    <a-menu-item key="tunnel">公网联机（隧道穿透）</a-menu-item>
                    <a-menu-divider />
                    <a-menu-item key="purge" danger>删除并清空目录</a-menu-item>
                    <a-menu-item key="remove" danger>删除记录（保留目录）</a-menu-item>
                  </a-menu>
                </template>
              </a-dropdown>
            </div>
          </div>
        </div>
      </template>

      <!-- Java 环境 -->
      <template v-else>
        <WmToolbar>
          <template #end>
            <a-button size="small" @click="router.push('/softstore')">去软件商店安装 OpenJDK</a-button>
          </template>
          <template #note>MC 实例优先复用「运行时管理」的 OpenJDK；创建实例时缺 Java 会自动按此链路安装</template>
        </WmToolbar>
        <WmTable :data="javas" v-loading="jLoading" size="small" empty-title="未检测到 Java，可在软件商店安装 OpenJDK，或创建实例时自动安装">
          <WmColumn label="大版本" width="110"><template #default="{ row }"><span class="wm-mono">Java {{ row.major }}</span></template></WmColumn>
          <WmColumn label="版本" min-width="220"><template #default="{ row }"><span class="wm-mono">{{ row.version }}</span></template></WmColumn>
          <WmColumn label="路径" min-width="320"><template #default="{ row }"><span class="wm-mono">{{ row.path }}</span></template></WmColumn>
          <WmColumn label="来源" width="130"><template #default="{ row }">{{ row.origin }}</template></WmColumn>
        </WmTable>
      </template>
    </WmSectionCard>

    <!-- 新建实例 -->
    <a-modal v-model:open="createDlg" title="新建 MC 实例" width="720px" ok-text="创建并安装" cancel-text="取消" :confirm-loading="creating" @ok="doCreate">
      <a-form layout="vertical" class="mc-form">
        <div class="mc-row">
          <a-form-item label="实例名（小写字母/数字/短横线）" required class="mc-grow">
            <a-input v-model:value="form.name" placeholder="survival" :maxlength="32" />
          </a-form-item>
          <a-form-item label="服务端核心" required class="mc-grow">
            <a-select v-model:value="form.core" :options="coreOptions" @change="onCoreChange" />
          </a-form-item>
        </div>
        <a-form-item :label="form.core === 'forge' ? '游戏版本（Forge 需 1.17+）' : '游戏版本'" required>
          <a-select
            v-model:value="form.mc_version" show-search :filter-option="filterVer" :loading="versLoading"
            :options="versionOptions" placeholder="选择游戏版本" :disabled="form.core === 'bds' ? false : !form.core"
            @change="onVersionChange"
          >
            <template #notFoundContent>
              <span v-if="versLoading">版本清单加载中…</span>
              <span v-else>暂无清单，可稍后重试或更换下载源</span>
            </template>
          </a-select>
        </a-form-item>
        <div class="mc-row">
          <a-form-item label="Java 大版本" class="mc-grow">
            <a-select v-model:value="form.java_major" :options="javaOptions" :disabled="form.core === 'bds'" />
          </a-form-item>
          <a-form-item label="端口" class="mc-grow">
            <a-input-number v-model:value="form.port" :min="1024" :max="65535" style="width: 100%" />
          </a-form-item>
          <a-form-item label="下载源" class="mc-grow">
            <a-select v-model:value="form.source" :options="[{ value: 'bmclapi', label: 'BMCLAPI 国内加速' }, { value: 'official', label: '官方直连' }]" />
          </a-form-item>
        </div>
        <div class="mc-row">
          <a-form-item label="最小内存 (MB)" class="mc-grow">
            <a-input-number v-model:value="form.min_mem" :min="256" :max="65536" :step="256" style="width: 100%" />
          </a-form-item>
          <a-form-item label="最大内存 (MB)" class="mc-grow">
            <a-input-number v-model:value="form.max_mem" :min="256" :max="65536" :step="256" style="width: 100%" />
          </a-form-item>
        </div>
        <a-collapse ghost class="mc-adv">
          <a-collapse-panel key="adv" header="高级选项">
            <a-form-item label="世界种子（可选）"><a-input v-model:value="form.seed" placeholder="留空随机" /></a-form-item>
            <a-form-item label="额外 JVM 参数"><a-input v-model:value="form.jvm_opts" placeholder="-Dsnooper-enabled=false ..." /></a-form-item>
            <div class="mc-switches">
              <span><a-switch v-model:checked="form.offline_mode" size="small" /> 离线模式（关闭正版验证）</span>
              <span><a-switch v-model:checked="form.auto_restart" size="small" /> 崩溃守护自动重启</span>
              <span><a-switch v-model:checked="form.auto_start" size="small" /> 面板启动时自启</span>
              <span><a-switch v-model:checked="form.open_firewall" size="small" /> 自动放行防火墙端口</span>
            </div>
          </a-collapse-panel>
        </a-collapse>
        <a-checkbox v-model:checked="form.eula">我已阅读并同意 Minecraft EULA（最终用户许可协议）</a-checkbox>
      </a-form>
    </a-modal>

    <!-- 安装进度 -->
    <a-modal v-model:open="instDlg" title="实例安装进度" width="760px" :footer="null">
      <template v-if="instTask">
        <div class="mc-inst-head">
          <b>{{ instServerName }}</b>
          <WmStatusPill :label="instTask.status === 'running' ? instTask.step : (instTask.status === 'done' ? '安装完成' : '安装失败')" :tone="instTask.status === 'done' ? 'success' : instTask.status === 'error' ? 'error' : 'info'" />
        </div>
        <a-progress :percent="instTask.progress" status="active" />
        <pre class="mc-log">{{ instTask.logs.join('\n') || '准备中…' }}</pre>
        <div class="mc-inst-foot">
          <a-button v-if="instTask.status !== 'running'" size="small" @click="instDlg = false">关闭</a-button>
          <span class="wm-text-muted">安装完成后可一键「启动」进入游戏</span>
        </div>
      </template>
    </a-modal>

    <!-- 控制台 -->
    <a-drawer v-model:open="consoleDlg" :title="`控制台 - ${consoleServer?.name || ''}`" width="760px" destroy-on-close>
      <div class="mc-console">
        <div ref="logBox" class="mc-console__log"><div v-for="(l, i) in consoleLines" :key="i" class="mc-console__line">{{ l }}</div></div>
        <div class="mc-console__input">
          <a-input v-model:value="consoleInput" :disabled="!consoleRunning" placeholder="输入命令回车发送（如 list / stop）" @press-enter="sendCmd" allow-clear />
          <a-button :disabled="!consoleRunning" @click="sendCmd">发送</a-button>
          <a-button :disabled="!consoleRunning" @click="quickCmd('list')">list</a-button>
          <a-button danger :disabled="!consoleRunning" @click="quickCmd('stop')">stop</a-button>
        </div>
        <div class="mc-console__foot wm-text-muted">{{ consoleStatus }} · 命令全程留痕</div>
      </div>
    </a-drawer>

    <!-- 编辑配置 -->
    <a-modal v-model:open="editDlg" :title="`编辑 - ${editForm.name || ''}`" width="640px" ok-text="保存" cancel-text="取消" :confirm-loading="saving" @ok="doEdit">
      <a-form layout="vertical" class="mc-form">
        <div class="mc-row">
          <a-form-item label="端口" class="mc-grow"><a-input-number v-model:value="editForm.port" :min="1024" :max="65535" style="width: 100%" /></a-form-item>
          <a-form-item label="最小内存 (MB)" class="mc-grow"><a-input-number v-model:value="editForm.min_mem" :min="256" :max="65536" :step="256" style="width: 100%" /></a-form-item>
          <a-form-item label="最大内存 (MB)" class="mc-grow"><a-input-number v-model:value="editForm.max_mem" :min="256" :max="65536" :step="256" style="width: 100%" /></a-form-item>
        </div>
        <a-form-item label="额外 JVM 参数"><a-input v-model:value="editForm.jvm_opts" /></a-form-item>
        <a-form-item label="Java 路径（留空 = 自动按 Java 大版本解析）"><a-input v-model:value="editForm.java_path" placeholder="如 /usr/local/bin/java" /></a-form-item>
        <div class="mc-switches">
          <span><a-switch v-model:checked="editForm.offline_mode" size="small" /> 离线模式</span>
          <span><a-switch v-model:checked="editForm.auto_restart" size="small" /> 崩溃守护</span>
          <span><a-switch v-model:checked="editForm.auto_start" size="small" /> 面板自启</span>
        </div>
        <a-form-item label="备注"><a-input v-model:value="editForm.notes" /></a-form-item>
      </a-form>
    </a-modal>

    <!-- 定时备份 -->
    <a-modal v-model:open="backupDlg" title="一键定时备份（计划任务）" width="520px" ok-text="创建任务" cancel-text="取消" :confirm-loading="saving" @ok="doBackup">
      <a-form layout="vertical" class="mc-form">
        <a-form-item label="执行周期（cron 表达式）"><a-input v-model:value="backupForm.spec" placeholder="0 4 * * *" /></a-form-item>
        <a-form-item label="保留份数"><a-input-number v-model:value="backupForm.keep" :min="1" :max="60" style="width: 100%" /></a-form-item>
        <span><a-switch v-model:checked="backupForm.remote" size="small" /> 同时上传对象存储（需已在「通知与存储」配置 S3）</span>
        <p class="wm-text-muted mc-note">将调用「计划任务」模块创建 backup_dir 任务，备份整个实例目录（含世界数据）。</p>
      </a-form>
    </a-modal>

    <!-- 状态页反代 -->
    <a-modal v-model:open="proxyDlg" title="状态页反代（网站模块）" width="520px" ok-text="创建站点" cancel-text="取消" :confirm-loading="saving" @ok="doProxy">
      <a-form layout="vertical" class="mc-form">
        <a-form-item label="域名（空格分隔多个）" required><a-input v-model:value="proxyForm.domain" placeholder="map.example.com" /></a-form-item>
        <a-form-item label="HTTP 目标端口" required>
          <a-input-number v-model:value="proxyForm.http_port" :min="1" :max="65535" style="width: 100%" />
        </a-form-item>
        <p class="wm-text-muted mc-note">适用于 Dynmap(8123) / BlueMap(8100) 等动态地图与状态页；MC 本体是 TCP 直连端口，无需反代。</p>
      </a-form>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from '../antd-compat'
import { ArrowDown } from '../antd-compat'
import api from '../api'

const router = useRouter()
const tab = ref('servers')
const loading = ref(false)
const servers = ref<any[]>([])
const javas = ref<any[]>([])
const jLoading = ref(false)
let timer: number | null = null
let actionTimer: number | null = null
let disposed = false
let listAbort: AbortController | null = null
let consoleWS: WebSocket | null = null
let reconnectTimer: number | null = null
let consoleSequence = 0

const meta = ref<any>({ cores: [], sources: [] })

const runningCount = computed(() => servers.value.filter((s: any) => s.running).length)

// ---- 加载 ----
async function loadAll() {
  if (disposed || loading.value) return
  if (timer !== null) { window.clearTimeout(timer); timer = null }
  const controller = new AbortController()
  listAbort = controller
  loading.value = true
  try {
    // 等待两个请求都落定，任一失败也不能提前启动下一轮并与另一请求重叠。
    const results = await Promise.allSettled([
      api.get('/mcservers', { silent: true, signal: controller.signal }),
      api.get('/mcservers/meta', { silent: true, signal: controller.signal })
    ])
    if (disposed) return
    const [list, m] = results
    if (list.status !== 'fulfilled' || m.status !== 'fulfilled') return
    servers.value = (list.value as any) || []
    meta.value = m.value || { cores: [], sources: [] }
    if (instDlg.value && instServerId.value) {
      const id = instServerId.value
      const t = servers.value.find((x: any) => x.server.id === id)?.task
      if (t) instTask.value = t
      else if (!instTask.value || instTask.value.status === 'running') {
        const done = ((await api.get('/mcservers/tasks', { silent: true, signal: controller.signal })) as any[] || [])
          .filter(t2 => t2.server_id === id).pop()
        if (disposed || !instDlg.value || instServerId.value !== id) return
        // 终态只更新展示；不再递归刷新，也不重复查询已落定的任务。
        if (done) instTask.value = done
        else instDlg.value = false
      }
    }
  } catch { /* 静默（首次无实例时 404 不弹错） */ }
  finally {
    listAbort = null
    loading.value = false
    schedulePoll()
  }
}

function schedulePoll() {
  if (timer !== null) { window.clearTimeout(timer); timer = null }
  if (disposed) return
  const hasTask = servers.value.some((s: any) => s.task || s.server.status === 'installing')
  // 请求完成后再计时，慢请求与手动刷新均不产生并行轮询。
  timer = window.setTimeout(() => { timer = null; void loadAll() }, hasTask ? 2000 : 8000)
}

async function loadJavas() {
  jLoading.value = true
  try {
    const d: any = await api.get('/mcservers/javas')
    javas.value = d.javas || []
  } finally { jLoading.value = false }
}

function onTab(t: any) {
  if (t === 'javas') loadJavas()
}

function fmtUptime(sec: number) {
  if (sec < 60) return `${sec || 0} 秒`
  if (sec < 3600) return `${Math.floor(sec / 60)} 分钟`
  return `${Math.floor(sec / 3600)} 小时 ${Math.floor((sec % 3600) / 60)} 分`
}

function coreName(key: string) {
  return meta.value.cores?.find((c: any) => c.key === key)?.name || key
}

function statusLabel(it: any) {
  if (it.running) return '运行中'
  if (it.task || it.server.status === 'installing') return '安装中'
  if (it.server.status === 'error') return '异常'
  return '已停止'
}
function statusTone(it: any) {
  if (it.running) return 'success'
  if (it.task || it.server.status === 'installing') return 'info'
  if (it.server.status === 'error') return 'error'
  return 'muted'
}

// ---- 新建 ----
const createDlg = ref(false)
const creating = ref(false)
const form = ref<any>({
  name: '', core: 'paper', mc_version: '', port: 25565, source: 'bmclapi',
  java_major: 0, min_mem: 1024, max_mem: 2048, jvm_opts: '', seed: '',
  offline_mode: false, auto_restart: true, auto_start: false, open_firewall: true, eula: false
})
const versions = ref<any[]>([])
const versLoading = ref(false)

const coreOptions = computed(() => (meta.value.cores || []).map((c: any) => ({ value: c.key, label: `${c.name} — ${c.desc}` })))
const versionOptions = computed(() => versions.value.map((v: any) => ({
  value: v.version, label: v.label ? `${v.version}（${v.label}）` : (v.date ? `${v.version}（${v.date}）` : v.version)
})))
const javaOptions = computed(() => {
  const rec = recommendJava(form.value.core, form.value.mc_version)
  const opts = [
    { value: 0, label: `自动推荐（Java ${rec || '-'}）` },
    { value: 8, label: 'Java 8' }, { value: 11, label: 'Java 11' },
    { value: 17, label: 'Java 17' }, { value: 21, label: 'Java 21' }
  ]
  return rec && !opts.some(o => o.value === rec) ? [...opts, { value: rec, label: `Java ${rec}` }] : opts
})

// 与后端 RecommendJava 一致的推荐规则（仅用于表单回显）
function recommendJava(core: string, v: string): number {
  if (core === 'bds') return 0
  const m = /(\d+)\.(\d+)(?:\.(\d+))?/.exec(v || '')
  if (!m) return 21
  const a = +m[1], b = +m[2], c = m[3] ? +m[3] : 0
  if (a > 1) return 21 // 日期式新版本（26.x 等）
  if (a === 1) {
    if (b > 20 || (b === 20 && c >= 5)) return 21
    if (b >= 17) return 17
    if (b >= 13) return 11
  }
  return 8
}

function openCreate() {
  form.value = { ...form.value, name: '', mc_version: '' }
  createDlg.value = true
  if (!meta.value.cores?.length) loadAll()
}

async function onCoreChange() {
  form.value.mc_version = ''
  versions.value = []
  if (!form.value.core) return
  if (form.value.core === 'bds') { form.value.port = 19132; form.value.java_major = 0; return }
  form.value.port = 25565
  await loadVersions()
}

async function loadVersions() {
  versLoading.value = true
  try {
    const d: any = await api.get('/mcservers/versions', { params: { core: form.value.core, source: form.value.source } })
    versions.value = d.versions || []
    if (d.java && !form.value.java_major) { /* 后端推荐随首版本下发，此处以本地规则为准 */ }
  } catch (e) {
    versions.value = []
  } finally { versLoading.value = false }
}

function onVersionChange() {
  form.value.java_major = 0 // 按所选版本自动推荐
}

function filterVer(input: string, option: any) {
  return String(option?.value || '').toLowerCase().includes(input.toLowerCase())
}

async function doCreate() {
  const f = form.value
  if (!/^[a-z0-9][a-z0-9-]{1,31}$/.test(f.name)) { ElMessage.warning('实例名需为 2-32 位小写字母/数字/短横线'); return }
  if (!f.mc_version) { ElMessage.warning('请选择游戏版本'); return }
  if (!f.eula) { ElMessage.warning('需先同意 Minecraft EULA'); return }
  creating.value = true
  try {
    const r: any = await api.post('/mcservers', f)
    createDlg.value = false
    instServerId.value = r.server?.id || 0
    instServerName.value = r.server?.name || f.name
    instTask.value = null
    instDlg.value = true
    ElMessage.success('实例已创建，开始安装')
    await loadAll()
  } catch { /* 拦截器已提示 */ }
  finally { creating.value = false }
}

// ---- 安装进度跟踪 ----
const instDlg = ref(false)
const instTask = ref<any>(null)
const instServerId = ref(0)
const instServerName = ref('')

// ---- 操作 ----
async function act(it: any, action: string) {
  try {
    if (action === 'stop') await ElMessageBox.confirm(`确认停止实例 ${it.server.name}？（会向控制台发送 stop，最长等待 20 秒）`, '确认', { type: 'warning' })
    if (action === 'restart') await ElMessageBox.confirm(`确认重启实例 ${it.server.name}？`, '确认', { type: 'warning' })
  } catch { return }
  await api.post(`/mcservers/i/${it.server.id}/${action}`)
  ElMessage.success(action === 'start' ? '启动指令已下发' : action === 'stop' ? '已停止' : '已重启')
  if (!disposed) {
    if (actionTimer !== null) window.clearTimeout(actionTimer)
    actionTimer = window.setTimeout(() => { actionTimer = null; void loadAll() }, 800)
  }
}

async function onMore(key: string, it: any) {
  const s = it.server
  switch (key) {
    case 'edit':
      editForm.value = { id: s.id, name: s.name, port: s.port, min_mem: s.min_mem, max_mem: s.max_mem, jvm_opts: s.jvm_opts, java_path: s.java_path, offline_mode: s.offline_mode, auto_restart: s.auto_restart, auto_start: s.auto_start, notes: s.notes }
      editDlg.value = true
      break
    case 'files':
      router.push({ path: '/files', query: { path: s.dir } })
      break
    case 'firewall':
      try {
        const r: any = await api.post(`/mcservers/i/${s.id}/firewall`)
        ElMessage.success(`已通过 ${r.tool} 放行 ${r.ports.join(', ')}（云服务器请同步放行安全组）`)
      } catch { /* 已提示 */ }
      break
    case 'backup':
      backupTarget.value = s
      backupForm.value = { spec: '0 4 * * *', keep: 7, remote: false }
      backupDlg.value = true
      break
    case 'proxy':
      proxyTarget.value = s
      proxyForm.value = { domain: '', http_port: 8123 }
      proxyDlg.value = true
      break
    case 'tunnel':
      ElMessage.info('请先在「隧道穿透」安装隧道客户端，然后把实例端口映射到公网节点')
      router.push('/tunnel')
      break
    case 'remove':
    case 'purge': {
      const purge = key === 'purge'
      try {
        await ElMessageBox.confirm(
          purge ? `确认删除实例 ${s.name} 并清空其整个目录？世界数据将不可恢复！` : `确认删除实例记录 ${s.name}？（目录 ${s.dir} 保留）`,
          purge ? '危险操作' : '确认', { type: purge ? 'error' : 'warning' }
        )
      } catch { return }
      await api.delete(`/mcservers/i/${s.id}${purge ? '?purge=1' : ''}`)
      ElMessage.success(purge ? '已删除并清理目录' : '已删除记录')
      loadAll()
      break
    }
  }
}

// ---- 编辑 ----
const editDlg = ref(false)
const saving = ref(false)
const editForm = ref<any>({})
async function doEdit() {
  saving.value = true
  try {
    await api.put(`/mcservers/i/${editForm.value.id}`, editForm.value)
    editDlg.value = false
    ElMessage.success('已保存（重启实例后生效）')
    loadAll()
  } finally { saving.value = false }
}

// ---- 备份任务 ----
const backupDlg = ref(false)
const backupTarget = ref<any>(null)
const backupForm = ref<any>({ spec: '0 4 * * *', keep: 7, remote: false })
async function doBackup() {
  saving.value = true
  try {
    await api.post(`/mcservers/i/${backupTarget.value.id}/backup-task`, backupForm.value)
    backupDlg.value = false
    ElMessage.success('备份任务已创建，可在「任务告警」页管理')
  } catch { /* 已提示 */ }
  finally { saving.value = false }
}

// ---- 反代 ----
const proxyDlg = ref(false)
const proxyTarget = ref<any>(null)
const proxyForm = ref<any>({ domain: '', http_port: 8123 })
async function doProxy() {
  saving.value = true
  try {
    const r: any = await api.post(`/mcservers/i/${proxyTarget.value.id}/proxy-site`, proxyForm.value)
    proxyDlg.value = false
    ElMessage.success(`反代站点 ${r.site} 已创建（→ ${r.upstream}）`)
  } catch { /* 已提示 */ }
  finally { saving.value = false }
}

// ---- 控制台 ----
const consoleDlg = ref(false)
const consoleServer = ref<any>(null)
const consoleLines = ref<string[]>([])
const consoleInput = ref('')
const consoleRunning = ref(false)
const consoleStatus = ref('')
const logBox = ref<HTMLElement | null>(null)

function openConsole(it: any) {
  if (disposed) return
  disposeConsole()
  consoleServer.value = it.server
  consoleLines.value = []
  consoleInput.value = ''
  consoleStatus.value = '正在连接…'
  consoleDlg.value = true
  connectConsole(consoleSequence, it.server.id)
}

function connectConsole(sequence: number, id: number) {
  const active = () => !disposed && consoleDlg.value && sequence === consoleSequence
  if (!id || !active()) return
  const proto = location.protocol === 'https:' ? 'wss' : 'ws'
  const ws = new WebSocket(`${proto}://${location.host}/api/ws/mc/${id}`)
  consoleWS = ws
  const current = () => active() && consoleWS === ws
  ws.onmessage = (ev: MessageEvent) => {
    if (!current()) return
    try {
      const m = JSON.parse(ev.data)
      if (m.type === 'log') pushLine(m.data)
      else if (m.type === 'status') consoleStatus.value = m.data
      else if (m.type === 'exit') { consoleRunning.value = false; pushLine('[面板] 连接关闭') }
    } catch { /* 忽略非 JSON */ }
  }
  ws.onopen = () => { if (current()) consoleRunning.value = true }
  ws.onclose = () => {
    if (!current()) return
    consoleWS = null
    consoleRunning.value = false
    consoleStatus.value = '连接已断开，2 秒后重连…'
    reconnectTimer = window.setTimeout(() => {
      reconnectTimer = null
      if (active()) connectConsole(sequence, id)
    }, 2000)
  }
}

function pushLine(line: string) {
  consoleLines.value.push(line)
  if (consoleLines.value.length > 1000) consoleLines.value.splice(0, consoleLines.value.length - 1000)
  const sequence = consoleSequence
  nextTick(() => {
    if (!disposed && consoleDlg.value && sequence === consoleSequence && logBox.value) logBox.value.scrollTop = logBox.value.scrollHeight
  })
}

function sendCmd() {
  const cmd = consoleInput.value.trim()
  if (!cmd || !quickCmd(cmd)) return
  consoleInput.value = ''
}

function quickCmd(cmd: string) {
  if (disposed || !consoleDlg.value || !consoleRunning.value || consoleWS?.readyState !== WebSocket.OPEN) return false
  consoleWS.send(JSON.stringify({ type: 'input', data: cmd }))
  return true
}

// 关闭抽屉、切实例和卸载共用销毁逻辑；失效代次同时拦截已经排队的旧事件。
function disposeConsole() {
  consoleSequence++
  if (reconnectTimer !== null) { window.clearTimeout(reconnectTimer); reconnectTimer = null }
  const ws = consoleWS
  consoleWS = null
  if (ws) {
    ws.onopen = ws.onmessage = ws.onclose = ws.onerror = null
    ws.close()
  }
  consoleRunning.value = false
}
watch(consoleDlg, (open) => { if (!open) disposeConsole() }, { flush: 'sync' })

onMounted(loadAll)
onBeforeUnmount(() => {
  disposed = true
  if (timer !== null) { window.clearTimeout(timer); timer = null }
  if (actionTimer !== null) { window.clearTimeout(actionTimer); actionTimer = null }
  listAbort?.abort()
  disposeConsole()
})
</script>

<style scoped>
.mc-hint { font-size: 12px; }
.mc-empty { text-align: center; color: var(--wm-ink-3, #999); padding: 28px 0 18px; font-size: 13px; line-height: 1.9; }
.mc-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(340px, 1fr)); gap: 14px; }
.mc-card { border: 1px solid var(--wm-line, #eee); border-radius: 12px; padding: 14px 16px; background: var(--wm-card, #fff); transition: box-shadow .2s; }
.mc-card.is-running { box-shadow: 0 0 0 1.5px var(--wm-p-green-soft, #d6efd9) inset; }
.mc-card__head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.mc-card__name { font-weight: 600; font-size: 15px; }
.mc-card__meta { display: flex; flex-direction: column; gap: 2px; margin-top: 8px; font-size: 12px; color: var(--wm-ink-2, #666); }
.mc-dir { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 100%; }
.mc-card__step { margin-top: 6px; font-size: 12px; color: var(--wm-ink-3, #999); }
.mc-card__step.is-err { color: var(--wm-danger, #e55454); }
.mc-card__ops { margin-top: 10px; display: flex; align-items: center; gap: 2px; border-top: 1px dashed var(--wm-line, #eee); padding-top: 8px; }
.mc-dd { margin-left: 2px; font-size: 10px; }
.mc-form .mc-row { display: flex; gap: 12px; }
.mc-form .mc-grow { flex: 1; }
.mc-adv { margin: 4px 0 10px; }
.mc-switches { display: flex; flex-wrap: wrap; gap: 10px 22px; font-size: 13px; padding: 6px 0 10px; }
.mc-note { font-size: 12px; margin-top: 10px; }
.mc-inst-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 10px; }
.mc-inst-foot { display: flex; align-items: center; gap: 10px; margin-top: 10px; }
.mc-log { background: var(--wm-code-bg, #16181d); color: #d6e2f0; border-radius: 10px; padding: 12px 14px; font-family: var(--wm-font-mono, monospace); font-size: 12px; max-height: 300px; overflow: auto; white-space: pre-wrap; margin: 12px 0 0; }
.mc-console { display: flex; flex-direction: column; gap: 10px; }
.mc-console__log { background: var(--wm-code-bg, #16181d); color: #d6e2f0; border-radius: 12px; padding: 12px 14px; font-family: var(--wm-font-mono, monospace); font-size: 12.5px; line-height: 1.55; height: 62vh; overflow: auto; white-space: pre-wrap; word-break: break-all; }
.mc-console__input { display: flex; gap: 8px; }
.mc-console__foot { font-size: 12px; }
</style>
