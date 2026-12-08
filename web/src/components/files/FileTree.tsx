import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react'
import { ChevronRight, Folder, FolderOpen } from 'lucide-react'
import api from '../../api'
import { Alert, Button } from '../kit'

interface TreeNode { name: string; path: string; hasChildren: boolean; loaded: boolean; loading: boolean; expanded: boolean; children: TreeNode[]; depth: number }
export interface FileTreeHandle { refresh: () => Promise<void> }
const normalize = (path: string) => path.replace(/\\/g, '/').replace(/\/+$/, '') || '/'
const makeNode = (name: string, path: string, hasChildren: boolean, depth: number): TreeNode => ({ name, path, hasChildren, loaded: false, loading: false, expanded: false, children: [], depth })

export const FileTree = forwardRef<FileTreeHandle, { path: string; onSelect: (path: string) => void }>(function FileTree({ path, onSelect }, ref) {
  const [root, setRoot] = useState<TreeNode | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const rootRef = useRef<TreeNode | null>(null)
  // WEB-02：per-node 请求代次见下方 seqByNode
  const pathRef = useRef(path)
  const commit = useCallback((node: TreeNode | null) => { rootRef.current = node; setRoot(node) }, [])

  const replaceNode = useCallback((target: TreeNode) => {
    const update = (node: TreeNode): TreeNode => node.path === target.path ? target : { ...node, children: node.children.map(update) }
    const current = rootRef.current
    if (!current) return
    commit(current.path === target.path ? target : update(current))
  }, [commit])

  // WEB-02：按节点隔离请求代次——此前全局 sequence 使「展开 B 使 A 响应失效但
  // A 留在 loading」；per-node seq 后 A/B 任意倒序响应各自结束自己的 loading。
  const seqByNode = useRef<Map<string, number>>(new Map())

  const loadChildren = useCallback(async (node: TreeNode) => {
    const seq = (seqByNode.current.get(node.path) || 0) + 1
    seqByNode.current.set(node.path, seq)
    replaceNode({ ...node, loading: true })
    try {
      const result = await api.get('/files/tree', { params: { path: node.path } }) as { path?: string; dirs?: Array<{ name: string; path: string; has_children?: boolean }> }
      // WEB-02：该节点有更新的请求（或已被清理）时丢弃本次响应
      if (seqByNode.current.get(node.path) !== seq) return
      seqByNode.current.delete(node.path)
      const children = (result.dirs || []).map((entry) => makeNode(entry.name, entry.path, !!entry.has_children, node.depth + 1))
      // WEB-02：合并树中该节点的最新形态（用户在加载期间的展开动作不丢失，
      // 此前 toggle 先写 expanded 再用旧快照加载，结果可恢复折叠）
      const latest = findNode(rootRef.current, node.path)
      const base = latest || node
      replaceNode({ ...base, path: result.path || node.path, children, loaded: true, loading: false, hasChildren: children.length > 0 })
    } catch (cause) {
      if (seqByNode.current.get(node.path) !== seq) return
      seqByNode.current.delete(node.path)
      const latest = findNode(rootRef.current, node.path)
      replaceNode({ ...(latest || node), loading: false })
      throw cause
    }
  }, [replaceNode])

  const init = useCallback(async () => {
    setLoading(true)
    setError('')
    const node = { ...makeNode('根目录', '/', true, 0), expanded: true }
    commit(node)
    try { await loadChildren(node) } catch (cause) { setError((cause as Error).message || '目录树加载失败') } finally { setLoading(false) }
  }, [loadChildren, commit])

  const expandTo = useCallback(async (target: string) => {
    let node = rootRef.current
    if (!node) return
    node = { ...node, expanded: true }
    replaceNode(node)
    if (!node.loaded) await loadChildren(node)
    for (const segment of target.split(/[\\/]+/).filter(Boolean)) {
      const current = rootRef.current
      const parent = findNode(current, node.path)
      const next = parent?.children.find((child) => child.name === segment)
      if (!next) break
      const expanded = { ...next, expanded: true }
      replaceNode(expanded)
      if (!expanded.loaded) await loadChildren(expanded)
      node = expanded
    }
  }, [loadChildren, replaceNode])

  const refresh = useCallback(async () => {
    if (!rootRef.current) { await init(); return }
    const refreshNode = async (node: TreeNode): Promise<void> => {
      if (!node.loaded) return
      const expanded = node.children.filter((child) => child.expanded).map((child) => child.name)
      await loadChildren(node)
      const updated = findNode(rootRef.current, node.path)
      for (const child of updated?.children || []) if (expanded.includes(child.name)) { replaceNode({ ...child, expanded: true }); await refreshNode(child) }
    }
    try { await refreshNode(rootRef.current); await expandTo(path) } catch { /* 保留现有树 */ }
  }, [init, loadChildren, expandTo, replaceNode, path])

  useImperativeHandle(ref, () => ({ refresh }), [refresh])
  useEffect(() => { pathRef.current = path }, [path])
  useEffect(() => { const timer = window.setTimeout(() => void init().then(() => expandTo(pathRef.current)).catch(() => {}), 0); return () => window.clearTimeout(timer) }, [init, expandTo])
  useEffect(() => { if (rootRef.current) void expandTo(path).catch(() => {}) }, [path, expandTo])

  const toggle = async (node: TreeNode) => {
    if (node.loading) return
    if (!node.loaded) {
      replaceNode({ ...node, expanded: true })
      try { await loadChildren(node) } catch { replaceNode({ ...node, expanded: false }) }
    } else replaceNode({ ...node, expanded: !node.expanded })
  }
  const rows: TreeNode[] = []
  const walk = (node: TreeNode) => { rows.push(node); if (node.expanded) node.children.forEach(walk) }
  if (root) walk(root)

  if (loading) return <div className="p-3 text-xs text-muted">正在读取目录…</div>
  if (error) return <div className="flex flex-col gap-2 p-3"><Alert tone="danger">{error}</Alert><Button size="sm" onClick={() => void init()}>重试</Button></div>
  return <div role="tree" className="flex flex-col py-1">{rows.map((node) => <div key={node.path} role="treeitem" aria-selected={normalize(node.path) === normalize(path)} aria-expanded={node.hasChildren ? node.expanded : undefined} title={node.path} className={`flex min-h-7 items-center gap-1.5 pr-2 text-xs ${normalize(node.path) === normalize(path) ? 'bg-accent-soft font-semibold text-accent' : 'text-muted hover:bg-surface-secondary hover:text-foreground'}`} style={{ paddingLeft: 8 + node.depth * 14 }}>
    <button type="button" aria-label={node.expanded ? '折叠' : '展开'} className={`grid size-4 place-items-center rounded ${!node.hasChildren && !node.loading ? 'invisible' : ''}`} onClick={() => void toggle(node)}><ChevronRight className={`size-3 transition-transform ${node.expanded ? 'rotate-90' : ''}`} /></button>
    <button type="button" className="flex min-w-0 flex-1 items-center gap-1.5 text-left" onClick={() => onSelect(node.path)}>{node.expanded && node.children.length ? <FolderOpen className="size-3.5 shrink-0" /> : <Folder className="size-3.5 shrink-0" />}<span className="truncate">{node.name}</span>{node.loading ? <span className="ml-auto size-3 animate-spin rounded-full border border-current border-t-transparent" /> : null}</button>
  </div>)}</div>
})

function findNode(node: TreeNode | null, path: string): TreeNode | null {
  if (!node) return null
  if (node.path === path) return node
  for (const child of node.children) { const found = findNode(child, path); if (found) return found }
  return null
}
