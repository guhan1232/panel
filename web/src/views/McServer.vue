<template>
  <div class="ui-page">
    <!-- 运行概览条：结论 + 计数 + 主操作 -->
    <section class="ui-panel">
      <div class="ui-panel__body ui-panel__body--dense">
        <div class="ui-row ui-row--between">
          <div class="ui-row">
            <UiStatusPill :label="healthText" :tone="healthTone" :pulse="runningCount > 0" />
            <span class="ui-hint">开服三步：选核心 → 选版本 → 一键安装；公网联机可配合「隧道穿透」</span>
          </div>
          <div class="ui-row ui-row--tight">
            <UiButton size="sm" @click="loadAll">刷新</UiButton>
            <UiButton size="sm" type="primary" @click="openCreate">新建实例</UiButton>
          </div>
        </div>

        <div class="ui-row ui-row--tight ui-mt-2">
          <UiStatusPill :label="`实例 ${servers.length}`" tone="neutral" :dot="false" mono />
          <UiStatusPill :label="`运行中 ${runningCount}`" :tone="runningCount ? 'ok' : 'neutral'" mono />
          <UiStatusPill v-if="installingCount" :label="`安装中 ${installingCount}`" tone="info" mono />
          <UiStatusPill v-if="errorCount" :label="`异常 ${errorCount}`" tone="danger" mono />
        </div>
      </div>
    </section>

    <UiTabs v-model:active-key="tab" @change="onTab">
      <!-- 实例 -->
      <UiTabPane name="servers" tab="实例" :count="servers.length">
        <UiEmpty
          v-if="!servers.length && !loading"
          title="还没有实例"
          description="点击「新建实例」，选一个服务端核心（原版 / Paper / Purpur / Fabric / Forge / 基岩版），面板会自动准备 Java 环境、下载核心并写好配置，几分钟内即可开服。"
        >
          <template #action>
            <UiButton type="primary" @click="openCreate">新建实例</UiButton>
          </template>
        </UiEmpty>

        <div v-else class="mc-grid">
          <article
            v-for="it in servers"
            :key="it.server.id"
            class="ui-panel mc-card"
            :class="{ 'is-running': it.running }"
          >
            <div class="ui-panel__head">
              <div class="ui-panel__title-wrap">
                <div>
                  <div class="ui-panel__title">{{ it.server.name }}</div>
                  <div class="ui-panel__desc ui-mono">
                    {{ coreName(it.server.core) }} · {{ it.server.mc_version }}<template v-if="it.server.core_version">
                      ({{ it.server.core_version }})</template
                    >
                  </div>
                </div>
              </div>
              <div class="ui-panel__actions">
                <UiStatusPill :label="statusLabel(it)" :tone="statusTone(it)" :pulse="!!it.running" />
              </div>
            </div>

            <div class="ui-panel__body ui-panel__body--dense">
              <div class="ui-kv">
                <div class="ui-kv__row">
                  <span class="ui-kv__k">端口</span>
                  <span class="ui-kv__v ui-kv__v--mono"
                    >{{ it.server.port }}{{ it.server.kind === 'bedrock' ? ' (UDP)' : '' }}</span
                  >
                </div>
                <div class="ui-kv__row">
                  <span class="ui-kv__k">内存</span>
                  <span class="ui-kv__v ui-kv__v--mono"
                    >{{ it.server.min_mem ? `${it.server.min_mem} – ` : '' }}{{ it.server.max_mem }}M</span
                  >
                </div>
                <div class="ui-kv__row">
                  <span class="ui-kv__k">目录</span>
                  <span class="ui-kv__v ui-kv__v--mono ui-truncate" :title="it.server.dir">{{ it.server.dir }}</span>
                </div>
              </div>

              <template v-if="it.task">
                <UiProgress :percent="it.task.progress" />
                <div class="ui-hint">{{ it.task.step }}</div>
              </template>
              <div v-else-if="it.server.status === 'error'" class="ui-hint ui-danger-text">
                {{ it.server.last_exit }}
              </div>
              <div v-else-if="it.running" class="ui-hint">
                已运行 {{ fmtUptime(it.uptime) }}<template v-if="it.server.auto_restart"> · 崩溃守护中</template>
              </div>
              <div v-else-if="it.server.last_exit" class="ui-hint">{{ it.server.last_exit }}</div>
            </div>

            <div class="ui-panel__foot">
              <template v-if="it.running">
                <UiButton size="sm" @click="act(it, 'stop')">停止</UiButton>
                <UiButton size="sm" @click="act(it, 'restart')">重启</UiButton>
              </template>
              <UiButton
                v-else
                size="sm"
                type="primary"
                :disabled="!!it.task || it.server.status === 'installing'"
                @click="act(it, 'start')"
              >
                启动
              </UiButton>
              <UiButton size="sm" @click="openConsole(it)">控制台</UiButton>
              <span class="ui-grow" />
              <UiDropdown placement="bottomRight">
                <UiButton size="sm" type="ghost">更多<ArrowDown style="font-size: 10px" /></UiButton>
                <template #overlay>
                  <UiMenu>
                    <UiMenuItem :icon="Edit" @click="onMore('edit', it)">编辑配置</UiMenuItem>
                    <UiMenuItem :icon="Folder" @click="onMore('files', it)">文件管理（实例目录）</UiMenuItem>
                    <UiMenuItem :icon="Shield" @click="onMore('firewall', it)">放行防火墙端口</UiMenuItem>
                    <UiMenuItem :icon="Timer" @click="onMore('backup', it)">一键定时备份</UiMenuItem>
                    <UiMenuItem :icon="Connection" @click="onMore('proxy', it)">状态页反代（网站）</UiMenuItem>
                    <UiMenuItem :icon="Tunnel" @click="onMore('tunnel', it)">公网联机（隧道穿透）</UiMenuItem>
                    <UiMenuDivider />
                    <UiMenuItem danger :icon="Delete" @click="onMore('purge', it)">删除并清空目录</UiMenuItem>
                    <UiMenuItem danger :icon="Delete" @click="onMore('remove', it)">删除记录（保留目录）</UiMenuItem>
                  </UiMenu>
                </template>
              </UiDropdown>
            </div>
          </article>
        </div>
      </UiTabPane>

      <!-- Java 环境 -->
      <UiTabPane name="javas" tab="Java 环境" :count="javas.length">
        <UiPanel
          title="Java 环境"
          description="MC 实例优先复用「运行时管理」的 OpenJDK；创建实例时缺 Java 会自动按此链路安装"
          :icon="Cpu"
          flush
        >
          <template #actions>
            <UiButton size="sm" @click="loadJavas">刷新</UiButton>
            <UiButton size="sm" @click="router.push('/softstore')">去软件商店安装 OpenJDK</UiButton>
          </template>
          <div v-loading="jLoading">
            <UiTable
              :data="javas"
              empty-title="未检测到 Java"
              empty-description="可在软件商店安装 OpenJDK，或创建实例时自动安装"
            >
              <UiColumn label="大版本" width="110">
                <template #default="{ row }"><span class="ui-mono">Java {{ row.major }}</span></template>
              </UiColumn>
              <UiColumn label="版本" min-width="220">
                <template #default="{ row }"><span class="ui-mono">{{ row.version }}</span></template>
              </UiColumn>
              <UiColumn label="路径" min-width="320">
                <template #default="{ row }">
                  <div class="ui-mono ui-truncate" :title="row.path">{{ row.path }}</div>
                </template>
              </UiColumn>
              <UiColumn label="来源" width="130">
                <template #default="{ row }">{{ row.origin }}</template>
              </UiColumn>
            </UiTable>
          </div>
        </UiPanel>
      </UiTabPane>
    </UiTabs>

    <!-- 新建实例 -->
    <UiModal
      v-model:open="createDlg"
      title="新建 MC 实例"
      wide
      ok-text="创建并安装"
      cancel-text="取消"
      :confirm-loading="creating"
      @ok="doCreate"
    >
      <UiForm layout="vertical" @submit.prevent>
        <div class="ui-grid ui-grid--2">
          <UiFormItem label="实例名（小写字母/数字/短横线）" required>
            <UiInput v-model="form.name" placeholder="survival" :maxlength="32" />
          </UiFormItem>
          <UiFormItem label="服务端核心" required>
            <UiSelect v-model="form.core" :options="coreOptions" @change="onCoreChange" />
          </UiFormItem>
        </div>

        <UiFormItem
          :label="form.core === 'forge' ? '游戏版本（Forge 需 1.17+）' : '游戏版本'"
          required
          :help="versionHelp"
        >
          <UiSelect
            v-model="form.mc_version"
            filterable
            :loading="versLoading"
            :options="versionOptions"
            placeholder="选择游戏版本"
            :disabled="form.core === 'bds' ? false : !form.core"
            @change="onVersionChange"
          />
        </UiFormItem>

        <div class="ui-grid ui-grid--3">
          <UiFormItem label="Java 大版本">
            <UiSelect v-model="form.java_major" :options="javaOptions" :disabled="form.core === 'bds'" />
          </UiFormItem>
          <UiFormItem label="端口">
            <UiInputNumber v-model="form.port" :min="1024" :max="65535" />
          </UiFormItem>
          <UiFormItem label="下载源">
            <UiSelect v-model="form.source" :options="sourceOptions" />
          </UiFormItem>
        </div>

        <div class="ui-grid ui-grid--2">
          <UiFormItem label="最小内存 (MB)">
            <UiInputNumber v-model="form.min_mem" :min="256" :max="65536" :step="256" />
          </UiFormItem>
          <UiFormItem label="最大内存 (MB)">
            <UiInputNumber v-model="form.max_mem" :min="256" :max="65536" :step="256" />
          </UiFormItem>
        </div>

        <UiCollapse>
          <UiCollapsePanel name="adv" title="高级选项">
            <UiFormItem label="世界种子（可选）">
              <UiInput v-model="form.seed" placeholder="留空随机" />
            </UiFormItem>
            <UiFormItem label="额外 JVM 参数">
              <UiInput v-model="form.jvm_opts" placeholder="-Dsnooper-enabled=false ..." class="mono-input" />
            </UiFormItem>
            <div class="mc-switches">
              <div class="mc-switch">
                <UiSwitch v-model:checked="form.offline_mode" size="sm" aria-label="离线模式" />
                <span>离线模式（关闭正版验证）</span>
              </div>
              <div class="mc-switch">
                <UiSwitch v-model:checked="form.auto_restart" size="sm" aria-label="崩溃守护自动重启" />
                <span>崩溃守护自动重启</span>
              </div>
              <div class="mc-switch">
                <UiSwitch v-model:checked="form.auto_start" size="sm" aria-label="面板启动时自启" />
                <span>面板启动时自启</span>
              </div>
              <div class="mc-switch">
                <UiSwitch v-model:checked="form.open_firewall" size="sm" aria-label="自动放行防火墙端口" />
                <span>自动放行防火墙端口</span>
              </div>
            </div>
          </UiCollapsePanel>
        </UiCollapse>

        <UiCheckbox v-model:checked="form.eula">我已阅读并同意 Minecraft EULA（最终用户许可协议）</UiCheckbox>
      </UiForm>
    </UiModal>

    <!-- 安装进度 -->
    <UiModal v-model:open="instDlg" title="实例安装进度" wide :show-footer="false">
      <template v-if="instTask">
        <div class="ui-row ui-row--between">
          <b>{{ instServerName }}</b>
          <UiStatusPill :label="instLabel" :tone="instTone" :pulse="instTask.status === 'running'" />
        </div>
        <UiProgress :percent="instTask.progress" :tone="instTask.status === 'error' ? 'danger' : 'primary'" />
        <UiCodeBlock :content="instTask.logs.join('\n')" label="install.log" empty-text="准备中…" />
        <div class="ui-row">
          <UiButton v-if="instTask.status !== 'running'" size="sm" @click="instDlg = false">关闭</UiButton>
          <span class="ui-hint">安装完成后可一键「启动」进入游戏</span>
        </div>
      </template>
    </UiModal>

    <!-- 控制台 -->
    <UiDrawer v-model:open="consoleDlg" :title="`控制台 - ${consoleServer?.name || ''}`" wide>
      <div class="mc-console">
        <div class="ui-code">
          <div class="ui-code__bar">
            <span class="ui-truncate">mc-console · {{ consoleServer?.name || '-' }}</span>
          </div>
          <div ref="logBox" class="ui-code__pre mc-console__lines">
            <div v-for="(l, i) in consoleLines" :key="i">{{ l }}</div>
          </div>
        </div>
        <div class="ui-row">
          <UiInput
            v-model="consoleInput"
            class="ui-grow"
            :disabled="!consoleRunning"
            placeholder="输入命令回车发送（如 list / stop）"
            clearable
            @press-enter="sendCmd"
          />
          <UiButton type="primary" :disabled="!consoleRunning" @click="sendCmd">发送</UiButton>
          <UiButton :disabled="!consoleRunning" @click="quickCmd('list')">list</UiButton>
          <UiButton type="danger-ghost" :disabled="!consoleRunning" @click="quickCmd('stop')">stop</UiButton>
        </div>
        <div class="ui-hint">{{ consoleStatus }} · 命令全程留痕</div>
      </div>
    </UiDrawer>

    <!-- 编辑配置 -->
    <UiModal
      v-model:open="editDlg"
      :title="`编辑 - ${editForm.name || ''}`"
      ok-text="保存"
      cancel-text="取消"
      :confirm-loading="saving"
      @ok="doEdit"
    >
      <UiForm layout="vertical" @submit.prevent>
        <div class="ui-grid ui-grid--3">
          <UiFormItem label="端口">
            <UiInputNumber v-model="editForm.port" :min="1024" :max="65535" />
          </UiFormItem>
          <UiFormItem label="最小内存 (MB)">
            <UiInputNumber v-model="editForm.min_mem" :min="256" :max="65536" :step="256" />
          </UiFormItem>
          <UiFormItem label="最大内存 (MB)">
            <UiInputNumber v-model="editForm.max_mem" :min="256" :max="65536" :step="256" />
          </UiFormItem>
        </div>
        <UiFormItem label="额外 JVM 参数">
          <UiInput v-model="editForm.jvm_opts" class="mono-input" />
        </UiFormItem>
        <UiFormItem label="Java 路径（留空 = 自动按 Java 大版本解析）">
          <UiInput v-model="editForm.java_path" placeholder="如 /usr/local/bin/java" class="mono-input" />
        </UiFormItem>
        <div class="mc-switches">
          <div class="mc-switch">
            <UiSwitch v-model:checked="editForm.offline_mode" size="sm" aria-label="离线模式" />
            <span>离线模式</span>
          </div>
          <div class="mc-switch">
            <UiSwitch v-model:checked="editForm.auto_restart" size="sm" aria-label="崩溃守护" />
            <span>崩溃守护</span>
          </div>
          <div class="mc-switch">
            <UiSwitch v-model:checked="editForm.auto_start" size="sm" aria-label="面板自启" />
            <span>面板自启</span>
          </div>
        </div>
        <UiFormItem label="备注">
          <UiInput v-model="editForm.notes" />
        </UiFormItem>
      </UiForm>
    </UiModal>

    <!-- 定时备份 -->
    <UiModal
      v-model:open="backupDlg"
      title="一键定时备份（计划任务）"
      ok-text="创建任务"
      cancel-text="取消"
      :confirm-loading="saving"
      @ok="doBackup"
    >
      <UiForm layout="vertical" @submit.prevent>
        <UiFormItem label="执行周期（cron 表达式）">
          <UiInput v-model="backupForm.spec" placeholder="0 4 * * *" class="mono-input" />
        </UiFormItem>
        <UiFormItem label="保留份数">
          <UiInputNumber v-model="backupForm.keep" :min="1" :max="60" />
        </UiFormItem>
        <div class="mc-switch">
          <UiSwitch v-model:checked="backupForm.remote" size="sm" aria-label="同时上传对象存储" />
          <span>同时上传对象存储（需已在「通知与存储」配置 S3）</span>
        </div>
        <p class="ui-hint">
          将调用「计划任务」模块创建 backup_dir 任务，备份整个实例目录（含世界数据）。
        </p>
      </UiForm>
    </UiModal>

    <!-- 状态页反代 -->
    <UiModal
      v-model:open="proxyDlg"
      title="状态页反代（网站模块）"
      ok-text="创建站点"
      cancel-text="取消"
      :confirm-loading="saving"
      @ok="doProxy"
    >
      <UiForm layout="vertical" @submit.prevent>
        <UiFormItem label="域名（空格分隔多个）" required>
          <UiInput v-model="proxyForm.domain" placeholder="map.example.com" class="mono-input" />
        </UiFormItem>
        <UiFormItem label="HTTP 目标端口" required>
          <UiInputNumber v-model="proxyForm.http_port" :min="1" :max="65535" />
        </UiFormItem>
        <p class="ui-hint">
          适用于 Dynmap(8123) / BlueMap(8100) 等动态地图与状态页；MC 本体是 TCP 直连端口，无需反代。
        </p>
      </UiForm>
    </UiModal>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { toast, confirmBox } from '../ui/feedback'
import { ArrowDown, Cpu, Edit, Folder, Shield, Timer, Connection, Tunnel, Delete } from '../ui/icons'
import api from '../api'

type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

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
const installingCount = computed(
  () => servers.value.filter((s: any) => !s.running && (s.task || s.server.status === 'installing')).length
)
const errorCount = computed(() => servers.value.filter((s: any) => !s.running && s.server.status === 'error').length)

const healthTone = computed<Tone>(() => {
  if (!servers.value.length) return 'neutral'
  if (errorCount.value) return 'danger'
  if (installingCount.value) return 'info'
  if (runningCount.value) return 'ok'
  return 'neutral'
})
const healthText = computed(() => {
  if (!servers.value.length) return '尚未创建实例'
  if (errorCount.value) return `${errorCount.value} 个实例异常`
  if (installingCount.value) return `${installingCount.value} 个实例安装中`
  if (runningCount.value) return `${runningCount.value} 个实例运行中`
  return '实例均已停止'
})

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
function statusTone(it: any): Tone {
  if (it.running) return 'ok'
  if (it.task || it.server.status === 'installing') return 'info'
  if (it.server.status === 'error') return 'danger'
  return 'neutral'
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

const sourceOptions = [
  { value: 'bmclapi', label: 'BMCLAPI 国内加速' },
  { value: 'official', label: '官方直连' }
]
const coreOptions = computed(() => (meta.value.cores || []).map((c: any) => ({ value: c.key, label: `${c.name} — ${c.desc}` })))
const versionOptions = computed(() => versions.value.map((v: any) => ({
  value: v.version, label: v.label ? `${v.version}（${v.label}）` : (v.date ? `${v.version}（${v.date}）` : v.version)
})))
const versionHelp = computed(() => {
  if (versLoading.value) return '版本清单加载中…'
  if (!versions.value.length) return '暂无清单，可稍后重试或更换下载源'
  return ''
})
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

async function doCreate() {
  const f = form.value
  if (!/^[a-z0-9][a-z0-9-]{1,31}$/.test(f.name)) { toast.warning('实例名需为 2-32 位小写字母/数字/短横线'); return }
  if (!f.mc_version) { toast.warning('请选择游戏版本'); return }
  if (!f.eula) { toast.warning('需先同意 Minecraft EULA'); return }
  creating.value = true
  try {
    const r: any = await api.post('/mcservers', f)
    createDlg.value = false
    instServerId.value = r.server?.id || 0
    instServerName.value = r.server?.name || f.name
    instTask.value = null
    instDlg.value = true
    toast.success('实例已创建，开始安装')
    await loadAll()
  } catch { /* 拦截器已提示 */ }
  finally { creating.value = false }
}

// ---- 安装进度跟踪 ----
const instDlg = ref(false)
const instTask = ref<any>(null)
const instServerId = ref(0)
const instServerName = ref('')

const instLabel = computed(() => {
  const t = instTask.value
  if (!t) return '准备中'
  return t.status === 'running' ? t.step : (t.status === 'done' ? '安装完成' : '安装失败')
})
const instTone = computed<Tone>(() => {
  const t = instTask.value
  if (!t) return 'neutral'
  return t.status === 'done' ? 'ok' : t.status === 'error' ? 'danger' : 'info'
})

// ---- 操作 ----
async function act(it: any, action: string) {
  try {
    if (action === 'stop') {
      await confirmBox({
        title: '确认',
        content: `确认停止实例 ${it.server.name}？（会向控制台发送 stop，最长等待 20 秒）`,
        okText: '停止',
        cancelText: '取消',
        danger: true
      })
    }
    if (action === 'restart') {
      await confirmBox({
        title: '确认',
        content: `确认重启实例 ${it.server.name}？`,
        okText: '重启',
        cancelText: '取消'
      })
    }
  } catch { return }
  await api.post(`/mcservers/i/${it.server.id}/${action}`)
  toast.success(action === 'start' ? '启动指令已下发' : action === 'stop' ? '已停止' : '已重启')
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
        toast.success(`已通过 ${r.tool} 放行 ${r.ports.join(', ')}（云服务器请同步放行安全组）`)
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
      toast.info('请先在「隧道穿透」安装隧道客户端，然后把实例端口映射到公网节点')
      router.push('/tunnel')
      break
    case 'remove':
    case 'purge': {
      const purge = key === 'purge'
      try {
        await confirmBox({
          title: purge ? '危险操作' : '确认',
          content: purge ? `确认删除实例 ${s.name} 并清空其整个目录？世界数据将不可恢复！` : `确认删除实例记录 ${s.name}？（目录 ${s.dir} 保留）`,
          okText: purge ? '删除并清空' : '删除记录',
          cancelText: '取消',
          danger: true
        })
      } catch { return }
      await api.delete(`/mcservers/i/${s.id}${purge ? '?purge=1' : ''}`)
      toast.success(purge ? '已删除并清理目录' : '已删除记录')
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
    toast.success('已保存（重启实例后生效）')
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
    toast.success('备份任务已创建，可在「任务告警」页管理')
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
    toast.success(`反代站点 ${r.site} 已创建（→ ${r.upstream}）`)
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
.mc-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(340px, 1fr));
  gap: var(--ui-s4);
  min-width: 0;
}
.mc-card.is-running {
  border-color: color-mix(in srgb, var(--ui-ok) 42%, var(--ui-line));
}
.mc-switches {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: var(--ui-s2) var(--ui-s4);
}
.mc-switch {
  display: flex;
  align-items: center;
  gap: var(--ui-s2);
  font-size: var(--ui-fs-13);
  min-width: 0;
}
.mc-console {
  display: flex;
  flex-direction: column;
  gap: var(--ui-s3);
  min-width: 0;
}
.mc-console__lines {
  height: 52vh;
}
.mono-input :deep(.ui-input) {
  font-family: var(--ui-mono);
  font-size: var(--ui-fs-12);
}
</style>
