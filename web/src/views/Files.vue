<template>
  <div class="wm-page">

    <!-- 右栏：浏览与列表 -->
    <WmSectionCard title="文件浏览" :description="path" flush :icon="FolderOpenFill" :palette="C.amber">
      <template #actions>
        <span class="wm-text-muted wm-row-stats">共 {{ items.length }} 项</span>
      </template>

      <div class="files-pathbar">
        <div class="files-pathbar__address" title="点击输入路径，回车跳转" @click="startEdit">
          <button type="button" class="files-pathbar__root" title="根目录" @click.stop="goPath('/')"><FolderFill /></button>
          <template v-if="!pathEditing">
            <template v-for="(c, i) in crumbs" :key="c.p">
              <span v-if="i > 0" class="files-pathbar__sep">/</span>
              <button type="button" class="files-pathbar__seg" @click.stop="goPath(c.p)">{{ c.name }}</button>
            </template>
            <button type="button" class="files-pathbar__edit" title="编辑路径" @click.stop="startEdit"><Edit /></button>
          </template>
          <a-input
            v-else
            ref="pathEl"
            v-model:value="pathInput"
            size="small"
            placeholder="输入绝对路径，回车跳转，Esc 取消"
            @keyup.enter="applyPath"
            @keydown.esc.stop="pathEditing = false"
            @blur="onPathBlur"
          />
        </div>
        <a-button size="small" class="files-pathbar__parent" :disabled="isRoot" title="返回上级目录" @click="goPath(parentPath(path))">
          <span class="files-pathbar__parent-icon">↰</span>上级目录
        </a-button>
      </div>

      <WmToolbar>
        <a-upload :custom-request="doUpload" :show-upload-list="false">
          <a-button size="small">上传文件</a-button>
        </a-upload>
        <a-dropdown :disabled="!selection.length">
          <a-button size="small" :disabled="!selection.length">批量操作<span class="wm-icon wm-dd-icon"><ArrowDown /></span></a-button>
          <template #overlay>
            <a-menu>
              <a-menu-item key="zip" @click="compress('zip')">压缩为 .zip</a-menu-item>
              <a-menu-item key="targz" @click="compress('targz')">压缩为 .tar.gz</a-menu-item>
              <a-menu-divider />
              <a-menu-item key="del" danger @click="delSelected">删除选中</a-menu-item>
            </a-menu>
          </template>
        </a-dropdown>
        <template #end>
          <a-button type="primary" size="small" @click="mkdir">新建目录</a-button>
          <a-button size="small" @click="load">刷新</a-button>
        </template>
        <template #note v-if="selection.length">已选中 {{ selection.length }} 项，可批量压缩或删除。</template>
      </WmToolbar>

      <WmTable ref="fileTable" :data="items" row-key="path" v-loading="loading" size="small" @selection-change="(v: any) => (selection = v)" empty-title="此目录为空" empty-description="可上传文件、新建目录，或在上方输入路径跳转。">
        <template #empty>
          <WmEmptyState compact title="此目录为空" description="可上传文件、新建目录，或在上方输入绝对路径跳转。">
            <template #action>
              <a-button type="primary" size="small" @click="mkdir">新建目录</a-button>
            </template>
          </WmEmptyState>
        </template>
        <WmColumn type="selection" width="42" />
        <WmColumn label="名称" min-width="300">
          <template #default="{ row }">
            <a v-if="row.is_dir" @click="enter(row)" class="wm-link"><span class="wm-icon"><FolderFill /></span>&nbsp;{{ row.name }}</a>
            <span v-else>{{ row.name }}</span>
          </template>
        </WmColumn>
        <WmColumn label="大小" width="110"><template #default="{ row }"><span class="wm-mono">{{ row.is_dir ? '-' : fmtBytes(row.size) }}</span></template></WmColumn>
        <WmColumn prop="mode" label="权限" width="110"><template #default="{ row }"><span class="wm-mono">{{ row.mode }}</span></template></WmColumn>
        <WmColumn prop="owner" label="属主" width="110" />
        <WmColumn label="修改时间" width="170"><template #default="{ row }"><span class="wm-mono">{{ fmtTime(row.mtime) }}</span></template></WmColumn>
        <WmColumn label="操作" width="170" fixed="right">
          <template #default="{ row }">
            <a-button v-if="row.is_dir" type="link" size="small" @click="enter(row)">打开</a-button>
            <a-button v-if="!row.is_dir && row.size <= 2 * 1024 * 1024" type="link" size="small" @click="edit(row)">编辑</a-button>
            <a-button v-if="!row.is_dir" type="link" size="small" @click="download(row)">下载</a-button>
            <a-dropdown>
              <a-button type="link" size="small">更多<span class="wm-icon wm-dd-icon"><ArrowDown /></span></a-button>
              <template #overlay>
                <a-menu>
                  <a-menu-item v-if="isArchive(row.name)" key="unzip" @click="decompress(row)">解压</a-menu-item>
                  <a-menu-item key="rename" @click="rename(row)">重命名</a-menu-item>
                  <a-menu-item key="del" danger @click="delOne(row)">删除</a-menu-item>
                </a-menu>
              </template>
            </a-dropdown>
          </template>
        </WmColumn>
      </WmTable>
    </WmSectionCard>

    <a-modal v-model:open="editDlg" :title="`编辑 - ${editPath}`" width="860px">
      <a-textarea v-model:value="editContent" :rows="18" class="wm-mono" style="font-size: 12px" />
      <template #footer>
        <a-button @click="editDlg = false">取消</a-button>
        <a-button type="primary" @click="saveEdit">保存</a-button>
      </template>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from '../antd-compat'
import { FolderFill, FolderOpenFill, Edit, ArrowDown } from '../antd-compat'
import api from '../api'
import { fmtBytes, fmtTime } from '../utils'

// 彩色模块色板
const C = {
  amber: { color: 'var(--wm-p-amber)', soft: 'var(--wm-p-amber-soft)' }
}

const path = ref('/')
const pathInput = ref('/')
const items = ref<any[]>([])
const loading = ref(false)
const selection = ref<any[]>([])
const fileTable = ref<{ clearSelection: () => void } | null>(null)
let loadSequence = 0
onBeforeUnmount(() => { loadSequence++ })
const pathEditing = ref(false)
const pathEl = ref()
const isRoot = computed(() => path.value === '/' || /^[A-Za-z]:[\\/]?$/.test(path.value))

const crumbs = computed(() => {
  const parts = path.value.split('/').filter(Boolean)
  const arr = [{ name: '/', p: '/' }]
  let acc = ''
  for (const seg of parts) {
    acc += '/' + seg
    arr.push({ name: seg, p: acc })
  }
  return arr
})

function isArchive(name: string) {
  const n = name.toLowerCase()
  return n.endsWith('.zip') || n.endsWith('.tar.gz') || n.endsWith('.tgz')
}

function parentPath(p: string) {
  p = p.replace(/[\\/]+$/, '')
  const i = Math.max(p.lastIndexOf('\\'), p.lastIndexOf('/'))
  if (i <= 0) return /^[A-Za-z]:/.test(p) ? p : '/'
  let np = p.slice(0, i)
  if (/^[A-Za-z]:$/.test(np)) np += '/'
  if (np === '') np = '/'
  return np
}

async function load() {
  const sequence = ++loadSequence
  const requestedPath = path.value
  selection.value = []
  fileTable.value?.clearSelection()
  items.value = [] // 读取期间不能选中上一个目录的行
  loading.value = true
  try {
    const d: any = await api.get('/files/list', { params: { path: requestedPath } })
    if (sequence !== loadSequence) return
    path.value = d.path
    pathInput.value = d.path
    items.value = d.items
  } catch (e) {
    if (sequence === loadSequence) throw e
  } finally {
    if (sequence === loadSequence) loading.value = false
  }
}

function enter(row: any) {
  path.value = row.path
  load()
}

function goPath(p: string) {
  path.value = p
  pathEditing.value = false
  load()
}

function applyPath() {
  const prev = path.value
  path.value = pathInput.value.trim() || '/'
  const pending = load()
  const sequence = loadSequence
  pending.then(() => {
    if (sequence === loadSequence) pathEditing.value = false
  }).catch(() => {
    if (sequence !== loadSequence) return
    // 无效路径：axios 拦截器已提示后端错误，这里回滚到原目录并保留输入态
    path.value = prev
    pathInput.value = prev
  })
}

function startEdit() {
  if (pathEditing.value) return
  pathInput.value = path.value
  pathEditing.value = true
  nextTick(() => {
    const el: any = pathEl.value
    el?.focus?.()
    el?.input?.select?.()
  })
}

function onPathBlur() {
  pathEditing.value = false
}

async function ask(title: string, msg: string, ph = ''): Promise<string | null> {
  try {
    const r: any = await ElMessageBox.prompt(msg, title, { inputValue: ph })
    return r.value
  } catch {
    return null
  }
}

async function ok(msg: string): Promise<boolean> {
  try {
    await ElMessageBox.confirm(msg, '确认', { type: 'warning' })
    return true
  } catch {
    return false
  }
}

async function mkdir() {
  const v = await ask('新建目录', '输入目录名称')
  if (!v) return
  await api.post('/files/mkdir', { path: path.value, name: v })
  load()
}

async function rename(row: any) {
  const v = await ask('重命名', '输入新名称', row.name)
  if (!v || v === row.name) return
  await api.post('/files/rename', { path: row.path, name: v })
  load()
}

async function delOne(row: any) {
  if (!(await ok(`确认删除「${row.name}」？将移入面板回收站`))) return
  await api.post('/files/delete', { paths: [row.path] })
  load()
}

async function delSelected() {
  const paths = selection.value.map((s: any) => s.path)
  if (!paths.length) return
  if (!(await ok(`确认删除选中的 ${paths.length} 项？将移入面板回收站`))) return
  await api.post('/files/delete', { paths })
  load()
}

async function compress(fmt: string) {
  const paths = selection.value.map((s: any) => s.path)
  if (!paths.length) return
  const r: any = await api.post('/files/compress', { paths, format: fmt })
  ElMessage.success('已生成: ' + r.path)
  load()
}

async function decompress(row: any) {
  const r: any = await api.post('/files/decompress', { path: row.path })
  ElMessage.success('已解压到: ' + r.path)
  load()
}

const editDlg = ref(false)
const editPath = ref('')
const editContent = ref('')

async function edit(row: any) {
  const d: any = await api.get('/files/read', { params: { path: row.path } })
  editPath.value = row.path
  editContent.value = d.content
  editDlg.value = true
}

async function saveEdit() {
  await api.post('/files/save', { path: editPath.value, content: editContent.value })
  ElMessage.success('已保存')
  editDlg.value = false
  load()
}

function download(row: any) {
  const a = document.createElement('a')
  a.href = `/api/files/download?path=${encodeURIComponent(row.path)}`
  a.click()
}

async function doUpload(opt: any) {
  const file: File = opt.file
  const CHUNK = 5 * 1024 * 1024
  if (file.size <= CHUNK) {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('path', path.value)
    await api.post('/files/upload', fd, { headers: { 'Content-Type': 'multipart/form-data' } })
    ElMessage.success('上传完成')
    load()
    return
  }
  // 大文件分片上传（5MB/片，body 直传原始字节）
  const uploadId = (crypto.randomUUID?.() || Math.random().toString(16).slice(2)).replace(/-/g, '').padEnd(32, '0').slice(0, 32)
  const total = Math.ceil(file.size / CHUNK)
  const target = path.value.replace(/\/+$/, '') + '/' + file.name
  for (let i = 0; i < total; i++) {
    const blob = file.slice(i * CHUNK, (i + 1) * CHUNK)
    await api.post(
      `/files/upload-chunk?path=${encodeURIComponent(target)}&upload_id=${uploadId}&index=${i}`,
      blob,
      { headers: { 'Content-Type': 'application/octet-stream' }, timeout: 600000 }
    )
    ElMessage.success(`上传中 ${i + 1}/${total} 片`)
  }
  const d: any = await api.post('/files/upload-finish', { path: target, upload_id: uploadId, total }, { timeout: 300000 })
  ElMessage.success('上传完成（' + ((d.size || 0) / 1048576).toFixed(1) + ' MB）')
  load()
}

// 支持 /files?path=/www/wwwroot/xxx 深链（网站页根目录跳转）
const route = useRoute()
onMounted(() => {
  const qp = route.query.path
  // 兼容绝对与相对深链（MC 实例页传 data/mcservers/<name>，后端按工作目录解析并回绝对路径）
  if (typeof qp === 'string' && qp) {
    path.value = qp
    pathInput.value = qp
  }
  load()
})
</script>

<style scoped>
.files-pathbar {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0 var(--wm-s5) var(--wm-s3);
}
.files-pathbar__address {
  display: flex;
  align-items: center;
  flex: 1;
  min-width: 0;
  padding: 4px 6px;
  overflow-x: auto;
  border: 1px solid var(--wm-line);
  border-radius: 8px;
  background: var(--wm-surface-2);
  cursor: text;
  transition: border-color var(--wm-dur-fast), box-shadow var(--wm-dur-fast);
}
.files-pathbar__address:hover { border-color: var(--wm-line-strong); }
.files-pathbar__address:focus-within {
  border-color: var(--wm-primary);
  box-shadow: 0 0 0 3px var(--wm-primary-ring);
}
.files-pathbar__root,
.files-pathbar__edit {
  display: inline-grid;
  place-items: center;
  width: 26px;
  height: 26px;
  flex: 0 0 26px;
  padding: 0;
  border: 0;
  border-radius: 5px;
  background: transparent;
  cursor: pointer;
}
.files-pathbar__root { color: #d69a00; font-size: 15px; }
.files-pathbar__edit { color: var(--wm-ink-3); font-size: 13px; }
.files-pathbar__root:hover,
.files-pathbar__edit:hover { background: var(--wm-surface-3); }
.files-pathbar__sep { margin: 0 1px; color: var(--wm-ink-3); font-family: var(--wm-font-mono); }
.files-pathbar__seg {
  flex: 0 0 auto;
  max-width: 220px;
  padding: 3px 5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  border: 0;
  border-radius: 5px;
  color: var(--wm-ink-2);
  background: transparent;
  font-family: var(--wm-font-mono);
  font-size: 12px;
  cursor: pointer;
}
.files-pathbar__seg:hover { color: var(--wm-primary); background: var(--wm-primary-soft); }
.files-pathbar__seg:last-of-type { color: var(--wm-ink); font-weight: 600; }
.files-pathbar__address .ant-input {
  min-width: 180px;
  flex: 1;
  border-color: transparent;
  background: var(--wm-surface);
  font-family: var(--wm-font-mono);
  font-size: 12px;
}
.files-pathbar__parent {
  flex: 0 0 auto;
  color: var(--wm-ink-2);
  font-size: 12px;
}
.files-pathbar__parent-icon { margin-right: 4px; font-size: 16px; vertical-align: -1px; }

@media (max-width: 620px) {
  .files-pathbar { align-items: stretch; flex-direction: column; }
  .files-pathbar__parent { align-self: flex-end; }
  .files-pathbar__address .ant-input { min-width: 120px; }
}
</style>
