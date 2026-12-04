<template>
  <div class="fx-tree">
    <div v-if="rootLoading" class="fx-tree__hint">正在读取目录…</div>
    <div v-else-if="rootError" class="fx-tree__hint is-error">
      <span>{{ rootError }}</span>
      <button type="button" class="fx-tree__retry" @click="init">重试</button>
    </div>
    <div v-else class="fx-tree__rows">
      <button
        v-for="node in rows"
        :key="node.path"
        type="button"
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
          <FolderOpenFilled v-if="node.expanded && node.children.length" />
          <FolderFilled v-else />
        </span>
        <span class="fx-tree__name">{{ node.name }}</span>
        <span v-if="node.loading" class="fx-tree__spin" />
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { FolderFilled, FolderOpenFilled, RightOutlined } from '@ant-design/icons-vue'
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
.fx-tree__hint { padding: 14px 12px; color: var(--wm-ink-3); font-size: 12px; line-height: 1.7; }
.fx-tree__hint.is-error { color: var(--wm-danger); display: flex; flex-direction: column; gap: 6px; align-items: flex-start; }
.fx-tree__retry {
  border: 1px solid var(--wm-line-strong); background: var(--wm-surface); color: var(--wm-ink-2);
  border-radius: var(--wm-r-sm); padding: 2px 10px; font-size: 12px; cursor: pointer;
}
.fx-tree__rows { display: flex; flex-direction: column; padding: 4px 0; }
.fx-tree__row {
  display: flex; align-items: center; gap: 6px; width: 100%; min-height: 30px;
  padding: 3px 10px 3px 8px; border: 0; background: transparent; text-align: left;
  color: var(--wm-ink-2); font-size: 13px; cursor: pointer;
  transition: background var(--wm-dur-fast), color var(--wm-dur-fast);
}
.fx-tree__row:hover { background: var(--wm-surface-3); color: var(--wm-ink); }
.fx-tree__row.is-active {
  background: var(--wm-primary-soft); color: var(--wm-primary); font-weight: 600;
  box-shadow: inset 2px 0 0 var(--wm-primary);
}
.fx-tree__caret {
  display: inline-grid; place-items: center; width: 16px; height: 16px; flex: 0 0 16px;
  border-radius: 4px; font-size: 10px; color: var(--wm-ink-3);
  transition: transform var(--wm-dur-fast), background var(--wm-dur-fast);
}
.fx-tree__caret:hover { background: var(--wm-line); color: var(--wm-ink); }
.fx-tree__caret.is-open { transform: rotate(90deg); }
.fx-tree__caret.is-leaf { visibility: hidden; }
.fx-tree__ico { display: inline-grid; place-items: center; font-size: 14px; color: var(--wm-p-amber); flex: 0 0 auto; }
.fx-tree__name { min-width: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-tree__spin {
  width: 12px; height: 12px; flex: 0 0 12px; border-radius: 50%;
  border: 2px solid var(--wm-primary); border-right-color: transparent; animation: fx-spin .7s linear infinite;
}
@keyframes fx-spin { to { transform: rotate(360deg); } }
</style>
