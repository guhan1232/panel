<template>
  <div class="fx-tree">
    <div v-if="rootLoading" class="fx-tree__hint">
      <span class="ui-spin" aria-hidden="true" />
      <span>正在读取目录…</span>
    </div>
    <div v-else-if="rootError" class="fx-tree__hint fx-tree__hint--error">
      <UiAlert tone="danger">{{ rootError }}</UiAlert>
      <UiButton size="sm" @click="init">重试</UiButton>
    </div>
    <div v-else class="fx-tree__rows" role="tree">
      <button
        v-for="node in rows"
        :key="node.path"
        type="button"
        role="treeitem"
        :aria-selected="isActive(node)"
        :aria-expanded="node.hasChildren ? node.expanded : undefined"
        class="fx-tree__row"
        :class="{ 'is-active': isActive(node) }"
        :style="{ paddingLeft: 8 + node.depth * 14 + 'px' }"
        :title="node.path"
        @click="select(node)"
      >
        <span
          class="fx-tree__caret"
          :class="{ 'is-open': node.expanded, 'is-leaf': !node.hasChildren && !node.loading }"
          @click.stop="toggle(node)"
        >
          <RightOutlined v-if="node.hasChildren || node.loading" />
        </span>
        <span class="fx-tree__ico">
          <FolderOpenFill v-if="node.expanded && node.children.length" />
          <FolderFill v-else />
        </span>
        <span class="fx-tree__name">{{ node.name }}</span>
        <span v-if="node.loading" class="ui-spin" aria-hidden="true" />
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { FolderFill, FolderOpenFill, RightOutlined } from '../../ui/icons'
import api from '../../api'

interface Node {
  name: string
  path: string
  hasChildren: boolean
  loaded: boolean
  loading: boolean
  expanded: boolean
  children: Node[]
  depth: number
}

const props = defineProps<{ path: string }>()
const emit = defineEmits<{ (e: 'select', path: string): void }>()

const root = ref<Node | null>(null)
const rootLoading = ref(false)
const rootError = ref('')

const norm = (p: string) => p.replace(/\\/g, '/').replace(/\/+$/, '') || '/'

function makeNode(name: string, path: string, hasChildren: boolean, depth: number): Node {
  return { name, path, hasChildren, loaded: false, loading: false, expanded: false, children: [], depth }
}

async function loadChildren(node: Node) {
  node.loading = true
  try {
    const d: any = await api.get('/files/tree', { params: { path: node.path } })
    if (node === root.value && d?.path) node.path = d.path
    const dirs = Array.isArray(d?.dirs) ? d.dirs : []
    node.children = dirs.map((x: any) => makeNode(x.name, x.path, !!x.has_children, node.depth + 1))
    node.loaded = true
    node.hasChildren = node.children.length > 0
  } finally {
    node.loading = false
  }
}

async function init() {
  rootLoading.value = true
  rootError.value = ''
  const node = makeNode('根目录', '/', true, 0)
  node.expanded = true
  root.value = node
  try {
    await loadChildren(node)
  } catch (e: any) {
    rootError.value = e?.message || '目录树加载失败'
  } finally {
    rootLoading.value = false
  }
}

// 逐级展开到当前路径：路径所在层必须已加载，否则先补拉。
async function expandTo(target: string) {
  if (!root.value) return
  let node: Node = root.value
  node.expanded = true
  if (!node.loaded) await loadChildren(node)
  for (const seg of target.split(/[\\/]+/).filter(Boolean)) {
    const next = node.children.find(c => c.name === seg)
    if (!next) break
    next.expanded = true
    if (!next.loaded) await loadChildren(next)
    node = next
  }
}

async function toggle(node: Node) {
  if (node.loading) return
  if (!node.loaded) {
    node.expanded = true
    try {
      await loadChildren(node)
    } catch {
      node.expanded = false
    }
    return
  }
  node.expanded = !node.expanded
}

function select(node: Node) {
  emit('select', node.path)
}

function isActive(node: Node) {
  return norm(node.path) === norm(props.path)
}

async function refreshNode(node: Node) {
  if (!node.loaded) return
  const keep = node.children.filter(c => c.expanded).map(c => c.name)
  await loadChildren(node)
  for (const child of node.children) {
    if (keep.includes(child.name)) {
      child.expanded = true
      await refreshNode(child)
    }
  }
}

async function refresh() {
  if (!root.value) {
    await init()
    return
  }
  try {
    await refreshNode(root.value)
    await expandTo(props.path)
  } catch {
    /* 刷新失败时保留现有树 */
  }
}

const rows = computed(() => {
  const out: Node[] = []
  const walk = (n: Node) => {
    out.push(n)
    if (n.expanded) n.children.forEach(walk)
  }
  if (root.value) walk(root.value)
  return out
})

watch(
  () => props.path,
  p => {
    expandTo(p).catch(() => {})
  }
)

onMounted(async () => {
  await init()
  await expandTo(props.path).catch(() => {})
})

defineExpose({ refresh })
</script>

<style scoped>
.fx-tree { min-height: 120px; }
.fx-tree__hint {
  display: flex;
  align-items: center;
  gap: var(--ui-s2);
  padding: var(--ui-s3);
  color: var(--ui-ink-3);
  font-size: var(--ui-fs-12);
  line-height: 1.7;
}
.fx-tree__hint--error {
  flex-direction: column;
  align-items: stretch;
  gap: var(--ui-s2);
}
.fx-tree__rows { display: flex; flex-direction: column; padding: var(--ui-s1) 0; }

.fx-tree__row {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  min-height: 28px;
  padding: 2px var(--ui-s2) 2px var(--ui-s2);
  border: 0;
  border-radius: 0;
  background: transparent;
  text-align: left;
  color: var(--ui-ink-2);
  font-size: var(--ui-fs-13);
  cursor: pointer;
  transition: background var(--ui-dur) var(--ui-ease), color var(--ui-dur) var(--ui-ease);
}
.fx-tree__row:hover { background: var(--ui-sunken); color: var(--ui-ink); }
.fx-tree__row.is-active {
  background: var(--ui-primary-soft);
  color: var(--ui-primary);
  font-weight: 600;
  box-shadow: inset 2px 0 0 var(--ui-primary);
}

.fx-tree__caret {
  display: inline-grid;
  place-items: center;
  width: 16px;
  height: 16px;
  flex: 0 0 16px;
  border-radius: var(--ui-r-xs);
  font-size: 10px;
  color: var(--ui-ink-4);
  transition: transform var(--ui-dur) var(--ui-ease), background var(--ui-dur) var(--ui-ease);
}
.fx-tree__caret:hover { background: var(--ui-line); color: var(--ui-ink); }
.fx-tree__caret.is-open { transform: rotate(90deg); }
.fx-tree__caret.is-leaf { visibility: hidden; }

.fx-tree__ico {
  display: inline-grid;
  place-items: center;
  flex: 0 0 auto;
  font-size: 14px;
  color: var(--ui-ink-3);
}
.fx-tree__row.is-active .fx-tree__ico { color: var(--ui-primary); }

.fx-tree__name {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
