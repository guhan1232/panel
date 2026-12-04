<template>
  <div class="fx">
    <!-- 左栏：目录树 -->
    <aside class="fx-side" :class="{ 'is-open': sideOpen }">
      <header class="fx-side__head">
        <span class="fx-side__title"><FolderOpenOutlined /> 目录</span>
        <button type="button" class="fx-ibtn" title="刷新目录树" @click="refreshTree"><ReloadOutlined /></button>
      </header>
      <div class="fx-side__body">
        <FileTree ref="treeRef" :path="path" @select="onTreeSelect" />
      </div>
      <footer class="fx-side__foot">
        <button type="button" class="fx-btn fx-btn--ghost" @click="binOpen = true">
          <RestOutlined /> 回收站
        </button>
      </footer>
    </aside>

    <!-- 右栏：浏览与操作 -->
    <section class="fx-main">
      <header class="fx-bar">
        <div class="fx-bar__nav">
          <button type="button" class="fx-ibtn" :disabled="navIndex <= 0" title="后退" @click="back"><ArrowLeftOutlined /></button>
          <button type="button" class="fx-ibtn" :disabled="navIndex >= navHistory.length - 1" title="前进" @click="forward"><ArrowRightOutlined /></button>
          <button type="button" class="fx-ibtn" :disabled="isRoot" title="上级目录" @click="goPath(parentPath(path))"><ArrowUpOutlined /></button>
        </div>

        <div class="fx-addr" title="点击输入路径，回车跳转" @click="startEdit">
          <button type="button" class="fx-addr__root" title="根目录" @click.stop="goPath('/')"><HomeOutlined /></button>
          <template v-if="!pathEditing">
            <template v-for="(c, i) in crumbs" :key="c.p">
              <span class="fx-addr__sep">/</span>
              <button
                type="button"
                class="fx-addr__seg"
                :class="{ 'is-last': i === crumbs.length - 1 }"
                :title="c.p"
                @click.stop="goPath(c.p)"
              >{{ c.name }}</button>
            </template>
            <button type="button" class="fx-addr__edit" title="输入路径" @click.stop="startEdit"><EditOutlined /></button>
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

        <div class="fx-bar__right">
          <a-input
            v-model:value="keyword"
            size="small"
            allow-clear
            placeholder="过滤当前目录"
            class="fx-search"
          >
            <template #prefix><SearchOutlined /></template>
          </a-input>
          <div class="fx-seg">
            <button type="button" :class="{ 'is-on': view === 'table' }" title="列表视图" @click="view = 'table'">
              <UnorderedListOutlined />
            </button>
            <button type="button" :class="{ 'is-on': view === 'grid' }" title="图标视图" @click="view = 'grid'">
              <AppstoreOutlined />
            </button>
          </div>
          <button type="button" class="fx-ibtn" title="刷新" @click="reload"><ReloadOutlined /></button>
        </div>
      </header>

      <div class="fx-tools">
        <div class="fx-tools__group">
          <button type="button" class="fx-btn fx-btn--primary" @click="pickFiles"><UploadOutlined /> 上传文件</button>
          <button type="button" class="fx-btn" @click="mkdir"><FolderAddOutlined /> 新建目录</button>
          <button type="button" class="fx-btn" @click="newFile"><FileAddOutlined /> 新建文件</button>
          <button type="button" class="fx-btn" :disabled="!clipboard" @click="paste">
            <SnippetsOutlined /> 粘贴<template v-if="clipboard">（{{ clipboard.items.length }}）</template>
          </button>
          <button type="button" class="fx-btn" @click="openSearch"><SearchOutlined /> 全盘搜索</button>
        </div>
        <div class="fx-tools__group">
          <a-dropdown :disabled="!selection.length">
            <button type="button" class="fx-btn" :disabled="!selection.length">
              <CompressOutlined /> 压缩<span class="fx-caret"><DownOutlined /></span>
            </button>
            <template #overlay>
              <a-menu>
                <a-menu-item key="zip" @click="compress('zip')">压缩为 .zip</a-menu-item>
                <a-menu-item key="targz" @click="compress('targz')">压缩为 .tar.gz</a-menu-item>
              </a-menu>
            </template>
          </a-dropdown>
          <button type="button" class="fx-btn fx-btn--danger" :disabled="!selection.length" @click="delSelected">
            <DeleteOutlined /> 删除
          </button>
        </div>
        <div class="fx-tools__end">
          <span v-if="selection.length" class="fx-tools__sel">已选 {{ selection.length }} 项</span>
          <button type="button" class="fx-btn fx-btn--ghost fx-only-mobile" @click="sideOpen = !sideOpen">
            <FolderOpenOutlined /> 目录
          </button>
        </div>
      </div>

      <div
        class="fx-body"
        :class="{ 'is-drop': dragging }"
        @dragenter.prevent="dragging = true"
        @dragover.prevent
        @dragleave.prevent="dragging = false"
        @drop.prevent="onDrop"
      >
        <div v-if="loading" class="fx-mask"><span class="fx-spin" /></div>
        <div v-if="dragging" class="fx-drop"><UploadOutlined /> 松开鼠标，上传到当前目录</div>

        <table v-if="view === 'table'" class="fx-table">
          <thead>
            <tr>
              <th class="fx-table__check">
                <button
                  type="button"
                  class="fx-check"
                  :class="{ 'is-on': allSelected, 'is-half': someSelected }"
                  title="全选 / 取消全选"
                  @click="toggleAll"
                ><CheckOutlined v-if="allSelected" /></button>
              </th>
              <th class="fx-table__name" @click="sortBy('name')">
                名称 <span class="fx-sort" :class="{ 'is-on': sortKey === 'name' }"><SortAscendingOutlined v-if="sortKey !== 'name' || sortAsc" /><SortDescendingOutlined v-else /></span>
              </th>
              <th class="fx-table__num" @click="sortBy('size')">
                大小 <span class="fx-sort" :class="{ 'is-on': sortKey === 'size' }"><SortAscendingOutlined v-if="sortKey !== 'size' || sortAsc" /><SortDescendingOutlined v-else /></span>
              </th>
              <th class="fx-table__mode">权限</th>
              <th class="fx-table__owner">属主</th>
              <th class="fx-table__num" @click="sortBy('mtime')">
                修改时间 <span class="fx-sort" :class="{ 'is-on': sortKey === 'mtime' }"><SortAscendingOutlined v-if="sortKey !== 'mtime' || sortAsc" /><SortDescendingOutlined v-else /></span>
              </th>
              <th class="fx-table__ops">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="row in visibleItems"
              :key="row.path"
              :class="{ 'is-selected': isSelected(row) }"
              @click="onRowClick(row, $event)"
              @dblclick="open(row)"
              @contextmenu="openRowMenu($event, row)"
            >
              <td class="fx-table__check" @click.stop>
                <button type="button" class="fx-check" :class="{ 'is-on': isSelected(row) }" @click="toggleRow(row)">
                  <CheckOutlined v-if="isSelected(row)" />
                </button>
              </td>
              <td class="fx-table__name">
                <div class="fx-name">
                  <FileIcon :name="row.name" :is-dir="row.is_dir" :link="row.link" />
                  <button type="button" class="fx-name__btn" :title="row.name" @click.stop="open(row)">{{ row.name }}</button>
                  <span v-if="row.link" class="fx-tag">链接</span>
                </div>
              </td>
              <td class="fx-table__num wm-mono">{{ row.is_dir ? '-' : fmtBytes(row.size) }}</td>
              <td class="fx-table__mode wm-mono">{{ row.mode }}</td>
              <td class="fx-table__owner">{{ row.owner }}</td>
              <td class="fx-table__num wm-mono">{{ fmtTime(row.mtime) }}</td>
              <td class="fx-table__ops" @click.stop>
                <button v-if="row.is_dir" type="button" class="fx-link" @click="open(row)">打开</button>
                <button v-else type="button" class="fx-link" @click="download(row)">下载</button>
                <button type="button" class="fx-link" @click="openRowMenu($event, row)">更多</button>
              </td>
            </tr>
          </tbody>
        </table>

        <div v-else class="fx-grid">
          <div
            v-for="row in visibleItems"
            :key="row.path"
            class="fx-tile"
            :class="{ 'is-selected': isSelected(row) }"
            :title="row.name"
            @click="onRowClick(row, $event)"
            @dblclick="open(row)"
            @contextmenu="openRowMenu($event, row)"
          >
            <FileIcon :name="row.name" :is-dir="row.is_dir" :link="row.link" size="lg" />
            <span class="fx-tile__name">{{ row.name }}</span>
            <span class="fx-tile__meta wm-mono">{{ row.is_dir ? '目录' : fmtBytes(row.size) }}</span>
          </div>
        </div>

        <div v-if="!loading && !visibleItems.length" class="fx-empty">
          <InboxOutlined class="fx-empty__ico" />
          <p>{{ keyword ? '没有匹配的文件' : '此目录为空' }}</p>
          <span>{{ keyword ? '换个关键词，或清空过滤条件。' : '可上传文件、拖入文件，或新建目录。' }}</span>
          <div class="fx-empty__actions">
            <button v-if="keyword" type="button" class="fx-btn" @click="keyword = ''">清空过滤</button>
            <button v-else type="button" class="fx-btn fx-btn--primary" @click="mkdir"><FolderAddOutlined /> 新建目录</button>
          </div>
        </div>
      </div>

      <footer class="fx-status">
        <span>{{ visibleItems.length }} 项</span>
        <span v-if="keyword">（过滤自 {{ items.length }} 项）</span>
        <span v-if="selection.length">· 已选 {{ selection.length }} 项 · {{ fmtBytes(selectedSize) }}</span>
        <span class="fx-status__path" :title="path">{{ path }}</span>
      </footer>
    </section>

    <!-- 行菜单（右键 / 更多） -->
    <div v-if="menu.open" class="fx-menu" :style="{ left: menu.x + 'px', top: menu.y + 'px' }" @click.stop>
      <button
        v-for="it in menuItems"
        :key="it.key"
        type="button"
        class="fx-menu__item"
        :class="{ 'is-danger': it.danger }"
        @click="runMenu(it.key)"
      >
        <component :is="it.icon" /> {{ it.label }}
      </button>
    </div>

    <!-- 上传队列 -->
    <div v-if="uploads.length" class="fx-uploads">
      <div class="fx-uploads__head">
        <span>上传队列（{{ uploads.length }}）</span>
        <button type="button" class="fx-link" @click="uploads = []">关闭</button>
      </div>
      <div v-for="t in uploads" :key="t.id" class="fx-uploads__row">
        <span class="fx-uploads__name" :title="t.name">{{ t.name }}</span>
        <span class="fx-uploads__state" :class="`is-${t.status}`">
          {{ t.status === 'done' ? '完成' : t.status === 'error' ? t.error : percent(t) + '%' }}
        </span>
        <div class="fx-uploads__bar"><i :style="{ width: percent(t) + '%' }" /></div>
      </div>
    </div>

    <input ref="fileEl" type="file" multiple hidden @change="onPick" />

    <!-- 文本编辑：自研 VS Code 风格全屏编辑器 -->
    <div v-if="tabs.length" class="fx-editor">
      <VscEditor
        :tabs="tabs"
        :active-path="activePath"
        :saving="editSaving"
        :entries="dirEntries"
        @change="onEditorChange"
        @save="saveTab"
        @save-all="saveAll"
        @close="closeTab"
        @close-all="closeAll"
        @activate="activePath = $event"
        @open="openTab"
      />
    </div>

    <!-- 预览 -->
    <a-modal v-model:open="previewDlg" :title="`预览 - ${previewRow?.name || ''}`" width="900px" :footer="null">
      <div class="fx-preview">
        <div v-if="previewLoading" class="fx-preview__hint">正在读取…</div>
        <div v-else-if="previewError" class="fx-preview__hint is-error">{{ previewError }}</div>
        <img v-else-if="previewUrl" :src="previewUrl" :alt="previewRow?.name" class="fx-preview__img" />
        <pre v-else class="fx-preview__text wm-mono">{{ previewText }}</pre>
      </div>
      <div class="fx-preview__foot">
        <button v-if="previewRow && !previewRow.is_dir" type="button" class="fx-btn" @click="download(previewRow)">
          <DownloadOutlined /> 下载
        </button>
        <button
          v-if="previewRow && !previewRow.is_dir && !previewRow.link && previewRow.size <= 2 * 1024 * 1024"
          type="button"
          class="fx-btn fx-btn--primary"
          @click="editFromPreview"
        ><EditOutlined /> 编辑</button>
      </div>
    </a-modal>

    <!-- 属性与权限 -->
    <a-modal v-model:open="propDlg" title="属性与权限" width="520px" :footer="null">
      <div v-if="propRow" class="fx-props">
        <div class="fx-props__row"><span>名称</span><b :title="propRow.name">{{ propRow.name }}</b></div>
        <div class="fx-props__row"><span>路径</span><b class="wm-mono" :title="propRow.path">{{ propRow.path }}</b></div>
        <div class="fx-props__row"><span>类型</span><b>{{ propRow.is_dir ? '目录' : propRow.link ? '符号链接' : '文件' }}</b></div>
        <div class="fx-props__row"><span>大小</span><b class="wm-mono">{{ propRow.is_dir ? '-' : fmtBytes(propRow.size) }}</b></div>
        <div class="fx-props__row"><span>属主</span><b>{{ propRow.owner }}</b></div>
        <div class="fx-props__row"><span>修改时间</span><b class="wm-mono">{{ fmtTime(propRow.mtime) }}</b></div>
        <div class="fx-props__row">
          <span>权限</span>
          <b class="fx-props__mode">
            <a-input v-model:value="propMode" size="small" style="width: 110px" placeholder="如 644" />
            <span class="wm-mono fx-props__raw">{{ propRow.mode }}</span>
          </b>
        </div>
        <div class="fx-props__foot">
          <button type="button" class="fx-btn fx-btn--primary" :disabled="propSaving" @click="saveMode">保存权限</button>
        </div>
      </div>
    </a-modal>

    <!-- 全盘搜索（按文件名遍历所有磁盘/卷） -->
    <a-modal v-model:open="searchDlg" title="全盘搜索文件" width="860px" :footer="null">
      <div class="fx-gs">
        <div class="fx-gs__bar">
          <a-input
            v-model:value="searchQ"
            allow-clear
            placeholder="输入文件名（支持 * ? 通配符），回车开始搜索"
            @keyup.enter="runSearch"
          >
            <template #prefix><SearchOutlined /></template>
          </a-input>
          <a-checkbox v-model:checked="searchDirs">包含目录</a-checkbox>
          <button
            type="button"
            class="fx-btn fx-btn--primary"
            :disabled="searchLoading || !searchQ.trim()"
            @click="runSearch"
          >{{ searchLoading ? '搜索中…' : '搜索' }}</button>
        </div>

        <div v-if="searchInfo" class="fx-gs__info">
          扫描 {{ searchInfo.scanned }} 项 · 命中 {{ searchItems.length }} 项 · 耗时 {{ searchInfo.elapsed_ms }} ms
          <span v-if="searchInfo.truncated">· 已提前停止（达到结果或扫描上限）</span>
        </div>

        <div v-if="searchLoading" class="fx-gs__hint">正在遍历所有磁盘…</div>
        <div v-else-if="!searchRan" class="fx-gs__hint">只匹配文件名，不读取文件内容。</div>
        <div v-else-if="!searchItems.length" class="fx-gs__hint">没有匹配的文件</div>
        <div v-else class="fx-gs__list">
          <div v-for="it in searchItems" :key="it.path" class="fx-gs__item">
            <FileIcon :name="it.name" :is-dir="it.is_dir" :link="it.link" />
            <div class="fx-gs__meta">
              <div class="fx-gs__name" :title="it.name">{{ it.name }}</div>
              <div class="fx-gs__path wm-mono" :title="it.path">{{ it.path }}</div>
            </div>
            <span class="fx-gs__num wm-mono">{{ it.is_dir ? '目录' : fmtBytes(it.size) }}</span>
            <span class="fx-gs__num wm-mono">{{ fmtTime(it.mtime) }}</span>
            <button type="button" class="fx-link" @click="locateResult(it)">定位</button>
            <button v-if="!it.is_dir" type="button" class="fx-link" @click="editResult(it)">编辑</button>
          </div>
        </div>
      </div>
    </a-modal>

    <RecyclePanel v-model:open="binOpen" @changed="reload" />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import {
  AppstoreOutlined, ArrowLeftOutlined, ArrowRightOutlined, ArrowUpOutlined, CheckOutlined,
  CompressOutlined, CopyOutlined, DeleteOutlined, DownOutlined, DownloadOutlined, EditOutlined,
  ExpandAltOutlined, EyeOutlined, FileAddOutlined, FolderAddOutlined, FolderOpenOutlined, HomeOutlined,
  InboxOutlined, InfoCircleOutlined, ReloadOutlined, RestOutlined, ScissorOutlined, SearchOutlined,
  SnippetsOutlined, SortAscendingOutlined, SortDescendingOutlined, UnorderedListOutlined, UploadOutlined
} from '@ant-design/icons-vue'
import { ElMessage, ElMessageBox } from '../antd-compat'
import api from '../api'
import { fmtBytes, fmtTime } from '../utils'
import FileIcon from '../components/files/FileIcon.vue'
import FileTree from '../components/files/FileTree.vue'
import RecyclePanel from '../components/files/RecyclePanel.vue'
import VscEditor from '../components/files/editor/VscEditor.vue'
import type { DirEntry, EditorTab } from '../components/files/editor/types'

const hasDom = typeof document !== 'undefined'
const CHUNK = 5 * 1024 * 1024
const MAX_EDIT = 2 * 1024 * 1024

const path = ref('/')
const pathInput = ref('/')
const items = ref<any[]>([])
const loading = ref(false)
const selection = ref<any[]>([])
const keyword = ref('')
const view = ref<'table' | 'grid'>('table')
const sortKey = ref<'name' | 'size' | 'mtime'>('name')
const sortAsc = ref(true)
const pathEditing = ref(false)
const pathEl = ref()
const treeRef = ref<{ refresh: () => Promise<void> } | null>(null)
const sideOpen = ref(false)
const binOpen = ref(false)
const dragging = ref(false)
const fileEl = ref<HTMLInputElement | null>(null)
const uploads = ref<any[]>([])
const clipboard = ref<{ mode: 'copy' | 'cut'; items: any[] } | null>(null)
const navHistory = ref<string[]>(['/'])
const navIndex = ref(0)
const menu = reactive({ open: false, x: 0, y: 0, row: null as any })

let loadSequence = 0

const isRoot = computed(() => path.value === '/' || /^[A-Za-z]:[\\/]?$/.test(path.value))

// 面包屑按原始分隔符切片，避免 Windows 盘符被拼成非法路径。
const crumbs = computed(() => {
  const p = path.value
  const out: { name: string; p: string }[] = []
  const re = /[^\\/]+/g
  let m: RegExpExecArray | null
  while ((m = re.exec(p))) {
    let target = p.slice(0, m.index + m[0].length)
    if (/^[A-Za-z]:$/.test(target)) target += '\\'
    out.push({ name: m[0], p: target })
  }
  return out
})

const visibleItems = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  const list = kw ? items.value.filter(i => String(i.name).toLowerCase().includes(kw)) : items.value.slice()
  const dir = sortAsc.value ? 1 : -1
  list.sort((a: any, b: any) => {
    if (a.is_dir !== b.is_dir) return a.is_dir ? -1 : 1
    if (sortKey.value === 'size') return ((a.size || 0) - (b.size || 0)) * dir
    if (sortKey.value === 'mtime') return (new Date(a.mtime).getTime() - new Date(b.mtime).getTime()) * dir
    return String(a.name).localeCompare(String(b.name), undefined, { numeric: true }) * dir
  })
  return list
})

const isSelected = (row: any) => selection.value.some(s => s.path === row.path)
const allSelected = computed(() => visibleItems.value.length > 0 && visibleItems.value.every(isSelected))
const someSelected = computed(() => selection.value.length > 0 && !allSelected.value)
const selectedSize = computed(() => selection.value.reduce((sum: number, s: any) => sum + (s.is_dir ? 0 : s.size || 0), 0))

function isArchive(name: string) {
  const n = String(name).toLowerCase()
  return n.endsWith('.zip') || n.endsWith('.tar.gz') || n.endsWith('.tgz')
}
function isImage(name: string) {
  return /\.(png|jpe?g|gif|webp|bmp|ico|avif|svg)$/i.test(String(name))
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
function joinPath(dir: string, name: string) {
  const sep = dir.includes('\\') ? '\\' : '/'
  return dir.replace(/[\\/]+$/, '') + sep + name
}
function modeToOctal(mode: string) {
  const s = String(mode || '').slice(-9)
  let out = ''
  for (let i = 0; i < 9; i += 3) {
    let v = 0
    if (s[i] === 'r') v += 4
    if (s[i + 1] === 'w') v += 2
    if ('xst'.includes(s[i + 2])) v += 1
    out += v
  }
  return /^[0-7]{3}$/.test(out) ? out : ''
}

async function load() {
  const sequence = ++loadSequence
  const requestedPath = path.value
  selection.value = []
  items.value = [] // 读取期间不能选中上一个目录的行
  loading.value = true
  try {
    const d: any = await api.get('/files/list', { params: { path: requestedPath } })
    if (sequence !== loadSequence) return
    path.value = d.path
    pathInput.value = d.path
    items.value = d.items || []
  } catch (e) {
    if (sequence === loadSequence) throw e
  } finally {
    if (sequence === loadSequence) loading.value = false
  }
}

function pushHistory(p: string) {
  if (navHistory.value[navIndex.value] === p) return
  navHistory.value = navHistory.value.slice(0, navIndex.value + 1).concat(p)
  navIndex.value = navHistory.value.length - 1
}

function goPath(p: string) {
  path.value = p
  pathEditing.value = false
  sideOpen.value = false
  pushHistory(p)
  return load()
}

function back() {
  if (navIndex.value <= 0) return
  navIndex.value--
  path.value = navHistory.value[navIndex.value]
  load()
}
function forward() {
  if (navIndex.value >= navHistory.value.length - 1) return
  navIndex.value++
  path.value = navHistory.value[navIndex.value]
  load()
}

function applyPath() {
  const prev = path.value
  path.value = pathInput.value.trim() || '/'
  const pending = load()
  const sequence = loadSequence
  pending
    .then(() => {
      if (sequence !== loadSequence) return
      pathEditing.value = false
      pushHistory(path.value)
    })
    .catch(() => {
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

function reload() {
  return Promise.all([load(), treeRef.value?.refresh?.()])
}

function refreshTree() {
  treeRef.value?.refresh?.()
}

function onTreeSelect(p: string) {
  goPath(p)
}

function sortBy(key: 'name' | 'size' | 'mtime') {
  if (sortKey.value === key) sortAsc.value = !sortAsc.value
  else {
    sortKey.value = key
    sortAsc.value = true
  }
}

function toggleRow(row: any) {
  selection.value = isSelected(row)
    ? selection.value.filter(s => s.path !== row.path)
    : selection.value.concat([row])
}
function toggleAll() {
  selection.value = allSelected.value ? [] : visibleItems.value.slice()
}
function onRowClick(row: any, ev?: MouseEvent) {
  if (ev && (ev.ctrlKey || ev.metaKey)) {
    toggleRow(row)
    return
  }
  selection.value = isSelected(row) && selection.value.length === 1 ? [] : [row]
}

function open(row: any) {
  if (row.is_dir) goPath(row.path)
  else preview(row)
}

async function ask(title: string, msg: string, ph = ''): Promise<string | null> {
  try {
    const r: any = await ElMessageBox.prompt(msg, title, { inputValue: ph })
    return r.value
  } catch {
    return null
  }
}
async function ok(msg: string, title = '确认'): Promise<boolean> {
  try {
    await ElMessageBox.confirm(msg, title, { type: 'warning' })
    return true
  } catch {
    return false
  }
}

async function mkdir() {
  const v = await ask('新建目录', '输入目录名称')
  if (!v) return
  await api.post('/files/mkdir', { path: path.value, name: v })
  await reload()
}

async function newFile() {
  const v = await ask('新建文件', '输入文件名')
  if (!v) return
  await api.post('/files/save', { path: joinPath(path.value, v), content: '' })
  await reload()
}

async function rename(row: any) {
  const v = await ask('重命名', '输入新名称', row.name)
  if (!v || v === row.name) return
  await api.post('/files/rename', { path: row.path, name: v })
  await reload()
}

async function delOne(row: any) {
  if (!(await ok(`确认删除「${row.name}」？将移入面板回收站`))) return
  await api.post('/files/delete', { paths: [row.path] })
  await reload()
}

async function delSelected() {
  const paths = selection.value.map((s: any) => s.path)
  if (!paths.length) return
  if (!(await ok(`确认删除选中的 ${paths.length} 项？将移入面板回收站`))) return
  await api.post('/files/delete', { paths })
  await reload()
}

async function compress(fmt: string) {
  const paths = selection.value.map((s: any) => s.path)
  if (!paths.length) return
  const r: any = await api.post('/files/compress', { paths, format: fmt })
  ElMessage.success('已生成: ' + (r?.path || ''))
  await reload()
}

async function compressOne(row: any, fmt: string) {
  const r: any = await api.post('/files/compress', { paths: [row.path], format: fmt })
  ElMessage.success('已生成: ' + (r?.path || ''))
  await reload()
}

async function decompress(row: any) {
  const r: any = await api.post('/files/decompress', { path: row.path })
  ElMessage.success('已解压到: ' + (r?.path || ''))
  await reload()
}

function copySel(rows: any[]) {
  clipboard.value = { mode: 'copy', items: rows }
  ElMessage.success(`已复制 ${rows.length} 项，可到目标目录粘贴`)
}
function cutSel(rows: any[]) {
  clipboard.value = { mode: 'cut', items: rows }
  ElMessage.success(`已剪切 ${rows.length} 项，可到目标目录粘贴`)
}
async function paste() {
  const clip = clipboard.value
  if (!clip || !clip.items.length) return
  const paths = clip.items.map((s: any) => s.path)
  if (clip.mode === 'copy') {
    const r: any = await api.post('/files/copy', { paths, dst: path.value })
    ElMessage.success(`已复制 ${r?.items?.length ?? paths.length} 项`)
  } else {
    for (const src of paths) await api.post('/files/move', { src, dst: path.value })
    ElMessage.success(`已移动 ${paths.length} 项`)
    clipboard.value = null
  }
  await reload()
}

function download(row: any) {
  const a = document.createElement('a')
  a.href = `/api/files/download?path=${encodeURIComponent(row.path)}`
  a.click()
}

/* ---------- 全盘搜索 ---------- */
const searchDlg = ref(false)
const searchQ = ref('')
const searchDirs = ref(false)
const searchLoading = ref(false)
const searchRan = ref(false)
const searchItems = ref<any[]>([])
const searchInfo = ref<{ scanned: number; elapsed_ms: number; truncated: boolean } | null>(null)

function openSearch() {
  searchDlg.value = true
}

async function runSearch() {
  const q = searchQ.value.trim()
  if (!q || searchLoading.value) return
  searchLoading.value = true
  searchRan.value = true
  try {
    const d: any = await api.get('/files/search', {
      params: { q, type: searchDirs.value ? 'all' : 'file', limit: 200 }
    })
    searchItems.value = d?.items || []
    searchInfo.value = {
      scanned: d?.scanned ?? 0,
      elapsed_ms: d?.elapsed_ms ?? 0,
      truncated: !!d?.truncated
    }
  } catch {
    searchItems.value = []
    searchInfo.value = null
  } finally {
    searchLoading.value = false
  }
}

async function locateResult(it: any) {
  searchDlg.value = false
  await goPath(parentPath(it.path))
  const hit = items.value.find((r: any) => r.path === it.path)
  selection.value = hit ? [hit] : []
}

function editResult(it: any) {
  searchDlg.value = false
  openTab(it.path)
}

/* ---------- 编辑 ---------- */
const tabs = ref<EditorTab[]>([])
const activePath = ref('')
const editSaving = ref(false)

const dirEntries = computed<DirEntry[]>(() =>
  items.value.map((i: any) => ({ name: i.name, path: i.path, is_dir: !!i.is_dir }))
)

function baseName(p: string): string {
  return p.split(/[\\/]/).filter(Boolean).pop() || p
}

async function openTab(p: string) {
  const existing = tabs.value.find(t => t.path === p)
  if (existing) {
    activePath.value = p
    return
  }
  tabs.value.push({ path: p, name: baseName(p), content: '', savedContent: '', eol: 'LF', loading: true })
  activePath.value = p
  try {
    const d: any = await api.get('/files/read', { params: { path: p } })
    const t = tabs.value.find(x => x.path === p)
    if (!t) return
    const raw: string = d?.content ?? ''
    const content = raw.replace(/\r\n/g, '\n')
    t.content = content
    t.savedContent = content
    t.eol = raw.includes('\r\n') ? 'CRLF' : 'LF'
  } catch (e: any) {
    await closeTab(p, true)
    ElMessage.error(e?.message || '读取失败')
  } finally {
    const t = tabs.value.find(x => x.path === p)
    if (t) t.loading = false
  }
}

function edit(row: any) {
  openTab(row.path)
}

function onEditorChange(p: string, content: string) {
  const t = tabs.value.find(x => x.path === p)
  if (t) t.content = content
}

async function saveTab(p: string) {
  const t = tabs.value.find(x => x.path === p)
  if (!t || t.loading || editSaving.value) return
  const snapshot = t.content
  editSaving.value = true
  try {
    await api.post('/files/save', { path: p, content: t.eol === 'CRLF' ? snapshot.replace(/\n/g, '\r\n') : snapshot })
    t.savedContent = snapshot
    ElMessage.success('已保存')
    await load()
  } catch (e: any) {
    ElMessage.error(e?.message || '保存失败')
  } finally {
    editSaving.value = false
  }
}

async function saveAll() {
  for (const t of tabs.value.slice()) {
    if (t.content !== t.savedContent) await saveTab(t.path)
  }
}

async function closeTab(p: string, force = false) {
  const t = tabs.value.find(x => x.path === p)
  if (!t) return
  if (!force && t.content !== t.savedContent && !(await ok(`「${t.name}」有未保存的修改，确定关闭吗？`, '关闭标签'))) return
  const i = tabs.value.findIndex(x => x.path === p)
  tabs.value.splice(i, 1)
  if (activePath.value === p) {
    const next = tabs.value[i] ?? tabs.value[i - 1]
    activePath.value = next ? next.path : ''
  }
}

async function closeAll() {
  const dirty = tabs.value.filter(t => t.content !== t.savedContent).length
  if (dirty && !(await ok(`有 ${dirty} 个文件存在未保存的修改，确定全部关闭吗？`, '关闭编辑器'))) return
  tabs.value = []
  activePath.value = ''
}

/* ---------- 预览 ---------- */
const previewDlg = ref(false)
const previewRow = ref<any>(null)
const previewText = ref('')
const previewUrl = ref('')
const previewLoading = ref(false)
const previewError = ref('')

function revokePreview() {
  if (previewUrl.value && typeof URL !== 'undefined') {
    URL.revokeObjectURL(previewUrl.value)
    previewUrl.value = ''
  }
}

async function preview(row: any) {
  previewRow.value = row
  previewText.value = ''
  previewError.value = ''
  revokePreview()
  previewDlg.value = true
  if (row.link) {
    previewError.value = '链接文件不支持预览'
    return
  }
  if (isImage(row.name)) {
    previewLoading.value = true
    try {
      const blob: any = await api.get('/files/download', { params: { path: row.path }, responseType: 'blob', timeout: 120000 })
      previewUrl.value = URL.createObjectURL(blob)
    } catch (e: any) {
      previewError.value = e?.message || '预览失败'
    } finally {
      previewLoading.value = false
    }
    return
  }
  if (row.size > MAX_EDIT) {
    previewError.value = '文件超过 2MB，请下载后查看'
    return
  }
  previewLoading.value = true
  try {
    const d: any = await api.get('/files/read', { params: { path: row.path } })
    previewText.value = d?.content ?? ''
  } catch (e: any) {
    previewError.value = e?.message || '无法读取文件'
  } finally {
    previewLoading.value = false
  }
}

function editFromPreview() {
  const row = previewRow.value
  previewDlg.value = false
  if (row) edit(row)
}

/* ---------- 属性与权限 ---------- */
const propDlg = ref(false)
const propRow = ref<any>(null)
const propMode = ref('')
const propSaving = ref(false)

function openProps(row: any) {
  propRow.value = row
  propMode.value = modeToOctal(row.mode)
  propDlg.value = true
}

async function saveMode() {
  if (!propRow.value || propSaving.value) return
  propSaving.value = true
  try {
    await api.post('/files/chmod', { path: propRow.value.path, mode: propMode.value })
    ElMessage.success('权限已更新')
    propDlg.value = false
    await load()
  } finally {
    propSaving.value = false
  }
}

/* ---------- 行菜单 ---------- */
const MENU_ICONS: Record<string, any> = {
  open: FolderOpenOutlined,
  preview: EyeOutlined,
  edit: EditOutlined,
  download: DownloadOutlined,
  copy: CopyOutlined,
  cut: ScissorOutlined,
  rename: EditOutlined,
  unzip: ExpandAltOutlined,
  zip: CompressOutlined,
  targz: CompressOutlined,
  props: InfoCircleOutlined,
  del: DeleteOutlined
}

const menuItems = computed(() => {
  const row = menu.row
  if (!row) return []
  const list: { key: string; label: string; icon: any; danger?: boolean }[] = []
  const add = (key: string, label: string, danger = false) => list.push({ key, label, icon: MENU_ICONS[key], danger })
  if (row.is_dir) add('open', '打开')
  else {
    add('preview', '预览')
    if (!row.link && row.size <= MAX_EDIT) add('edit', '编辑')
    if (!row.link) add('download', '下载')
  }
  add('copy', '复制')
  add('cut', '剪切')
  add('rename', '重命名')
  if (isArchive(row.name)) add('unzip', '解压')
  add('zip', '压缩为 .zip')
  add('targz', '压缩为 .tar.gz')
  add('props', '属性与权限')
  add('del', '删除', true)
  return list
})

function openRowMenu(e: MouseEvent, row: any) {
  e.preventDefault()
  const vw = typeof window !== 'undefined' ? window.innerWidth : 1280
  const vh = typeof window !== 'undefined' ? window.innerHeight : 800
  menu.x = Math.max(8, Math.min(e.clientX, vw - 210))
  menu.y = Math.max(8, Math.min(e.clientY, vh - 330))
  menu.row = row
  menu.open = true
}
function closeMenu() {
  menu.open = false
}

function runMenu(key: string) {
  const row = menu.row
  closeMenu()
  if (!row) return
  switch (key) {
    case 'open': return open(row)
    case 'preview': return preview(row)
    case 'edit': return edit(row)
    case 'download': return download(row)
    case 'copy': return copySel([row])
    case 'cut': return cutSel([row])
    case 'rename': return rename(row)
    case 'unzip': return decompress(row)
    case 'zip': return compressOne(row, 'zip')
    case 'targz': return compressOne(row, 'targz')
    case 'props': return openProps(row)
    case 'del': return delOne(row)
  }
}

/* ---------- 上传 ---------- */
function pickFiles() {
  fileEl.value?.click()
}
function onPick(e: Event) {
  const el = e.target as HTMLInputElement
  const files = el.files ? Array.from(el.files) : []
  el.value = ''
  if (files.length) uploadFiles(files)
}
function onDrop(e: DragEvent) {
  dragging.value = false
  const files = e.dataTransfer?.files ? Array.from(e.dataTransfer.files) : []
  if (files.length) uploadFiles(files)
}

function percent(t: any) {
  if (!t.size) return t.status === 'done' ? 100 : 0
  return Math.min(100, Math.round((t.loaded / t.size) * 100))
}

async function uploadFiles(files: File[]) {
  for (const file of files) {
    const task = reactive({ id: `${Date.now()}-${Math.random()}`, name: file.name, size: file.size, loaded: 0, status: 'running', error: '' })
    uploads.value.push(task)
    try {
      await uploadOne(file, task)
      task.loaded = file.size
      task.status = 'done'
    } catch (e: any) {
      task.status = 'error'
      task.error = e?.message || '上传失败'
    }
  }
  await load()
}

async function uploadOne(file: File, task: any) {
  if (file.size <= CHUNK) {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('path', path.value)
    await api.post('/files/upload', fd, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: 300000,
      onUploadProgress: (e: any) => {
        task.loaded = Math.min(file.size, e.loaded || 0)
      }
    })
    return
  }
  // 大文件分片上传（5MB/片，body 直传原始字节）
  const uploadId = (crypto.randomUUID?.() || Math.random().toString(16).slice(2)).replace(/-/g, '').padEnd(32, '0').slice(0, 32)
  const total = Math.ceil(file.size / CHUNK)
  const target = joinPath(path.value, file.name)
  for (let i = 0; i < total; i++) {
    const blob = file.slice(i * CHUNK, (i + 1) * CHUNK)
    await api.post(
      `/files/upload-chunk?path=${encodeURIComponent(target)}&upload_id=${uploadId}&index=${i}&size=${blob.size}`,
      blob,
      { headers: { 'Content-Type': 'application/octet-stream' }, timeout: 600000 }
    )
    task.loaded = Math.min(file.size, (i + 1) * CHUNK)
  }
  await api.post('/files/upload-finish', { path: target, upload_id: uploadId, total, size: file.size }, { timeout: 300000 })
}

/* ---------- 生命周期 ---------- */
const route = useRoute()
onMounted(() => {
  // 支持 /files?path=/www/wwwroot/xxx 深链（网站页根目录跳转）
  const qp = route.query.path
  if (typeof qp === 'string' && qp) {
    path.value = qp
    pathInput.value = qp
  }
  load()
    .then(() => {
      navHistory.value = [path.value]
      navIndex.value = 0
    })
    .catch(() => {})
  if (hasDom) {
    document.addEventListener('click', closeMenu)
    document.addEventListener('scroll', closeMenu, true)
  }
})

onBeforeUnmount(() => {
  loadSequence++
  revokePreview()
  if (hasDom) {
    document.removeEventListener('click', closeMenu)
    document.removeEventListener('scroll', closeMenu, true)
  }
})
</script>

<style scoped>
.fx {
  --fx-radius: 10px;
  --fx-row-h: 38px;
  display: grid;
  grid-template-columns: 248px minmax(0, 1fr);
  gap: 14px;
  align-items: start;
}

/* ---------- 左栏目录树 ---------- */
.fx-side {
  position: sticky;
  top: 16px;
  display: flex;
  flex-direction: column;
  max-height: calc(100dvh - 150px);
  border: 1px solid var(--wm-line);
  border-radius: var(--fx-radius);
  background: var(--wm-surface-2);
  box-shadow: var(--wm-shadow-1);
  overflow: hidden;
}
.fx-side__head {
  display: flex; align-items: center; justify-content: space-between;
  padding: 10px 10px 10px 14px;
  border-bottom: 1px solid var(--wm-line);
  background: var(--wm-surface);
}
.fx-side__title { display: inline-flex; align-items: center; gap: 7px; font-size: 13px; font-weight: 600; color: var(--wm-ink); }
.fx-side__title .anticon { color: var(--wm-p-amber); }
.fx-side__body { flex: 1; min-height: 0; overflow-y: auto; padding: 6px 0; }
.fx-side__foot { padding: 8px 10px; border-top: 1px solid var(--wm-line); background: var(--wm-surface); display: flex; }
.fx-side__foot .fx-btn { flex: 1; justify-content: center; }

/* ---------- 右栏 ---------- */
.fx-main {
  display: flex; flex-direction: column; min-width: 0;
  border: 1px solid var(--wm-line);
  border-radius: var(--fx-radius);
  background: var(--wm-surface);
  box-shadow: var(--wm-shadow-1);
  overflow: hidden;
}

.fx-bar {
  display: flex; align-items: center; gap: 10px; flex-wrap: wrap;
  padding: 10px 12px;
  border-bottom: 1px solid var(--wm-line);
  background: linear-gradient(180deg, var(--wm-surface), var(--wm-surface-2));
}
.fx-bar__nav { display: flex; align-items: center; gap: 2px; }
.fx-bar__right { display: flex; align-items: center; gap: 8px; margin-left: auto; }
.fx-search { width: 190px; }
.fx-search :deep(.ant-input-affix-wrapper) { border-radius: 6px; }

.fx-addr {
  display: flex; align-items: center; gap: 2px; flex: 1; min-width: 200px;
  padding: 3px 6px; overflow-x: auto;
  border: 1px solid var(--wm-line); border-radius: 7px;
  background: var(--wm-surface);
  cursor: text;
  transition: border-color var(--wm-dur-fast), box-shadow var(--wm-dur-fast);
}
.fx-addr:hover { border-color: var(--wm-line-strong); }
.fx-addr:focus-within { border-color: var(--wm-primary); box-shadow: 0 0 0 3px var(--wm-primary-ring); }
.fx-addr__root, .fx-addr__edit {
  display: inline-grid; place-items: center; width: 24px; height: 24px; flex: 0 0 24px;
  padding: 0; border: 0; border-radius: 5px; background: transparent; cursor: pointer;
  color: var(--wm-ink-3); font-size: 13px;
}
.fx-addr__root { color: var(--wm-p-amber); }
.fx-addr__root:hover, .fx-addr__edit:hover { background: var(--wm-surface-3); }
.fx-addr__sep { color: var(--wm-ink-3); font-family: var(--wm-font-mono); font-size: 12px; }
.fx-addr__seg {
  flex: 0 0 auto; max-width: 200px; padding: 3px 6px;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  border: 0; border-radius: 5px; background: transparent; cursor: pointer;
  color: var(--wm-ink-2); font-size: 12.5px;
}
.fx-addr__seg:hover { color: var(--wm-primary); background: var(--wm-primary-soft); }
.fx-addr__seg.is-last { color: var(--wm-ink); font-weight: 600; }
.fx-addr :deep(.ant-input) { min-width: 160px; flex: 1; font-family: var(--wm-font-mono); font-size: 12px; }

.fx-seg { display: inline-flex; border: 1px solid var(--wm-line); border-radius: 6px; overflow: hidden; }
.fx-seg button {
  display: grid; place-items: center; width: 28px; height: 26px;
  border: 0; background: var(--wm-surface); color: var(--wm-ink-3); cursor: pointer; font-size: 13px;
}
.fx-seg button + button { border-left: 1px solid var(--wm-line); }
.fx-seg button:hover { color: var(--wm-ink); background: var(--wm-surface-2); }
.fx-seg button.is-on { background: var(--wm-primary-soft); color: var(--wm-primary); }

.fx-tools {
  display: flex; align-items: center; gap: 8px; flex-wrap: wrap;
  padding: 9px 12px; border-bottom: 1px solid var(--wm-line);
}
.fx-tools__group { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.fx-tools__end { display: flex; align-items: center; gap: 8px; margin-left: auto; }
.fx-tools__sel { font-size: 12px; color: var(--wm-primary); font-weight: 500; }
.fx-only-mobile { display: none; }

.fx-btn {
  display: inline-flex; align-items: center; gap: 6px; height: 28px; padding: 0 11px;
  border: 1px solid var(--wm-line-strong); border-radius: 6px;
  background: var(--wm-surface); color: var(--wm-ink-2);
  font-size: 12.5px; cursor: pointer; white-space: nowrap;
  transition: background var(--wm-dur-fast), border-color var(--wm-dur-fast), color var(--wm-dur-fast);
}
.fx-btn:hover:not(:disabled) { border-color: var(--wm-primary-line); color: var(--wm-primary); background: var(--wm-primary-soft); }
.fx-btn:disabled { opacity: 0.5; cursor: not-allowed; }
.fx-btn--primary { background: var(--wm-primary); border-color: var(--wm-primary); color: #fff; }
.fx-btn--primary:hover:not(:disabled) { background: var(--wm-primary-hover); border-color: var(--wm-primary-hover); color: #fff; }
.fx-btn--ghost { border-color: transparent; background: transparent; }
.fx-btn--danger { color: var(--wm-danger); }
.fx-btn--danger:hover:not(:disabled) { border-color: var(--wm-danger); background: var(--wm-danger-soft); color: var(--wm-danger); }
.fx-caret { font-size: 9px; opacity: 0.7; }

.fx-ibtn {
  display: grid; place-items: center; width: 26px; height: 26px;
  border: 1px solid transparent; border-radius: 6px;
  background: transparent; color: var(--wm-ink-2); cursor: pointer; font-size: 13px;
  transition: background var(--wm-dur-fast), color var(--wm-dur-fast);
}
.fx-ibtn:hover:not(:disabled) { background: var(--wm-surface-3); color: var(--wm-ink); }
.fx-ibtn:disabled { opacity: 0.35; cursor: not-allowed; }

.fx-link {
  border: 0; background: transparent; padding: 2px 6px; border-radius: 4px;
  color: var(--wm-accent); font-size: 12px; cursor: pointer;
}
.fx-link:hover { background: var(--wm-primary-soft); text-decoration: underline; }

/* ---------- 列表 ---------- */
.fx-body { position: relative; min-height: 220px; max-height: calc(100dvh - 320px); overflow: auto; }
.fx-body.is-drop { outline: 2px dashed var(--wm-primary); outline-offset: -6px; }
.fx-mask {
  position: absolute; inset: 0; z-index: 5; display: grid; place-items: center;
  background: color-mix(in srgb, var(--wm-surface) 70%, transparent);
}
.fx-spin {
  width: 22px; height: 22px; border-radius: 50%;
  border: 2px solid var(--wm-primary); border-right-color: transparent; animation: fx-spin .7s linear infinite;
}
@keyframes fx-spin { to { transform: rotate(360deg); } }
.fx-drop {
  position: absolute; inset: 12px; z-index: 6; display: grid; place-items: center;
  border-radius: var(--fx-radius); background: color-mix(in srgb, var(--wm-primary-soft) 88%, transparent);
  color: var(--wm-primary); font-size: 14px; font-weight: 600; pointer-events: none;
}

.fx-table { width: 100%; border-collapse: collapse; font-size: 13px; }
.fx-table thead th {
  position: sticky; top: 0; z-index: 2;
  padding: 8px 10px; text-align: left; white-space: nowrap;
  background: var(--wm-surface-2); border-bottom: 1px solid var(--wm-line);
  color: var(--wm-ink-3); font-size: 12px; font-weight: 600; cursor: default;
}
.fx-table thead th.fx-table__name,
.fx-table thead th.fx-table__num { cursor: pointer; }
.fx-table thead th.fx-table__name:hover,
.fx-table thead th.fx-table__num:hover { color: var(--wm-primary); }
.fx-table tbody td { padding: 0 10px; height: var(--fx-row-h); border-bottom: 1px solid var(--wm-line); vertical-align: middle; }
.fx-table tbody tr { cursor: pointer; transition: background var(--wm-dur-fast); }
.fx-table tbody tr:hover { background: color-mix(in srgb, var(--wm-primary) 5%, transparent); }
.fx-table tbody tr.is-selected { background: var(--wm-primary-soft); box-shadow: inset 2px 0 0 var(--wm-primary); }
.fx-table__check { width: 34px; text-align: center; }
.fx-table__name { min-width: 240px; }
.fx-table__num { width: 130px; text-align: right; white-space: nowrap; }
.fx-table__mode { width: 110px; white-space: nowrap; }
.fx-table__owner { width: 90px; }
.fx-table__ops { width: 110px; text-align: right; white-space: nowrap; }
.fx-table td.fx-table__num { color: var(--wm-ink-2); font-size: 12px; }
.fx-table td.fx-table__mode, .fx-table td.fx-table__owner { color: var(--wm-ink-2); font-size: 12px; }
.fx-sort { margin-left: 3px; font-size: 10px; opacity: 0.35; }
.fx-sort.is-on { opacity: 1; color: var(--wm-primary); }

.fx-name { display: flex; align-items: center; gap: 8px; min-width: 0; }
.fx-name__btn {
  min-width: 0; padding: 2px 4px; border: 0; border-radius: 4px; background: transparent;
  color: var(--wm-ink); font-size: 13px; text-align: left; cursor: pointer;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.fx-name__btn:hover { color: var(--wm-primary); }
.fx-tag {
  flex: 0 0 auto; padding: 0 6px; border-radius: 999px; font-size: 10px; line-height: 16px;
  background: var(--wm-p-cyan-soft); color: var(--wm-p-cyan);
}

.fx-check {
  display: inline-grid; place-items: center; width: 16px; height: 16px; padding: 0;
  border: 1px solid var(--wm-line-strong); border-radius: 4px;
  background: var(--wm-surface); color: #fff; font-size: 10px; cursor: pointer;
  transition: background var(--wm-dur-fast), border-color var(--wm-dur-fast);
}
.fx-check:hover { border-color: var(--wm-primary); }
.fx-check.is-on { background: var(--wm-primary); border-color: var(--wm-primary); }
.fx-check.is-half { border-color: var(--wm-primary); background: linear-gradient(90deg, var(--wm-primary) 50%, var(--wm-surface) 50%); }

.fx-grid {
  display: grid; grid-template-columns: repeat(auto-fill, minmax(128px, 1fr));
  gap: 10px; padding: 14px;
}
.fx-tile {
  display: flex; flex-direction: column; align-items: center; gap: 6px;
  padding: 14px 8px 10px; border: 1px solid transparent; border-radius: 8px;
  background: var(--wm-surface-2); cursor: pointer;
  transition: background var(--wm-dur-fast), border-color var(--wm-dur-fast), transform var(--wm-dur-fast);
}
.fx-tile:hover { background: var(--wm-surface-3); border-color: var(--wm-line-strong); transform: translateY(-1px); }
.fx-tile.is-selected { background: var(--wm-primary-soft); border-color: var(--wm-primary-line); }
.fx-tile__name {
  max-width: 100%; font-size: 12.5px; text-align: center; line-height: 1.4;
  display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere;
}
.fx-tile__meta { font-size: 11px; color: var(--wm-ink-3); }

.fx-empty {
  display: flex; flex-direction: column; align-items: center; gap: 4px;
  padding: 56px 16px; color: var(--wm-ink-3); font-size: 12px; text-align: center;
}
.fx-empty p { margin: 0; font-size: 14px; font-weight: 500; color: var(--wm-ink); }
.fx-empty__ico { font-size: 30px; margin-bottom: 8px; opacity: 0.6; }
.fx-empty__actions { margin-top: 12px; display: flex; gap: 8px; }

.fx-status {
  display: flex; align-items: center; gap: 6px; flex-wrap: wrap;
  padding: 7px 12px; border-top: 1px solid var(--wm-line);
  background: var(--wm-surface-2); color: var(--wm-ink-3); font-size: 12px;
}
.fx-status__path {
  margin-left: auto; max-width: 50%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  font-family: var(--wm-font-mono); font-size: 11px;
}

/* ---------- 行菜单 ---------- */
.fx-menu {
  position: fixed; z-index: 1000; min-width: 180px; padding: 4px;
  border: 1px solid var(--wm-line); border-radius: 8px;
  background: var(--wm-surface); box-shadow: var(--wm-shadow-3);
}
.fx-menu__item {
  display: flex; align-items: center; gap: 8px; width: 100%;
  padding: 6px 10px; border: 0; border-radius: 5px; background: transparent;
  color: var(--wm-ink-2); font-size: 12.5px; text-align: left; cursor: pointer;
}
.fx-menu__item:hover { background: var(--wm-primary-soft); color: var(--wm-primary); }
.fx-menu__item.is-danger { color: var(--wm-danger); }
.fx-menu__item.is-danger:hover { background: var(--wm-danger-soft); color: var(--wm-danger); }

/* ---------- 上传队列 ---------- */
.fx-uploads {
  position: fixed; right: 20px; bottom: 20px; z-index: 900; width: 300px;
  border: 1px solid var(--wm-line); border-radius: 8px; background: var(--wm-surface);
  box-shadow: var(--wm-shadow-3); overflow: hidden;
}
.fx-uploads__head {
  display: flex; align-items: center; justify-content: space-between;
  padding: 8px 10px; border-bottom: 1px solid var(--wm-line);
  background: var(--wm-surface-2); font-size: 12px; font-weight: 600;
}
.fx-uploads__row { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 4px 8px; padding: 8px 10px; }
.fx-uploads__row + .fx-uploads__row { border-top: 1px solid var(--wm-line); }
.fx-uploads__name { font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-uploads__state { font-size: 11px; color: var(--wm-ink-3); white-space: nowrap; }
.fx-uploads__state.is-done { color: var(--wm-success); }
.fx-uploads__state.is-error { color: var(--wm-danger); }
.fx-uploads__bar { grid-column: 1 / -1; height: 3px; border-radius: 999px; background: var(--wm-surface-3); overflow: hidden; }
.fx-uploads__bar > i { display: block; height: 100%; background: var(--wm-primary); transition: width 160ms linear; }
.fx-uploads__state.is-done ~ .fx-uploads__bar > i { background: var(--wm-success); }
.fx-uploads__state.is-error ~ .fx-uploads__bar > i { background: var(--wm-danger); }

/* ---------- 预览 / 属性 ---------- */
.fx-preview { min-height: 200px; max-height: 62vh; overflow: auto; }
.fx-preview__hint { padding: 40px 16px; text-align: center; color: var(--wm-ink-3); font-size: 13px; }
.fx-preview__hint.is-error { color: var(--wm-danger); }
.fx-preview__img { display: block; max-width: 100%; margin: 0 auto; border-radius: 6px; }
.fx-preview__text {
  margin: 0; padding: 12px 14px; border-radius: 6px; background: var(--wm-code-bg); color: #d9deeb;
  font-size: 12px; line-height: 1.7; white-space: pre-wrap; word-break: break-all;
}
.fx-preview__foot { display: flex; justify-content: flex-end; gap: 8px; margin-top: 12px; }

.fx-props { display: flex; flex-direction: column; }
.fx-props__row {
  display: flex; align-items: center; gap: 16px; padding: 10px 2px;
  border-bottom: 1px solid var(--wm-line); font-size: 13px;
}
.fx-props__row > span { width: 72px; flex: 0 0 72px; color: var(--wm-ink-3); font-size: 12px; }
.fx-props__row > b { min-width: 0; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-props__mode { display: inline-flex; align-items: center; gap: 8px; }
.fx-props__raw { font-size: 11px; color: var(--wm-ink-3); }
.fx-props__foot { display: flex; justify-content: flex-end; padding-top: 14px; }

/* ---------- 全盘搜索 ---------- */
.fx-gs { display: flex; flex-direction: column; gap: 10px; }
.fx-gs__bar { display: flex; align-items: center; gap: 10px; }
.fx-gs__bar :deep(.ant-input-affix-wrapper) { flex: 1 1 auto; }
.fx-gs__bar :deep(.ant-checkbox-wrapper) { flex: 0 0 auto; white-space: nowrap; }
.fx-gs__info { font-size: 12px; color: var(--wm-ink-3); }
.fx-gs__hint { padding: 22px 0; text-align: center; font-size: 13px; color: var(--wm-ink-3); }
.fx-gs__list { max-height: 52vh; overflow: auto; border: 1px solid var(--wm-line); border-radius: 6px; }
.fx-gs__item {
  display: flex; align-items: center; gap: 10px; padding: 7px 12px;
  border-bottom: 1px solid var(--wm-line); font-size: 13px;
}
.fx-gs__item:last-child { border-bottom: 0; }
.fx-gs__item:hover { background: var(--wm-surface-3); }
.fx-gs__item .fx-link { flex: 0 0 auto; white-space: nowrap; }
.fx-gs__meta { flex: 1 1 auto; min-width: 0; }
.fx-gs__name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-gs__path { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 11px; color: var(--wm-ink-3); }
.fx-gs__num { flex: 0 0 auto; font-size: 12px; color: var(--wm-ink-3); }

/* ---------- 全屏编辑器 ---------- */
.fx-editor { position: fixed; inset: 0; z-index: 1200; display: flex; flex-direction: column; }
.fx-editor > * { flex: 1 1 auto; min-height: 0; }

/* ---------- 响应式 ---------- */
@media (max-width: 980px) {
  .fx { grid-template-columns: minmax(0, 1fr); }
  .fx-side {
    position: fixed; inset: 0 auto 0 0; z-index: 60; width: 268px; max-height: none;
    border-radius: 0; box-shadow: var(--wm-shadow-3);
    transform: translateX(-104%); transition: transform 200ms var(--wm-ease);
  }
  .fx-side.is-open { transform: none; }
  .fx-only-mobile { display: inline-flex; }
  .fx-bar__right { width: 100%; margin-left: 0; }
  .fx-search { flex: 1; width: auto; }
  .fx-body { max-height: none; }
}
@media (max-width: 640px) {
  .fx-table__mode, .fx-table__owner, .fx-table__num { display: none; }
  .fx-table__name { min-width: 0; }
  .fx-uploads { left: 12px; right: 12px; width: auto; }
}
</style>
