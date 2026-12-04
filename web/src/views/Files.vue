<template>
  <div class="ui-page fx">
    <!-- 工具条：地址栏 / 过滤 / 视图 + 操作行 -->
    <section class="ui-panel">
      <div class="ui-panel__body ui-panel__body--dense">
        <div class="ui-row">
          <div class="ui-row ui-row--tight">
            <UiButton size="sm" :icon="LeftOutlined" :disabled="navIndex <= 0" title="后退" aria-label="后退" @click="back" />
            <UiButton size="sm" :icon="RightOutlined" :disabled="navIndex >= navHistory.length - 1" title="前进" aria-label="前进" @click="forward" />
            <UiButton size="sm" :icon="UpOutlined" :disabled="isRoot" title="上级目录" aria-label="上级目录" @click="goPath(parentPath(path))" />
          </div>

          <div class="fx-addr ui-grow" title="点击输入路径，回车跳转" @click="startEdit">
            <button type="button" class="fx-addr__btn" title="根目录" aria-label="根目录" @click.stop="goPath('/')">
              <FolderFill />
            </button>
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
              <button type="button" class="fx-addr__btn fx-addr__btn--end" title="输入路径" aria-label="输入路径" @click.stop="startEdit">
                <Edit />
              </button>
            </template>
            <UiInput
              v-else
              ref="pathEl"
              v-model="pathInput"
              size="sm"
              class="fx-addr__input"
              placeholder="输入绝对路径，回车跳转，Esc 取消"
              @press-enter="applyPath"
              @keydown.esc.stop="pathEditing = false"
              @blur="onPathBlur"
            />
          </div>

          <div class="ui-row ui-row--tight">
            <UiInput v-model="keyword" size="sm" clearable class="fx-filter" placeholder="过滤当前目录">
              <template #prefix><Search /></template>
            </UiInput>
            <UiSegmented v-model:value="view" :options="viewOptions" />
            <UiButton size="sm" :icon="Reload" title="刷新" aria-label="刷新" @click="reload" />
          </div>
        </div>

        <div class="ui-row">
          <UiUpload multiple @select="onUploadSelect">
            <span class="ui-btn ui-btn--primary ui-btn--sm"><UploadOutlined /> 上传文件</span>
          </UiUpload>
          <UiButton size="sm" :icon="FolderAddOutlined" @click="mkdir">新建目录</UiButton>
          <UiButton size="sm" :icon="PlusOutlined" @click="newFile">新建文件</UiButton>
          <UiButton size="sm" :icon="CopyOutlined" :disabled="!clipboard" @click="paste">
            粘贴<template v-if="clipboard">（{{ clipboard.items.length }}）</template>
          </UiButton>
          <UiButton size="sm" :icon="Search" @click="openSearch">全盘搜索</UiButton>

          <span class="fx-sep" aria-hidden="true" />

          <UiDropdown :disabled="!selection.length">
            <UiButton size="sm" :disabled="!selection.length">
              压缩 <ArrowDown class="fx-caret" />
            </UiButton>
            <template #overlay>
              <UiMenu>
                <UiMenuItem @click="compress('zip')">压缩为 .zip</UiMenuItem>
                <UiMenuItem @click="compress('targz')">压缩为 .tar.gz</UiMenuItem>
              </UiMenu>
            </template>
          </UiDropdown>
          <UiButton
            size="sm"
            type="danger-ghost"
            :icon="Delete"
            :disabled="!selection.length"
            @click="delSelected"
          >删除</UiButton>

          <span class="ui-grow" />

          <UiStatusPill
            v-if="selection.length"
            :label="`已选 ${selection.length} 项 · ${fmtBytes(selectedSize)}`"
            tone="info"
            :dot="false"
            mono
          />
          <UiButton size="sm" type="ghost" :icon="Box" @click="binOpen = true">回收站</UiButton>
          <UiButton
            size="sm"
            type="ghost"
            class="fx-only-mobile"
            :icon="FolderOpen"
            @click="sideOpen = !sideOpen"
          >目录</UiButton>
        </div>
      </div>
    </section>

    <!-- 主体：目录树 + 文件列表 +（可选）停靠编辑器 -->
    <div
      ref="splitEl"
      class="fx-split"
      :class="{ 'is-editor-open': tabs.length, 'is-editor-max': editorMax }"
      :style="splitStyle"
    >
      <aside class="ui-panel fx-side" :class="{ 'is-open': sideOpen }">
        <div class="ui-panel__head">
          <div class="ui-panel__title-wrap">
            <span class="ui-panel__icon"><FolderOpen /></span>
            <div class="ui-col ui-col--tight">
              <span class="ui-panel__title">目录</span>
              <span class="ui-panel__desc">点击跳转，箭头展开</span>
            </div>
          </div>
          <div class="ui-panel__actions">
            <UiButton size="sm" :icon="Reload" title="刷新目录树" aria-label="刷新目录树" @click="refreshTree" />
          </div>
        </div>
        <div class="fx-side__body">
          <FileTree ref="treeRef" :path="path" @select="onTreeSelect" />
        </div>
      </aside>

      <section class="ui-panel fx-main">
        <div
          v-loading="loading"
          class="fx-body"
          @dragenter.prevent="dragging = true"
          @dragover.prevent
          @dragleave.prevent="dragging = false"
          @drop.prevent="onDrop"
        >
          <div v-if="dragging" class="fx-drop">
            <UploadOutlined />
            <span>松开鼠标，上传到当前目录</span>
          </div>

          <table v-if="view === 'table'" class="ui-table fx-table">
            <thead>
              <tr>
                <th class="fx-table__check">
                  <UiCheckbox
                    :checked="allSelected"
                    :indeterminate="someSelected"
                    aria-label="全选 / 取消全选"
                    @change="toggleAll"
                  />
                </th>
                <th class="is-sortable">
                  <button type="button" class="fx-sort" :class="{ 'is-active': sortKey === 'name' }" @click="sortBy('name')">
                    名称
                    <component :is="sortKey === 'name' && !sortAsc ? ArrowDown : UpOutlined" class="fx-sort__ico" />
                  </button>
                </th>
                <th class="is-sortable is-num">
                  <button type="button" class="fx-sort fx-sort--end" :class="{ 'is-active': sortKey === 'size' }" @click="sortBy('size')">
                    大小
                    <component :is="sortKey === 'size' && !sortAsc ? ArrowDown : UpOutlined" class="fx-sort__ico" />
                  </button>
                </th>
                <th>权限</th>
                <th>属主</th>
                <th class="is-sortable is-num">
                  <button type="button" class="fx-sort fx-sort--end" :class="{ 'is-active': sortKey === 'mtime' }" @click="sortBy('mtime')">
                    修改时间
                    <component :is="sortKey === 'mtime' && !sortAsc ? ArrowDown : UpOutlined" class="fx-sort__ico" />
                  </button>
                </th>
                <th class="is-num">操作</th>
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
                  <UiCheckbox :checked="isSelected(row)" :aria-label="`选择 ${row.name}`" @change="toggleRow(row)" />
                </td>
                <td class="fx-table__name">
                  <div class="fx-name">
                    <FileIcon :name="row.name" :is-dir="row.is_dir" :link="row.link" />
                    <button type="button" class="fx-name__btn ui-truncate" :title="row.name" @click.stop="open(row)">{{ row.name }}</button>
                    <UiChip v-if="row.link">链接</UiChip>
                  </div>
                </td>
                <td class="is-num ui-mono">{{ row.is_dir ? '-' : fmtBytes(row.size) }}</td>
                <td class="ui-mono fx-dim">{{ row.mode }}</td>
                <td class="fx-dim">{{ row.owner }}</td>
                <td class="is-num ui-mono">{{ fmtTime(row.mtime) }}</td>
                <td class="is-actions" @click.stop>
                  <div class="fx-ops">
                    <UiButton size="sm" type="text" @click="row.is_dir ? open(row) : download(row)">
                      {{ row.is_dir ? '打开' : '下载' }}
                    </UiButton>
                    <UiButton
                      size="sm"
                      type="text"
                      :icon="MoreFilled"
                      title="更多"
                      aria-label="更多"
                      @click="openRowMenu($event, row)"
                    />
                  </div>
                </td>
              </tr>
            </tbody>
          </table>

          <div v-else class="fx-grid">
            <button
              v-for="row in visibleItems"
              :key="row.path"
              type="button"
              class="fx-tile"
              :class="{ 'is-selected': isSelected(row) }"
              :title="row.name"
              @click="onRowClick(row, $event)"
              @dblclick="open(row)"
              @contextmenu="openRowMenu($event, row)"
            >
              <FileIcon :name="row.name" :is-dir="row.is_dir" :link="row.link" size="lg" />
              <span class="fx-tile__name">{{ row.name }}</span>
              <span class="fx-tile__meta ui-mono">{{ row.is_dir ? '目录' : fmtBytes(row.size) }}</span>
            </button>
          </div>

          <div v-if="!loading && !visibleItems.length" class="fx-empty">
            <UiEmpty
              :title="keyword ? '没有匹配的文件' : '此目录为空'"
              :description="keyword ? '换个关键词，或清空过滤条件。' : '可上传文件、拖入文件，或新建目录。'"
            >
              <template #action>
                <UiButton v-if="keyword" size="sm" @click="keyword = ''">清空过滤</UiButton>
                <UiButton v-else size="sm" type="primary" :icon="FolderAddOutlined" @click="mkdir">新建目录</UiButton>
              </template>
            </UiEmpty>
          </div>
        </div>

        <div class="ui-panel__foot fx-status">
          <span>{{ visibleItems.length }} 项</span>
          <span v-if="keyword" class="ui-muted">（过滤自 {{ items.length }} 项）</span>
          <span v-if="selection.length" class="ui-muted">· 已选 {{ selection.length }} 项 · {{ fmtBytes(selectedSize) }}</span>
          <span class="ui-grow" />
          <span class="ui-mono ui-truncate fx-status__path" :title="path">{{ path }}</span>
        </div>
      </section>

      <!-- 文本编辑：右侧停靠，可拖拽调宽、可在页面内放大（不遮盖顶栏与导航） -->
      <section v-if="tabs.length" class="ui-panel fx-editor">
        <div
          v-if="!editorMax"
          class="fx-editor__grip"
          role="separator"
          aria-orientation="vertical"
          aria-label="拖拽调整编辑器宽度，双击恢复默认"
          title="拖拽调整宽度，双击恢复默认"
          @pointerdown="startResize"
          @dblclick="resetEditorW"
        />
        <VscEditor
          :tabs="tabs"
          :active-path="activePath"
          :saving="editSaving"
          :entries="dirEntries"
          :maximized="editorMax"
          @change="onEditorChange"
          @save="saveTab"
          @save-all="saveAll"
          @close="closeTab"
          @close-all="closeAll"
          @activate="activePath = $event"
          @open="openTab"
          @toggle-max="editorMax = !editorMax"
        />
      </section>
    </div>

    <!-- 行菜单（右键 / 更多） -->
    <div
      v-if="menu.open"
      ref="menuEl"
      class="ui-float fx-menu"
      :style="{ left: menu.x + 'px', top: menu.y + 'px' }"
      @click.stop
    >
      <UiMenu>
        <template v-for="(group, gi) in menuGroups" :key="group.label">
          <UiMenuDivider v-if="gi" />
          <UiMenuLabel>{{ group.label }}</UiMenuLabel>
          <UiMenuItem
            v-for="it in group.items"
            :key="it.key"
            :icon="it.icon"
            :danger="it.danger"
            @click="runMenu(it.key)"
          >{{ it.label }}</UiMenuItem>
        </template>
      </UiMenu>
    </div>

    <!-- 上传队列 -->
    <div v-if="uploads.length" class="ui-panel fx-uploads">
      <div class="ui-panel__head">
        <div class="ui-panel__title-wrap">
          <span class="ui-panel__title">上传队列（{{ uploads.length }}）</span>
        </div>
        <div class="ui-panel__actions">
          <UiButton size="sm" type="text" @click="uploads = []">关闭</UiButton>
        </div>
      </div>
      <div class="fx-uploads__body">
        <div v-for="t in uploads" :key="t.id" class="fx-uploads__row">
          <span class="ui-truncate fx-uploads__name" :title="t.name">{{ t.name }}</span>
          <UiStatusPill :label="uploadLabel(t)" :tone="uploadPillTone(t)" :dot="false" mono />
          <UiProgress
            class="fx-uploads__bar"
            :percent="percent(t)"
            :tone="uploadBarTone(t)"
            :show-text="false"
          />
        </div>
      </div>
    </div>

    <!-- 预览 -->
    <UiModal
      :open="previewDlg"
      :title="`预览 - ${previewRow?.name || ''}`"
      wide
      width="900px"
      @update:open="previewDlg = $event"
    >
      <div class="fx-preview">
        <div v-if="previewLoading" class="fx-preview__hint">
          <UiSpin />
          <span>正在读取…</span>
        </div>
        <UiAlert v-else-if="previewError" tone="danger">{{ previewError }}</UiAlert>
        <img v-else-if="previewUrl" :src="previewUrl" :alt="previewRow?.name" class="fx-preview__img" />
        <div v-else class="ui-code">
          <pre class="ui-code__pre">{{ previewText }}</pre>
        </div>
      </div>
      <template #footer>
        <UiButton v-if="previewRow && !previewRow.is_dir" :icon="Download" @click="download(previewRow)">下载</UiButton>
        <UiButton
          v-if="previewRow && !previewRow.is_dir && !previewRow.link && previewRow.size <= MAX_EDIT"
          type="primary"
          :icon="Edit"
          @click="editFromPreview"
        >编辑</UiButton>
        <UiButton @click="previewDlg = false">关闭</UiButton>
      </template>
    </UiModal>

    <!-- 属性与权限 -->
    <UiModal
      :open="propDlg"
      title="属性与权限"
      :show-cancel="false"
      ok-text="保存权限"
      :confirm-loading="propSaving"
      @update:open="propDlg = $event"
      @ok="saveMode"
    >
      <template v-if="propRow">
        <UiDescriptions>
          <UiDescriptionsItem label="名称">
            <span :title="propRow.name">{{ propRow.name }}</span>
          </UiDescriptionsItem>
          <UiDescriptionsItem label="路径">
            <span class="ui-mono" :title="propRow.path">{{ propRow.path }}</span>
          </UiDescriptionsItem>
          <UiDescriptionsItem label="类型">
            {{ propRow.is_dir ? '目录' : propRow.link ? '符号链接' : '文件' }}
          </UiDescriptionsItem>
          <UiDescriptionsItem label="大小">
            <span class="ui-mono">{{ propRow.is_dir ? '-' : fmtBytes(propRow.size) }}</span>
          </UiDescriptionsItem>
          <UiDescriptionsItem label="属主">{{ propRow.owner }}</UiDescriptionsItem>
          <UiDescriptionsItem label="修改时间">
            <span class="ui-mono">{{ fmtTime(propRow.mtime) }}</span>
          </UiDescriptionsItem>
        </UiDescriptions>

        <UiForm>
          <UiFormItem
            label="权限（八进制）"
            :error="propError"
            help="填写 3 位八进制，如 644 / 755；留空则不修改。"
          >
            <div class="ui-row">
              <UiInput
                v-model="propMode"
                size="sm"
                class="fx-mode-input"
                placeholder="如 644"
                :error="!!propError"
                @press-enter="saveMode"
              />
              <span class="ui-mono ui-muted">当前 {{ propRow.mode }}</span>
            </div>
          </UiFormItem>
        </UiForm>
      </template>
    </UiModal>

    <!-- 全盘搜索（按文件名遍历所有磁盘/卷） -->
    <UiModal
      :open="searchDlg"
      title="全盘搜索文件"
      wide
      width="860px"
      :show-footer="false"
      @update:open="searchDlg = $event"
    >
      <div class="fx-gs">
        <div class="ui-row">
          <UiInputSearch
            v-model="searchQ"
            class="ui-grow"
            placeholder="输入文件名（支持 * ? 通配符），回车开始搜索"
            :loading="searchLoading"
            @search="runSearch"
          />
          <UiCheckbox v-model:checked="searchDirs">包含目录</UiCheckbox>
        </div>

        <UiAlert v-if="searchInfo" :tone="searchInfo.truncated ? 'warn' : 'info'">
          扫描 {{ searchInfo.scanned }} 项 · 命中 {{ searchItems.length }} 项 · 耗时 {{ searchInfo.elapsed_ms }} ms<template v-if="searchInfo.truncated"> · 已提前停止（达到结果或扫描上限）</template>
        </UiAlert>

        <div v-if="searchLoading" class="fx-gs__hint">
          <UiSpin />
          <span>正在遍历所有磁盘…</span>
        </div>
        <UiEmpty
          v-else-if="!searchRan"
          compact
          title="输入文件名开始搜索"
          description="只匹配文件名，不读取文件内容。"
        />
        <UiEmpty v-else-if="!searchItems.length" compact title="没有匹配的文件" />
        <UiTable v-else :data="searchItems" row-key="path" max-height="52vh">
          <UiColumn label="名称" min-width="200">
            <template #default="{ row }">
              <div class="fx-gs__name">
                <FileIcon :name="row.name" :is-dir="row.is_dir" :link="row.link" size="sm" />
                <span class="ui-truncate" :title="row.name">{{ row.name }}</span>
              </div>
            </template>
          </UiColumn>
          <UiColumn label="路径" min-width="260">
            <template #default="{ row }">
              <span class="ui-mono ui-truncate fx-gs__path" :title="row.path">{{ row.path }}</span>
            </template>
          </UiColumn>
          <UiColumn label="大小" width="100" align="right">
            <template #default="{ row }">
              <span class="ui-mono">{{ row.is_dir ? '目录' : fmtBytes(row.size) }}</span>
            </template>
          </UiColumn>
          <UiColumn label="修改时间" width="160" align="right">
            <template #default="{ row }">
              <span class="ui-mono">{{ fmtTime(row.mtime) }}</span>
            </template>
          </UiColumn>
          <UiColumn label="操作" align="right">
            <template #default="{ row }">
              <div class="fx-ops">
                <UiButton size="sm" type="text" @click="locateResult(row)">定位</UiButton>
                <UiButton v-if="!row.is_dir" size="sm" type="text" @click="editResult(row)">编辑</UiButton>
              </div>
            </template>
          </UiColumn>
        </UiTable>
      </div>
    </UiModal>

    <RecyclePanel v-model:open="binOpen" @changed="reload" />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import {
  ArrowDown, Box, CopyOutlined, Delete, Download, Edit, FolderAddOutlined, FolderFill, FolderOpen,
  InfoCircleOutlined, LeftOutlined, MoreFilled, PlusOutlined, Reload, RightOutlined, Search,
  UpOutlined, UploadOutlined, View
} from '../ui/icons'
import { confirmBox, promptBox, toast } from '../ui/feedback'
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
const viewOptions = [
  { label: '列表', value: 'table' },
  { label: '图标', value: 'grid' }
]
const sortKey = ref<'name' | 'size' | 'mtime'>('name')
const sortAsc = ref(true)
const pathEditing = ref(false)
const pathEl = ref<{ focus?: () => void; el?: HTMLInputElement | null } | null>(null)
const treeRef = ref<{ refresh: () => Promise<void> } | null>(null)
const sideOpen = ref(false)
const binOpen = ref(false)
const dragging = ref(false)
const uploads = ref<any[]>([])
const clipboard = ref<{ mode: 'copy' | 'cut'; items: any[] } | null>(null)
const navHistory = ref<string[]>(['/'])
const navIndex = ref(0)
const menu = reactive({ open: false, x: 0, y: 0, row: null as any })
const menuEl = ref<HTMLElement | null>(null)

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
    pathEl.value?.focus?.()
    pathEl.value?.el?.select?.()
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
    const r = await promptBox({ title, content: msg, value: ph })
    return r.value
  } catch {
    return null
  }
}
async function ok(msg: string, title = '确认', danger = false): Promise<boolean> {
  try {
    await confirmBox({ title, content: msg, okText: '确定', cancelText: '取消', danger })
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
  if (!(await ok(`确认删除「${row.name}」？将移入面板回收站`, '删除', true))) return
  await api.post('/files/delete', { paths: [row.path] })
  await reload()
}

async function delSelected() {
  const paths = selection.value.map((s: any) => s.path)
  if (!paths.length) return
  if (!(await ok(`确认删除选中的 ${paths.length} 项？将移入面板回收站`, '删除', true))) return
  await api.post('/files/delete', { paths })
  await reload()
}

async function compress(fmt: string) {
  const paths = selection.value.map((s: any) => s.path)
  if (!paths.length) return
  const r: any = await api.post('/files/compress', { paths, format: fmt })
  toast.success('已生成: ' + (r?.path || ''))
  await reload()
}

async function compressOne(row: any, fmt: string) {
  const r: any = await api.post('/files/compress', { paths: [row.path], format: fmt })
  toast.success('已生成: ' + (r?.path || ''))
  await reload()
}

async function decompress(row: any) {
  const r: any = await api.post('/files/decompress', { path: row.path })
  toast.success('已解压到: ' + (r?.path || ''))
  await reload()
}

function copySel(rows: any[]) {
  clipboard.value = { mode: 'copy', items: rows }
  toast.success(`已复制 ${rows.length} 项，可到目标目录粘贴`)
}
function cutSel(rows: any[]) {
  clipboard.value = { mode: 'cut', items: rows }
  toast.success(`已剪切 ${rows.length} 项，可到目标目录粘贴`)
}
async function paste() {
  const clip = clipboard.value
  if (!clip || !clip.items.length) return
  const paths = clip.items.map((s: any) => s.path)
  if (clip.mode === 'copy') {
    const r: any = await api.post('/files/copy', { paths, dst: path.value })
    toast.success(`已复制 ${r?.items?.length ?? paths.length} 项`)
  } else {
    for (const src of paths) await api.post('/files/move', { src, dst: path.value })
    toast.success(`已移动 ${paths.length} 项`)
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

const EDITOR_W_KEY = 'fx_editor_w'
const EDITOR_W_MIN = 380
const EDITOR_W_LIST_MIN = 220
const editorMax = ref(false)
const splitEl = ref<HTMLElement | null>(null)

function defaultEditorW(): number {
  return Math.round(Math.min(820, Math.max(EDITOR_W_MIN, window.innerWidth * 0.42)))
}

const editorW = ref(hasDom ? Number(localStorage.getItem(EDITOR_W_KEY)) || 0 : 0)

const splitStyle = computed(() => {
  if (!tabs.value.length) return undefined
  return { '--fx-editor-w': editorW.value + 'px' }
})

// 编辑器最大宽度：容器宽度扣掉目录树、间距与列表的最小可读宽度，避免拖到把列表挤没
function clampEditorW(w: number): number {
  const box = splitEl.value?.clientWidth || window.innerWidth
  const tree = window.innerWidth > 1240 ? 248 + 16 : 0
  const max = Math.max(EDITOR_W_MIN, box - tree - 16 - EDITOR_W_LIST_MIN)
  return Math.round(Math.min(max, Math.max(EDITOR_W_MIN, w)))
}

function startResize(e: PointerEvent) {
  const startX = e.clientX
  const startW = editorW.value
  const move = (ev: PointerEvent) => {
    editorW.value = clampEditorW(startW + (startX - ev.clientX))
  }
  const up = () => {
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', up)
    localStorage.setItem(EDITOR_W_KEY, String(editorW.value))
  }
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', up)
  e.preventDefault()
}

function resetEditorW() {
  editorW.value = defaultEditorW()
  localStorage.setItem(EDITOR_W_KEY, String(editorW.value))
}

// 窗口变窄后重新收敛，避免编辑器列过宽把列表挤没并撑出横向滚动
function onWinResize() {
  if (!tabs.value.length) return
  editorW.value = clampEditorW(editorW.value)
}

watch(() => tabs.value.length, n => {
  if (!n) editorMax.value = false
})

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
    toast.error(e?.message || '读取失败')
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
    toast.success('已保存')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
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
const propError = ref('')

function openProps(row: any) {
  propRow.value = row
  propMode.value = modeToOctal(row.mode)
  propError.value = ''
  propDlg.value = true
}

async function saveMode() {
  if (!propRow.value || propSaving.value) return
  const mode = propMode.value.trim()
  if (!/^[0-7]{3,4}$/.test(mode)) {
    propError.value = '请输入 3 位八进制权限，例如 644'
    return
  }
  propError.value = ''
  propSaving.value = true
  try {
    await api.post('/files/chmod', { path: propRow.value.path, mode })
    toast.success('权限已更新')
    propDlg.value = false
    await load()
  } finally {
    propSaving.value = false
  }
}

/* ---------- 行菜单 ---------- */
interface MenuEntry { key: string; label: string; icon?: any; danger?: boolean }
interface MenuGroup { label: string; items: MenuEntry[] }

const MENU_ICONS: Record<string, any> = {
  open: FolderOpen,
  preview: View,
  edit: Edit,
  download: Download,
  copy: CopyOutlined,
  rename: Edit,
  unzip: Box,
  props: InfoCircleOutlined,
  del: Delete
}

const menuGroups = computed<MenuGroup[]>(() => {
  const row = menu.row
  if (!row) return []
  const browse: MenuEntry[] = []
  const organize: MenuEntry[] = []
  const danger: MenuEntry[] = []
  const add = (list: MenuEntry[], key: string, label: string, isDanger = false) =>
    list.push({ key, label, icon: MENU_ICONS[key], danger: isDanger })

  if (row.is_dir) add(browse, 'open', '打开')
  else {
    add(browse, 'preview', '预览')
    if (!row.link && row.size <= MAX_EDIT) add(browse, 'edit', '编辑')
    if (!row.link) add(browse, 'download', '下载')
  }
  add(organize, 'copy', '复制')
  add(organize, 'cut', '剪切')
  add(organize, 'rename', '重命名')
  if (isArchive(row.name)) add(organize, 'unzip', '解压')
  add(organize, 'zip', '压缩为 .zip')
  add(organize, 'targz', '压缩为 .tar.gz')
  add(organize, 'props', '属性与权限')
  add(danger, 'del', '删除', true)

  return [
    { label: '打开', items: browse },
    { label: '整理', items: organize },
    { label: '危险操作', items: danger }
  ]
})

function openRowMenu(e: MouseEvent, row: any) {
  e.preventDefault()
  const vw = typeof window !== 'undefined' ? window.innerWidth : 1280
  const vh = typeof window !== 'undefined' ? window.innerHeight : 800
  menu.row = row
  menu.x = Math.max(8, Math.min(e.clientX, vw - 210))
  menu.y = Math.max(8, Math.min(e.clientY, vh - 40))
  menu.open = true
  // 渲染后按真实尺寸回夹，避免菜单被视口裁掉
  nextTick(() => {
    const el = menuEl.value
    if (!el) return
    const h = el.offsetHeight
    const w = el.offsetWidth
    if (menu.y + h > vh - 8) menu.y = Math.max(8, vh - h - 8)
    if (menu.x + w > vw - 8) menu.x = Math.max(8, vw - w - 8)
  })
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
function onUploadSelect(picked: File | File[]) {
  const files = Array.isArray(picked) ? picked : [picked]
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

function uploadLabel(t: any) {
  if (t.status === 'done') return '完成'
  if (t.status === 'error') return t.error || '上传失败'
  return percent(t) + '%'
}
function uploadPillTone(t: any): 'ok' | 'danger' | 'info' {
  if (t.status === 'done') return 'ok'
  if (t.status === 'error') return 'danger'
  return 'info'
}
function uploadBarTone(t: any): 'ok' | 'danger' | 'primary' {
  if (t.status === 'done') return 'ok'
  if (t.status === 'error') return 'danger'
  return 'primary'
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
    editorW.value = clampEditorW(editorW.value || defaultEditorW())
    window.addEventListener('resize', onWinResize)
  }
})

onBeforeUnmount(() => {
  loadSequence++
  revokePreview()
  if (hasDom) {
    document.removeEventListener('click', closeMenu)
    document.removeEventListener('scroll', closeMenu, true)
    window.removeEventListener('resize', onWinResize)
  }
})
</script>

<style scoped>
.fx { min-width: 0; }

.fx-sep {
  width: 1px;
  height: 18px;
  flex: 0 0 1px;
  background: var(--ui-line);
}
.fx-caret { font-size: 9px; opacity: 0.7; }
.fx-only-mobile { display: none; }

/* ---------- 地址栏 ---------- */
.fx-addr {
  display: flex;
  align-items: center;
  gap: 2px;
  min-width: 200px;
  min-height: var(--ui-control-h-sm);
  padding: 0 4px;
  overflow-x: auto;
  border: 1px solid var(--ui-line-strong);
  border-radius: var(--ui-r-sm);
  background: var(--ui-panel);
  cursor: text;
  transition: border-color var(--ui-dur) var(--ui-ease), box-shadow var(--ui-dur) var(--ui-ease);
}
.fx-addr:hover { border-color: var(--ui-ink-4); }
.fx-addr:focus-within { border-color: var(--ui-primary); box-shadow: 0 0 0 3px var(--ui-primary-ring); }

.fx-addr__btn {
  display: inline-grid;
  place-items: center;
  width: 22px;
  height: 22px;
  flex: 0 0 22px;
  padding: 0;
  border: 0;
  border-radius: var(--ui-r-xs);
  background: transparent;
  color: var(--ui-ink-3);
  font-size: 13px;
  cursor: pointer;
}
.fx-addr__btn:hover { background: var(--ui-sunken); color: var(--ui-ink); }
.fx-addr__btn--end { margin-left: auto; }

.fx-addr__sep {
  flex: 0 0 auto;
  color: var(--ui-ink-4);
  font-family: var(--ui-mono);
  font-size: var(--ui-fs-12);
}
.fx-addr__seg {
  flex: 0 0 auto;
  max-width: 200px;
  padding: 2px 6px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  border: 0;
  border-radius: var(--ui-r-xs);
  background: transparent;
  color: var(--ui-ink-2);
  font-size: var(--ui-fs-12);
  cursor: pointer;
}
.fx-addr__seg:hover { color: var(--ui-primary); background: var(--ui-primary-soft); }
.fx-addr__seg.is-last { color: var(--ui-ink); font-weight: 600; }
.fx-addr__input { flex: 1 1 auto; min-width: 160px; font-family: var(--ui-mono); }

.fx-filter { width: 190px; }

/* ---------- 主体分栏 ---------- */
.fx-split {
  display: grid;
  grid-template-columns: 248px minmax(0, 1fr);
  gap: var(--ui-s4);
  align-items: start;
  min-width: 0;
}

.fx-side {
  position: sticky;
  top: var(--ui-s4);
  max-height: calc(100dvh - 140px);
  overflow: hidden;
}
.fx-side .ui-panel__head { flex-direction: row; align-items: center; }
.fx-side__body {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  padding: var(--ui-s1) 0;
}

.fx-main { min-width: 0; }

/* ---------- 列表 ---------- */
.fx-body {
  position: relative;
  flex: 1 1 auto;
  min-height: 240px;
  max-height: calc(100dvh - 320px);
  overflow: auto;
}
.fx-drop {
  position: absolute;
  inset: var(--ui-s3);
  z-index: 6;
  display: grid;
  place-items: center;
  align-content: center;
  gap: 6px;
  border: 1px dashed var(--ui-primary);
  border-radius: var(--ui-r-md);
  background: color-mix(in srgb, var(--ui-primary-soft) 88%, transparent);
  color: var(--ui-primary);
  font-size: var(--ui-fs-13);
  font-weight: 600;
  pointer-events: none;
}

.fx-table thead th { position: sticky; top: 0; z-index: 2; }
.fx-table th.is-sortable { padding: 0; }
.fx-sort {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  width: 100%;
  padding: 8px var(--ui-s3);
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: inherit;
  cursor: pointer;
}
.fx-sort--end { justify-content: flex-end; }
.fx-sort:hover { color: var(--ui-ink); }
.fx-sort.is-active { color: var(--ui-primary); }
.fx-sort__ico { font-size: 10px; color: var(--ui-ink-4); }
.fx-sort.is-active .fx-sort__ico { color: var(--ui-primary); }

.fx-table tbody tr { cursor: pointer; }
.fx-body .fx-table tbody tr.is-selected td { background: var(--ui-primary-soft); }
.fx-body .fx-table tbody tr.is-selected td:first-child { box-shadow: inset 2px 0 0 var(--ui-primary); }

.fx-table__check { width: 34px; text-align: center; }
.fx-table__name { min-width: 260px; }
.fx-table td.is-num, .fx-table td.fx-dim { color: var(--ui-ink-2); font-size: var(--ui-fs-12); }

.fx-name { display: flex; align-items: center; gap: 8px; min-width: 0; }
.fx-name__btn {
  min-width: 0;
  padding: 2px 4px;
  border: 0;
  border-radius: var(--ui-r-xs);
  background: transparent;
  color: var(--ui-ink);
  font-size: var(--ui-fs-13);
  text-align: left;
  cursor: pointer;
}
.fx-name__btn:hover { color: var(--ui-primary); }

.fx-ops { display: inline-flex; align-items: center; justify-content: flex-end; gap: 4px; }

/* ---------- 图标视图 ---------- */
.fx-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(132px, 1fr));
  gap: var(--ui-s2);
  padding: var(--ui-s3);
}
.fx-tile {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: var(--ui-s3) var(--ui-s2);
  border: 1px solid transparent;
  border-radius: var(--ui-r-md);
  background: var(--ui-raised);
  color: var(--ui-ink);
  font: inherit;
  cursor: pointer;
  transition: background var(--ui-dur) var(--ui-ease), border-color var(--ui-dur) var(--ui-ease);
}
.fx-tile:hover { background: var(--ui-sunken); border-color: var(--ui-line-strong); }
.fx-tile.is-selected { background: var(--ui-primary-soft); border-color: var(--ui-primary-line); }
.fx-tile__name {
  max-width: 100%;
  font-size: var(--ui-fs-12);
  text-align: center;
  line-height: 1.45;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  overflow-wrap: anywhere;
}
.fx-tile__meta { font-size: var(--ui-fs-11); color: var(--ui-ink-3); }

.fx-empty { padding: var(--ui-s6) var(--ui-s4); }

.fx-status { font-size: var(--ui-fs-12); color: var(--ui-ink-3); }
.fx-status__path { max-width: 50%; font-size: var(--ui-fs-11); }

/* ---------- 行菜单 ---------- */
.fx-menu { max-height: calc(100dvh - 16px); overflow: auto; }

/* ---------- 上传队列 ---------- */
.fx-uploads {
  position: fixed;
  right: var(--ui-s5);
  bottom: var(--ui-s5);
  z-index: 900;
  width: 320px;
  box-shadow: 0 18px 48px rgba(9, 13, 20, 0.28);
}
.fx-uploads .ui-panel__head { flex-direction: row; align-items: center; }
.fx-uploads__body { max-height: 46vh; overflow-y: auto; }
.fx-uploads__row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 4px 8px;
  align-items: center;
  padding: var(--ui-s2) var(--ui-s4);
}
.fx-uploads__row + .fx-uploads__row { border-top: 1px solid var(--ui-line); }
.fx-uploads__name { font-size: var(--ui-fs-12); }
.fx-uploads__bar { grid-column: 1 / -1; }

/* ---------- 预览 / 属性 ---------- */
.fx-preview { min-height: 200px; max-height: 62vh; overflow: auto; }
.fx-preview__hint {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--ui-s2);
  padding: 40px var(--ui-s4);
  color: var(--ui-ink-3);
  font-size: var(--ui-fs-13);
}
.fx-preview__img { display: block; max-width: 100%; margin: 0 auto; border-radius: var(--ui-r-sm); }
.fx-mode-input { width: 120px; }

/* ---------- 全盘搜索 ---------- */
.fx-gs { display: flex; flex-direction: column; gap: var(--ui-s3); min-width: 0; }
.fx-gs__hint {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--ui-s2);
  padding: var(--ui-s5) 0;
  color: var(--ui-ink-3);
  font-size: var(--ui-fs-13);
}
.fx-gs__name { display: flex; align-items: center; gap: 8px; min-width: 0; }
.fx-gs__path { display: block; max-width: 100%; font-size: var(--ui-fs-12); color: var(--ui-ink-3); }

/* ---------- 停靠编辑器 ---------- */
.fx-editor {
  position: sticky;
  top: var(--ui-s4);
  min-width: 0;
  height: calc(100dvh - 140px);
  overflow: hidden;
}
.fx-editor > * { flex: 1 1 auto; min-height: 0; }
.fx-editor__grip {
  position: absolute;
  left: calc(var(--ui-s4) / -2);
  top: 0;
  bottom: 0;
  width: var(--ui-s4);
  z-index: 3;
  cursor: col-resize;
  touch-action: none;
}
.fx-editor__grip::after {
  content: '';
  position: absolute;
  left: 50%;
  top: 50%;
  width: 2px;
  height: 36px;
  margin: -18px 0 0 -1px;
  border-radius: 1px;
  background: var(--ui-line-strong);
  opacity: 0;
  transition: opacity var(--ui-dur) var(--ui-ease);
}
.fx-editor__grip:hover::after,
.fx-editor__grip:active::after { opacity: 1; }

.fx-split.is-editor-open { grid-template-columns: 248px minmax(0, 1fr) var(--fx-editor-w, 480px); }
.fx-split.is-editor-max { grid-template-columns: minmax(0, 1fr); }
.fx-split.is-editor-max > .fx-side,
.fx-split.is-editor-max > .fx-main { display: none; }

/* ---------- 响应式 ---------- */
@media (min-width: 981px) and (max-width: 1240px) {
  /* 三栏太挤时收起目录树，编辑器与列表并排 */
  .fx-split.is-editor-open { grid-template-columns: minmax(0, 1fr) var(--fx-editor-w, 480px); }
  .fx-split.is-editor-open > .fx-side { display: none; }
}
@media (max-width: 980px) {
  .fx-split,
  .fx-split.is-editor-open,
  .fx-split.is-editor-max { grid-template-columns: minmax(0, 1fr); }
  .fx-split.is-editor-open > .fx-main { display: none; }
  /* 窄屏：编辑器独占内容区，扣掉页面头部、工具栏与底部导航后一屏放下 */
  .fx-editor { height: calc(100dvh - 340px); min-height: 360px; }
  .fx-editor__grip { display: none; }
  .fx-side {
    position: fixed;
    inset: 0 auto 0 0;
    z-index: 60;
    width: 268px;
    max-height: none;
    border-radius: 0;
    box-shadow: 0 18px 48px rgba(9, 13, 20, 0.32);
    transform: translateX(-104%);
    transition: transform 200ms var(--ui-ease);
  }
  .fx-side.is-open { transform: none; }
  .fx-only-mobile { display: inline-flex; }
  .fx-filter { flex: 1 1 auto; width: auto; }
  .fx-body { max-height: none; }
}
@media (max-width: 640px) {
  .fx-table th:nth-child(4),
  .fx-table td:nth-child(4),
  .fx-table th:nth-child(5),
  .fx-table td:nth-child(5),
  .fx-table th:nth-child(6),
  .fx-table td:nth-child(6) { display: none; }
  .fx-table__name { min-width: 0; }
  .fx-uploads { left: var(--ui-s3); right: var(--ui-s3); width: auto; }
}
</style>
