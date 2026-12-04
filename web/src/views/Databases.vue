<template>
  <div class="ui-page">
    <!-- 引擎切换 + 服务连通状态 -->
    <section class="ui-panel">
      <div class="ui-panel__body ui-panel__body--dense">
        <div class="ui-row ui-row--between">
          <div class="ui-row">
            <UiSegmented v-model:value="engine" :options="ENGINES" />
            <UiStatusPill :label="svc.label" :tone="svc.tone" :pulse="svc.tone === 'ok'" />
          </div>
          <span class="ui-hint">连接凭据由面板托管，同时供计划任务的数据库备份使用。</span>
        </div>
      </div>
    </section>

    <!-- ================= MySQL / MariaDB ================= -->
    <template v-if="engine === 'mysql'">
      <UiAlert v-if="mysqlMissing" tone="warn" title="MySQL/MariaDB 服务未运行">
        探测 {{ mysql.host }}:{{ mysql.port }} 无监听（服务未安装或未启动），数据库管理功能暂不可用。
        <div class="ui-row ui-mt-2">
          <UiButton type="primary" :loading="installingDb === 'mysql'" @click="installDb('mysql')">
            一键安装 MySQL（推荐）
          </UiButton>
          <UiButton :loading="installingDb === 'mariadb'" @click="installDb('mariadb')">
            安装 MariaDB（备选）
          </UiButton>
          <UiButton type="danger" :loading="installingDb === 'uninstall'" @click="uninstallDb('mysql')">
            卸载 / 清理残留
          </UiButton>
        </div>
        <p class="ui-hint ui-mt-2">
          MySQL 优先（Ubuntu 走官方源；Debian 自动添加 MySQL 官方 APT 仓库），失败可改用 MariaDB；安装异常或残留时可用「卸载 /
          清理残留」清空后重装。安装后自动修复 root 免密认证（Error 1698）并保存连接配置。
        </p>
      </UiAlert>

      <template v-else>
        <UiPanel title="连接配置" description="主机 / 端口 / 账号，保存后立即生效" :icon="Setting">
          <UiForm layout="inline" @submit.prevent>
            <UiFormItem label="主机">
              <UiInput v-model="mysql.host" style="width: 150px" />
            </UiFormItem>
            <UiFormItem label="端口">
              <UiInputNumber v-model="mysql.port" :min="1" style="width: 134px" />
            </UiFormItem>
            <UiFormItem label="用户">
              <UiInput v-model="mysql.user" style="width: 140px" />
            </UiFormItem>
            <UiFormItem label="密码">
              <UiInputPassword v-model="mysql.password" style="width: 180px" />
            </UiFormItem>
          </UiForm>
          <template #actions>
            <UiButton size="sm" @click="saveCfg('mysql')">保存配置</UiButton>
            <UiButton size="sm" type="primary" @click="testConn('mysql')">测试连接</UiButton>
          </template>
        </UiPanel>

        <UiToolbar>
          <UiButton size="sm" @click="createUser('mysql')">创建用户</UiButton>
          <UiButton size="sm" @click="grant('mysql')">授权用户到库</UiButton>
          <template #end>
            <UiDropdown placement="bottomRight">
              <UiButton size="sm">更多<ArrowDown class="caret" /></UiButton>
              <template #overlay>
                <UiMenu>
                  <UiMenuItem danger :disabled="installingDb === 'uninstall'" @click="uninstallDb('mysql')">
                    卸载 MySQL/MariaDB
                  </UiMenuItem>
                </UiMenu>
              </template>
            </UiDropdown>
            <UiButton size="sm" type="primary" @click="createDb('mysql')">创建数据库</UiButton>
            <UiButton size="sm" :icon="Reload" @click="loadData">刷新</UiButton>
          </template>
        </UiToolbar>

        <div class="ui-grid ui-grid--2">
          <UiPanel title="数据库" :description="`${mysqlData.dbs.length} 个库`" :icon="CoinFill" flush>
            <UiTable :data="mysqlData.dbs" max-height="360" empty-title="暂无数据库">
              <UiColumn label="库名" min-width="160">
                <template #default="{ row }"><span class="ui-mono">{{ row.name }}</span></template>
              </UiColumn>
              <UiColumn label="操作" width="96" align="right">
                <template #default="{ row }">
                  <UiButton type="danger-ghost" size="sm" @click="dropDb('mysql', row.name)">删除</UiButton>
                </template>
              </UiColumn>
            </UiTable>
          </UiPanel>

          <UiPanel title="用户" :description="`${mysqlData.users.length} 个用户`" :icon="User" flush>
            <UiTable :data="mysqlData.users" max-height="360" empty-title="暂无用户">
              <UiColumn label="用户" min-width="110">
                <template #default="{ row }"><span class="ui-mono">{{ row.user }}</span></template>
              </UiColumn>
              <UiColumn label="主机" min-width="110">
                <template #default="{ row }"><span class="ui-mono">{{ row.host }}</span></template>
              </UiColumn>
              <UiColumn label="操作" width="96" align="right">
                <template #default="{ row }">
                  <UiButton type="danger-ghost" size="sm" @click="dropUser('mysql', row)">删除</UiButton>
                </template>
              </UiColumn>
            </UiTable>
          </UiPanel>
        </div>
      </template>
    </template>

    <!-- ================= PostgreSQL ================= -->
    <template v-else-if="engine === 'pg'">
      <UiAlert v-if="pgMissing" tone="warn" title="PostgreSQL 服务未运行">
        探测 {{ pg.host }}:{{ pg.port }} 无监听（服务未安装或未启动）。可通过「软件商店」或系统包管理器安装 PostgreSQL
        后，在此保存连接配置。
        <div class="ui-row ui-mt-2">
          <UiButton type="danger" :loading="installingDb === 'uninstall'" @click="uninstallDb('postgresql')">
            卸载 PostgreSQL / 清理残留
          </UiButton>
        </div>
      </UiAlert>

      <template v-else>
        <UiPanel title="连接配置" description="主机 / 端口 / 账号，保存后立即生效" :icon="Setting">
          <UiForm layout="inline" @submit.prevent>
            <UiFormItem label="主机">
              <UiInput v-model="pg.host" style="width: 150px" />
            </UiFormItem>
            <UiFormItem label="端口">
              <UiInputNumber v-model="pg.port" :min="1" style="width: 134px" />
            </UiFormItem>
            <UiFormItem label="用户">
              <UiInput v-model="pg.user" style="width: 140px" />
            </UiFormItem>
            <UiFormItem label="密码">
              <UiInputPassword v-model="pg.password" style="width: 180px" />
            </UiFormItem>
          </UiForm>
          <template #actions>
            <UiButton size="sm" @click="saveCfg('pg')">保存配置</UiButton>
            <UiButton size="sm" type="primary" @click="testConn('pg')">测试连接</UiButton>
          </template>
        </UiPanel>

        <UiToolbar>
          <UiButton size="sm" @click="createUser('pg')">创建用户</UiButton>
          <UiButton size="sm" @click="grant('pg')">授权用户到库</UiButton>
          <template #end>
            <UiDropdown placement="bottomRight">
              <UiButton size="sm">更多<ArrowDown class="caret" /></UiButton>
              <template #overlay>
                <UiMenu>
                  <UiMenuItem danger :disabled="installingDb === 'uninstall'" @click="uninstallDb('postgresql')">
                    卸载 PostgreSQL
                  </UiMenuItem>
                </UiMenu>
              </template>
            </UiDropdown>
            <UiButton size="sm" type="primary" @click="createDb('pg')">创建数据库</UiButton>
            <UiButton size="sm" :icon="Reload" @click="loadData">刷新</UiButton>
          </template>
        </UiToolbar>

        <div class="ui-grid ui-grid--2">
          <UiPanel title="数据库" :description="`${pgData.dbs.length} 个库`" :icon="CoinFill" flush>
            <UiTable :data="pgData.dbs" max-height="360" empty-title="暂无数据库">
              <UiColumn label="库名" min-width="160">
                <template #default="{ row }"><span class="ui-mono">{{ row }}</span></template>
              </UiColumn>
              <UiColumn label="操作" width="96" align="right">
                <template #default="{ row }">
                  <UiButton type="danger-ghost" size="sm" @click="dropDb('pg', row)">删除</UiButton>
                </template>
              </UiColumn>
            </UiTable>
          </UiPanel>

          <UiPanel title="角色" :description="`${pgData.users.length} 个角色`" :icon="User" flush>
            <UiTable :data="pgData.users" max-height="360" empty-title="暂无角色">
              <UiColumn label="角色" min-width="160">
                <template #default="{ row }"><span class="ui-mono">{{ row }}</span></template>
              </UiColumn>
              <UiColumn label="操作" width="96" align="right">
                <template #default="{ row }">
                  <UiButton type="danger-ghost" size="sm" @click="dropUser('pg', row)">删除</UiButton>
                </template>
              </UiColumn>
            </UiTable>
          </UiPanel>
        </div>
      </template>
    </template>

    <!-- ================= 备份管理 ================= -->
    <template v-else>
      <UiPanel title="数据库备份" description="选择库后立即 dump；计划任务可定时自动备份" :icon="Folder">
        <UiToolbar>
          <UiSelect
            v-model="backupDb"
            size="sm"
            filterable
            placeholder="选择要备份的数据库"
            style="width: 280px"
          >
            <UiOptGroup v-if="mysqlData.dbs.length" label="MySQL">
              <UiOption
                v-for="d in mysqlData.dbs"
                :key="'m' + d.name"
                :value="'mysql:' + d.name"
                :label="`${d.name}（MySQL）`"
              />
            </UiOptGroup>
            <UiOptGroup v-if="pgData.dbs.length" label="PostgreSQL">
              <UiOption
                v-for="d in pgData.dbs"
                :key="'p' + d"
                :value="'pg:' + d"
                :label="`${d}（PG）`"
              />
            </UiOptGroup>
          </UiSelect>
          <template #end>
            <UiButton size="sm" type="primary" :loading="backupRunning" @click="runBackup">立即备份</UiButton>
            <UiButton size="sm" :icon="Reload" @click="loadBackups">刷新列表</UiButton>
          </template>
        </UiToolbar>

        <UiTable
          :data="backupFiles"
          :loading="bkLoading"
          max-height="360"
          empty-title="暂无备份"
          empty-description="选择数据库后点击「立即备份」，dump 为 gzip 压缩 SQL。"
        >
          <UiColumn label="文件" min-width="300">
            <template #default="{ row }"><span class="ui-mono">{{ row.file }}</span></template>
          </UiColumn>
          <UiColumn label="大小" width="110" align="right">
            <template #default="{ row }"><span class="ui-mono">{{ fmtSize(row.size) }}</span></template>
          </UiColumn>
          <UiColumn label="时间" width="180">
            <template #default="{ row }"><span class="ui-mono ui-muted">{{ row.time }}</span></template>
          </UiColumn>
          <UiColumn label="操作" width="150" align="right">
            <template #default="{ row }">
              <UiButton type="text" size="sm" @click="downloadBackup(row)">下载</UiButton>
              <UiButton type="danger-ghost" size="sm" @click="deleteBackup(row)">删除</UiButton>
            </template>
          </UiColumn>
        </UiTable>

        <UiAlert tone="neutral">
          备份文件存于服务器 data/backups/ 目录，dump 经 gzip 压缩；计划任务可定时自动备份。
        </UiAlert>
      </UiPanel>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { toast, confirmBox, promptBox } from '../ui/feedback'
import { ArrowDown, CoinFill, Folder, Reload, Setting, User } from '../ui/icons'
import api from '../api'

const ENGINES = [
  { value: 'mysql', label: 'MySQL' },
  { value: 'pg', label: 'PostgreSQL' },
  { value: 'backup', label: '备份管理' }
]

const engine = ref('mysql')
const mysql = reactive<any>({ host: '127.0.0.1', port: 3306, user: 'root', password: '' })
const pg = reactive<any>({ host: '127.0.0.1', port: 5432, user: 'postgres', password: '', ssl_mode: 'disable' })
const mysqlData = reactive<any>({ dbs: [], users: [] })
const pgData = reactive<any>({ dbs: [], users: [] })

const backupDb = ref('')
const backupFiles = ref<any[]>([])
const backupRunning = ref(false)
const bkLoading = ref(false)

// ---- 数据库服务状态与一键安装 ----
const dbStatus = ref<any>({})
const mysqlMissing = ref(false)
const pgMissing = ref(false)
const installingDb = ref<string | false>(false)

const svc = computed<{ tone: 'ok' | 'warn' | 'neutral'; label: string }>(() => {
  if (engine.value === 'mysql') {
    return mysqlMissing.value
      ? { tone: 'warn', label: 'MySQL / MariaDB 未运行' }
      : { tone: 'ok', label: 'MySQL / MariaDB 已就绪' }
  }
  if (engine.value === 'pg') {
    return pgMissing.value
      ? { tone: 'warn', label: 'PostgreSQL 未运行' }
      : { tone: 'ok', label: 'PostgreSQL 已就绪' }
  }
  return { tone: 'neutral', label: `${backupFiles.value.length} 个备份文件` }
})

function fmtSize(n: number) {
  if (n >= 1048576) return (n / 1048576).toFixed(1) + ' MB'
  if (n >= 1024) return (n / 1024).toFixed(1) + ' KB'
  return n + ' B'
}

async function runBackup() {
  const v = backupDb.value || ''
  const i = v.indexOf(':')
  if (i < 0) {
    toast.warning('请先选择要备份的数据库')
    return
  }
  const engine = v.slice(0, i)
  const database = v.slice(i + 1)
  backupRunning.value = true
  try {
    const d: any = await api.post('/dbmgr/backup', { engine, database }, { timeout: 1200000 })
    toast.success('备份完成：' + (d.file || ''))
    loadBackups()
  } finally {
    backupRunning.value = false
  }
}

async function loadBackups() {
  bkLoading.value = true
  try {
    backupFiles.value = (await api.get('/dbmgr/backup/list')) as any
  } finally {
    bkLoading.value = false
  }
}

function downloadBackup(row: any) {
  window.open('/api/dbmgr/backup/download?file=' + encodeURIComponent(row.file))
}

async function deleteBackup(row: any) {
  try {
    await confirmBox({ title: '删除备份', content: `确认删除备份「${row.file}」？`, danger: true })
  } catch {
    return
  }
  await api.delete('/dbmgr/backup', { params: { file: row.file } })
  toast.success('已删除')
  loadBackups()
}

async function loadCfg() {
  const cfg: any = await api.get('/dbmgr/config')
  Object.assign(mysql, cfg.mysql, { password: '' })
  Object.assign(pg, cfg.pg, { password: '' })
}

async function saveCfg(e: string) {
  if (e === 'mysql') await api.post('/dbmgr/mysql-config', { ...mysql })
  else await api.post('/dbmgr/pg-config', { ...pg })
  toast.success('已保存')
}

async function testConn(e: string) {
  await saveCfg(e)
  await api.post('/dbmgr/test', { engine: e })
  toast.success('连接成功')
}

async function loadData() {
  if (engine.value === 'mysql') {
    if (!(dbStatus.value?.mysql?.installed)) {
      mysqlMissing.value = true
      return
    }
    mysqlMissing.value = false
    const d1: any = await api.get('/dbmgr/mysql/databases')
    if (d1 && typeof d1 === 'object' && d1.installed === false) {
      mysqlMissing.value = true
      return
    }
    mysqlData.dbs = d1
    mysqlData.users = (await api.get('/dbmgr/mysql/users')) as any
  } else {
    if (!(dbStatus.value?.pg?.installed)) {
      pgMissing.value = true
      return
    }
    pgMissing.value = false
    const d1: any = await api.get('/dbmgr/pg/databases')
    if (d1 && typeof d1 === 'object' && d1.installed === false) {
      pgMissing.value = true
      return
    }
    pgData.dbs = d1
    pgData.users = (await api.get('/dbmgr/pg/users')) as any
  }
}

async function loadStatus() {
  try {
    dbStatus.value = await api.get('/dbmgr/status')
  } catch {
    dbStatus.value = {}
  }
}

async function installDb(kind: 'mysql' | 'mariadb') {
  installingDb.value = kind
  try {
    const r: any = await api.post('/dbmgr/install-' + kind, {}, { timeout: 1500000 })
    toast.success(r?.message || '安装完成')
    await loadStatus()
    loadCfg()
    loadData()
  } finally {
    installingDb.value = false
  }
}

async function uninstallDb(engine: 'mysql' | 'postgresql') {
  const label = engine === 'mysql' ? 'MySQL/MariaDB' : 'PostgreSQL'
  try {
    await confirmBox({
      title: '卸载服务',
      content: '确认卸载 ' + label + ' 服务？数据库管理功能将不可用。',
      danger: true
    })
  } catch {
    return
  }
  let removeData = false
  try {
    await confirmBox({
      title: '删除数据',
      content: '是否同时删除数据目录（/var/lib 下全部库文件，不可恢复）？',
      okText: '删除数据',
      cancelText: '保留数据',
      danger: true
    })
    removeData = true
  } catch {
    removeData = false
  }
  installingDb.value = 'uninstall'
  try {
    const r: any = await api.post('/dbmgr/uninstall', { engine, remove_data: removeData }, { timeout: 620000 })
    toast.success(r?.message || '卸载完成')
    await loadStatus()
    loadCfg()
    loadData()
  } finally {
    installingDb.value = false
  }
}

async function ask(title: string, msg: string, def = ''): Promise<string | null> {
  try {
    const r = await promptBox({ title, content: msg, value: def })
    return r.value
  } catch {
    return null
  }
}

async function askPwd(title: string): Promise<string | null> {
  try {
    const r = await promptBox({ title, content: '输入密码（至少 6 位）', type: 'password' })
    return r.value
  } catch {
    return null
  }
}

async function createDb(e: string) {
  const name = await ask('创建数据库', '输入数据库名（字母数字下划线）')
  if (!name) return
  await api.post(`/dbmgr/${e}/databases`, { name })
  toast.success('已创建')
  loadData()
}

async function dropDb(e: string, name: string) {
  try {
    await confirmBox({ title: '高危操作', content: `确认删除数据库「${name}」？数据不可恢复！`, danger: true })
  } catch {
    return
  }
  await api.delete(`/dbmgr/${e}/databases/${name}`)
  loadData()
}

async function createUser(e: string) {
  const name = await ask('创建用户', e === 'mysql' ? '输入用户名' : '输入角色名')
  if (!name) return
  const pwd = await askPwd('创建用户')
  if (!pwd) return
  let host = '%'
  if (e === 'mysql') {
    const h = await ask('访问主机', '允许连接的主机（% 为任意）', '%')
    if (h == null) return
    host = h
  }
  if (e === 'mysql') await api.post('/dbmgr/mysql/users', { name, host, password: pwd })
  else await api.post('/dbmgr/pg/users', { name, password: pwd })
  toast.success('已创建')
  loadData()
}

async function dropUser(e: string, row: any) {
  try {
    await confirmBox({
      title: '确认',
      content: `确认删除用户「${e === 'mysql' ? row.user + '@' + row.host : row}」？`,
      danger: true
    })
  } catch {
    return
  }
  if (e === 'mysql') await api.delete(`/dbmgr/mysql/users/${row.user}/${row.host}`)
  else await api.delete(`/dbmgr/pg/users/${row}`)
  loadData()
}

async function grant(e: string) {
  const user = await ask('授权', '输入用户名')
  if (!user) return
  const db = await ask('授权', '输入数据库名')
  if (!db) return
  let host = '%'
  if (e === 'mysql') {
    const h = await ask('用户主机', '用户的主机（如 % 或 localhost）', '%')
    if (h == null) return
    host = h
  }
  if (e === 'mysql') await api.post('/dbmgr/mysql/grant', { user, host, db })
  else await api.post('/dbmgr/pg/grant', { user, db })
  toast.success('已授权')
}

watch(engine, () => loadData())
onMounted(loadBackups)
onMounted(async () => {
  await loadStatus()
  await loadCfg()
  loadData()
})
</script>

<style scoped>
.caret {
  font-size: 10px;
  margin-left: 2px;
}
</style>
