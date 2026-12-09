import { useEffect, useRef, useState } from 'react'
import api from '../../api'
import { usePage } from '../../app/page'
import { confirmBox, promptBox, toast } from '../../feedback'
import type { DirEntry, EditorTab } from '../../components/files/editor/types'
import { CHUNK_SIZE, MAX_EDIT_SIZE, baseName, isArchive, isImage, isRootPath, joinPath, modeToOctal, parentPath, pathCrumbs, sortFiles, type FileRow } from './file-utils'

export interface UploadTask { id: string; name: string; size: number; loaded: number; status: 'running' | 'done' | 'error'; error: string }
export interface SearchResult { name: string; path: string; is_dir: boolean }
export interface SearchInfo { scanned: number; elapsed_ms: number; truncated: boolean }

const ask = async (title: string, content: string, value = ''): Promise<string | null> => {
  try { return (await promptBox({ title, content, value })).value } catch { return null }
}
const confirm = async (content: string, title = '确认', danger = false) => {
  try { await confirmBox({ title, content, okText: '确定', cancelText: '取消', danger }); return true } catch { return false }
}

export function useFilesModel() {
  const page = usePage()
  const initialPath = typeof page.route.query.path === 'string' ? page.route.query.path : '/'
  const [path, setPath] = useState(initialPath)
  // WEB-23：上传是长任务，结束后按「当下」路径决定是否刷新（effect 同步 ref 合规）
  const pathRef = useRef(path)
  useEffect(() => { pathRef.current = path }, [path])
  const [pathInput, setPathInput] = useState(initialPath)
  const [pathEditing, setPathEditing] = useState(false)
  const [items, setItems] = useState<FileRow[]>([])
  const [loading, setLoading] = useState(false)
  const [selection, setSelection] = useState<FileRow[]>([])
  const [keyword, setKeyword] = useState('')
  const [view, setView] = useState<'table' | 'grid'>('table')
  const [sortKey, setSortKey] = useState<'name' | 'size' | 'mtime'>('name')
  const [sortAsc, setSortAsc] = useState(true)
  const [navHistory, setNavHistory] = useState<string[]>(['/'])
  const [navIndex, setNavIndex] = useState(0)
  const [clipboard, setClipboard] = useState<{ mode: 'copy' | 'cut'; items: FileRow[] } | null>(null)
  const [uploads, setUploads] = useState<UploadTask[]>([])
  const [searchDlg, setSearchDlg] = useState(false)
  const [searchQ, setSearchQ] = useState('')
  const [searchDirs, setSearchDirs] = useState(false)
  const [searchLoading, setSearchLoading] = useState(false)
  const [searchItems, setSearchItems] = useState<SearchResult[]>([])
  const [searchInfo, setSearchInfo] = useState<SearchInfo | null>(null)
  const [tabs, setTabs] = useState<EditorTab[]>([])
  const [activePath, setActivePath] = useState('')
  const [editSaving, setEditSaving] = useState(false)
  const [previewDlg, setPreviewDlg] = useState(false)
  const [previewRow, setPreviewRow] = useState<FileRow | null>(null)
  const [previewText, setPreviewText] = useState('')
  const [previewUrl, setPreviewUrl] = useState('')
  const [previewLoading, setPreviewLoading] = useState(false)
  const [previewError, setPreviewError] = useState('')
  const [propDlg, setPropDlg] = useState(false)
  const [propRow, setPropRow] = useState<FileRow | null>(null)
  const [propMode, setPropMode] = useState('')
  const [propSaving, setPropSaving] = useState(false)
  const [propError, setPropError] = useState('')
  const [menu, setMenu] = useState<{ open: boolean; x: number; y: number; row: FileRow | null }>({ open: false, x: 0, y: 0, row: null })
  const loadSequence = useRef(0)
  const itemsRef = useRef<FileRow[]>([])
  const searchSequence = useRef(0)
  const previewSequence = useRef(0)
  const savingRef = useRef(false)
  const tabsRef = useRef<EditorTab[]>([])
  const previewUrlRef = useRef('')
  const treeRefresh = useRef<(() => Promise<void>) | null>(null)

  const visibleItems = sortFiles(items, sortKey, sortAsc, keyword)
  const selectedPaths = new Set(selection.map((row) => row.path))
  const allSelected = visibleItems.length > 0 && visibleItems.every((row) => selectedPaths.has(row.path))
  const selectedSize = selection.reduce((total, row) => total + (row.is_dir ? 0 : row.size || 0), 0)
  const dirEntries: DirEntry[] = items.map((row) => ({ name: row.name, path: row.path, is_dir: row.is_dir }))

  const commitTabs = (next: EditorTab[]) => { tabsRef.current = next; setTabs(next) }
  const revokePreview = () => {
    if (previewUrlRef.current) URL.revokeObjectURL(previewUrlRef.current)
    previewUrlRef.current = ''
    setPreviewUrl('')
  }
  const load = async (requestedPath = path): Promise<boolean> => {
    const sequence = ++loadSequence.current
    setSelection([])
    itemsRef.current = []
    setItems([])
    setLoading(true)
    try {
      const result = await api.get('/files/list', { params: { path: requestedPath } }) as { path: string; items?: FileRow[] }
      if (sequence !== loadSequence.current) return false
      setPath(result.path)
      setPathInput(result.path)
      itemsRef.current = result.items || []
      setItems(itemsRef.current)
      return true
    } catch { return false } finally { if (sequence === loadSequence.current) setLoading(false) }
  }
  const pushHistory = (target: string) => {
    if (navHistory[navIndex] === target) return
    const next = navHistory.slice(0, navIndex + 1).concat(target)
    setNavHistory(next)
    setNavIndex(next.length - 1)
  }
  const goPath = async (target: string) => {
    setPath(target)
    setPathEditing(false)
    pushHistory(target)
    return load(target)
  }
  const back = () => { if (navIndex <= 0) return; const index = navIndex - 1; setNavIndex(index); setPath(navHistory[index]); void load(navHistory[index]) }
  const forward = () => { if (navIndex >= navHistory.length - 1) return; const index = navIndex + 1; setNavIndex(index); setPath(navHistory[index]); void load(navHistory[index]) }
  const applyPath = async () => {
    const previous = path
    const target = pathInput.trim() || '/'
    setPath(target)
    const sequence = loadSequence.current + 1
    const success = await load(target)
    if (sequence !== loadSequence.current) return
    if (success) { setPathEditing(false); pushHistory(target) } else { setPath(previous); setPathInput(previous) }
  }
  const startPathEdit = () => { if (pathEditing) return; setPathInput(path); setPathEditing(true) }
  const endPathEdit = () => { setPathEditing(false); setPathInput(path) }
  const reload = async () => { await Promise.all([load(), treeRefresh.current?.()]) }
  const bindTreeRefresh = (refresh: (() => Promise<void>) | null) => { treeRefresh.current = refresh }
  const sortBy = (key: 'name' | 'size' | 'mtime') => { if (sortKey === key) setSortAsc((current) => !current); else { setSortKey(key); setSortAsc(true) } }
  const toggleRow = (row: FileRow) => setSelection((current) => current.some((item) => item.path === row.path) ? current.filter((item) => item.path !== row.path) : current.concat(row))
  const toggleAll = () => setSelection(allSelected ? [] : visibleItems.slice())
  const clickRow = (row: FileRow, multiple: boolean) => { if (multiple) return toggleRow(row); setSelection(selectedPaths.has(row.path) && selection.length === 1 ? [] : [row]) }
  const openRow = (row: FileRow) => { if (row.is_dir) void goPath(row.path); else void preview(row) }

  const mkdir = async () => { const name = await ask('新建目录', '输入目录名称'); if (!name) return; await api.post('/files/mkdir', { path, name }); await reload() }
  const newFile = async () => { const name = await ask('新建文件', '输入文件名'); if (!name) return; await api.post('/files/save', { path: joinPath(path, name), content: '' }); await reload() }
  const rename = async (row: FileRow) => { const name = await ask('重命名', '输入新名称', row.name); if (!name || name === row.name) return; await api.post('/files/rename', { path: row.path, name }); await reload() }
  const delOne = async (row: FileRow) => { if (!(await confirm(`确认删除「${row.name}」？将移入面板回收站`, '删除', true))) return; await api.post('/files/delete', { paths: [row.path] }); await reload() }
  const delSelected = async () => {
    const paths = selection.map((row) => row.path)
    if (!paths.length) return
    if (!(await confirm(`确认删除选中的 ${paths.length} 项？将移入面板回收站`, '删除', true))) return
    await api.post('/files/delete', { paths })
    await reload()
  }
  const compress = async (format: string, rows = selection) => {
    const paths = rows.map((row) => row.path)
    if (!paths.length) return
    const result = await api.post('/files/compress', { paths, format }) as { path?: string }
    toast.success('已生成: ' + (result?.path || ''))
    await reload()
  }
  const decompress = async (row: FileRow) => { const result = await api.post('/files/decompress', { path: row.path }) as { path?: string }; toast.success('已解压到: ' + (result?.path || '')); await reload() }
  const copySel = (rows: FileRow[]) => { setClipboard({ mode: 'copy', items: rows.slice() }); toast.success(`已复制 ${rows.length} 项，可到目标目录粘贴`) }
  const cutSel = (rows: FileRow[]) => { setClipboard({ mode: 'cut', items: rows.slice() }); toast.success(`已剪切 ${rows.length} 项，可到目标目录粘贴`) }
  const paste = async () => {
    if (!clipboard?.items.length) return
    const snapshot = clipboard
    const paths = snapshot.items.map((row) => row.path)
    if (snapshot.mode === 'copy') {
      const result = await api.post('/files/copy', { paths, dst: path }) as { items?: unknown[] }
      toast.success(`已复制 ${result?.items?.length ?? paths.length} 项`)
    } else {
      for (const source of paths) await api.post('/files/move', { src: source, dst: path })
      toast.success(`已移动 ${paths.length} 项`)
      setClipboard(null)
    }
    await reload()
  }
  const download = (row: FileRow) => { const anchor = document.createElement('a'); anchor.href = `/api/files/download?path=${encodeURIComponent(row.path)}`; anchor.click() }

  const runSearch = async () => {
    const query = searchQ.trim()
    if (!query || searchLoading) return
    const sequence = ++searchSequence.current
    setSearchLoading(true)
    try {
      const result = await api.get('/files/search', { params: { q: query, type: searchDirs ? 'all' : 'file', limit: 200 } }) as { items?: SearchResult[]; scanned?: number; elapsed_ms?: number; truncated?: boolean }
      if (sequence !== searchSequence.current) return
      setSearchItems(result?.items || [])
      setSearchInfo({ scanned: result?.scanned ?? 0, elapsed_ms: result?.elapsed_ms ?? 0, truncated: !!result?.truncated })
    } catch { if (sequence === searchSequence.current) { setSearchItems([]); setSearchInfo(null) } } finally { if (sequence === searchSequence.current) setSearchLoading(false) }
  }
  const locateResult = async (row: SearchResult) => { setSearchDlg(false); await goPath(parentPath(row.path)); const hit = itemsRef.current.find((item) => item.path === row.path); setSelection(hit ? [hit] : []) }

  const openTab = async (target: string) => {
    if (tabsRef.current.some((tab) => tab.path === target)) { setActivePath(target); return }
    const tab: EditorTab = { path: target, name: baseName(target), content: '', savedContent: '', eol: 'LF', loading: true }
    commitTabs(tabsRef.current.concat(tab))
    setActivePath(target)
    try {
      const result = await api.get('/files/read', { params: { path: target } }) as { content?: string }
      const current = tabsRef.current.find((item) => item.path === target)
      if (!current) return
      const raw = result?.content ?? ''
      const content = raw.replace(/\r\n/g, '\n')
      commitTabs(tabsRef.current.map((item) => item.path === target ? { ...item, content, savedContent: content, eol: raw.includes('\r\n') ? 'CRLF' : 'LF', loading: false } : item))
    } catch (error) { await closeTab(target, true); toast.error((error as Error).message || '读取失败') }
  }
  const changeEditor = (target: string, content: string) => commitTabs(tabsRef.current.map((tab) => tab.path === target ? { ...tab, content } : tab))
  const saveTab = async (target: string) => {
    const tab = tabsRef.current.find((item) => item.path === target)
    if (!tab || tab.loading || savingRef.current) return
    const snapshot = tab.content
    const eol = tab.eol
    savingRef.current = true
    setEditSaving(true)
    try {
      await api.post('/files/save', { path: target, content: eol === 'CRLF' ? snapshot.replace(/\n/g, '\r\n') : snapshot })
      commitTabs(tabsRef.current.map((item) => item.path === target ? { ...item, savedContent: snapshot } : item))
      toast.success('已保存')
      await load()
    } catch (error) { toast.error((error as Error).message || '保存失败') } finally { savingRef.current = false; setEditSaving(false) }
  }
  const saveAll = async () => { for (const tab of tabsRef.current.slice()) if (tab.content !== tab.savedContent) await saveTab(tab.path) }
  const closeTab = async (target: string, force = false) => {
    const tab = tabsRef.current.find((item) => item.path === target)
    if (!tab) return
    if (!force && tab.content !== tab.savedContent && !(await confirm(`「${tab.name}」有未保存的修改，确定关闭吗？`, '关闭标签'))) return
    const index = tabsRef.current.findIndex((item) => item.path === target)
    const next = tabsRef.current.filter((item) => item.path !== target)
    commitTabs(next)
    if (activePath === target) setActivePath(next[index]?.path || next[index - 1]?.path || '')
  }
  const closeAll = async () => {
    const dirty = tabsRef.current.filter((tab) => tab.content !== tab.savedContent).length
    if (dirty && !(await confirm(`有 ${dirty} 个文件存在未保存的修改，确定全部关闭吗？`, '关闭编辑器'))) return
    commitTabs([])
    setActivePath('')
  }

  const preview = async (row: FileRow) => {
    const sequence = ++previewSequence.current
    revokePreview()
    setPreviewRow(row)
    setPreviewText('')
    setPreviewError('')
    setPreviewDlg(true)
    if (row.link) { setPreviewError('链接文件不支持预览'); return }
    if (isImage(row.name)) {
      setPreviewLoading(true)
      try {
        const blob = await api.get('/files/download', { params: { path: row.path }, responseType: 'blob', timeout: 120000 }) as unknown as Blob
        if (sequence !== previewSequence.current) return
        const url = URL.createObjectURL(blob)
        previewUrlRef.current = url
        setPreviewUrl(url)
      } catch (error) { if (sequence === previewSequence.current) setPreviewError((error as Error).message || '预览失败') } finally { if (sequence === previewSequence.current) setPreviewLoading(false) }
      return
    }
    if (row.size > MAX_EDIT_SIZE) { setPreviewError('文件超过 2MB，请下载后查看'); return }
    setPreviewLoading(true)
    try {
      const result = await api.get('/files/read', { params: { path: row.path } }) as { content?: string }
      if (sequence === previewSequence.current) setPreviewText(result?.content ?? '')
    } catch (error) { if (sequence === previewSequence.current) setPreviewError((error as Error).message || '无法读取文件') } finally { if (sequence === previewSequence.current) setPreviewLoading(false) }
  }
  const editFromPreview = () => { const row = previewRow; setPreviewDlg(false); if (row) void openTab(row.path) }
  const openProps = (row: FileRow) => { setPropRow(row); setPropMode(modeToOctal(row.mode)); setPropError(''); setPropDlg(true) }
  const saveMode = async () => {
    if (!propRow || propSaving) return
    const mode = propMode.trim()
    if (!/^[0-7]{3,4}$/.test(mode)) { setPropError('请输入 3 位八进制权限，例如 644'); return }
    setPropSaving(true)
    try { await api.post('/files/chmod', { path: propRow.path, mode }); toast.success('权限已更新'); setPropDlg(false); await load() } finally { setPropSaving(false) }
  }

  const openRowMenu = (event: { clientX: number; clientY: number; preventDefault: () => void }, row: FileRow) => {
    event.preventDefault()
    setMenu({ open: true, x: Math.max(8, Math.min(event.clientX, window.innerWidth - 230)), y: Math.max(8, Math.min(event.clientY, window.innerHeight - 40)), row })
  }
  const closeMenu = () => setMenu((current) => current.open ? { ...current, open: false } : current)
  const runMenu = (key: string) => {
    const row = menu.row
    closeMenu()
    if (!row) return
    if (key === 'open') openRow(row)
    else if (key === 'preview') void preview(row)
    else if (key === 'edit') void openTab(row.path)
    else if (key === 'download') download(row)
    else if (key === 'copy') copySel([row])
    else if (key === 'cut') cutSel([row])
    else if (key === 'rename') void rename(row)
    else if (key === 'unzip') void decompress(row)
    else if (key === 'zip') void compress('zip', [row])
    else if (key === 'targz') void compress('targz', [row])
    else if (key === 'props') openProps(row)
    else if (key === 'del') void delOne(row)
  }

  const uploadFiles = async (files: File[]) => {
    const targetPath = path
    for (const file of files) {
      const id = `${Date.now()}-${Math.random()}`
      const task: UploadTask = { id, name: file.name, size: file.size, loaded: 0, status: 'running', error: '' }
      setUploads((current) => current.concat(task))
      const update = (patch: Partial<UploadTask>) => setUploads((current) => current.map((item) => item.id === id ? { ...item, ...patch } : item))
      try {
        if (file.size <= CHUNK_SIZE) {
          const form = new FormData()
          form.append('file', file)
          form.append('path', targetPath)
          await api.post('/files/upload', form, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 300000, onUploadProgress: (event) => update({ loaded: Math.min(file.size, event.loaded || 0) }) })
        } else {
          const uploadId = (crypto.randomUUID?.() || Math.random().toString(16).slice(2)).replace(/-/g, '').padEnd(32, '0').slice(0, 32)
          const total = Math.ceil(file.size / CHUNK_SIZE)
          const target = joinPath(targetPath, file.name)
          for (let index = 0; index < total; index++) {
            const blob = file.slice(index * CHUNK_SIZE, (index + 1) * CHUNK_SIZE)
            await api.post(`/files/upload-chunk?path=${encodeURIComponent(target)}&upload_id=${uploadId}&index=${index}&size=${blob.size}`, blob, { headers: { 'Content-Type': 'application/octet-stream' }, timeout: 600000 })
            update({ loaded: Math.min(file.size, (index + 1) * CHUNK_SIZE) })
          }
          await api.post('/files/upload-finish', { path: target, upload_id: uploadId, total, size: file.size }, { timeout: 300000 })
        }
        update({ loaded: file.size, status: 'done' })
      } catch (error) { update({ status: 'error', error: (error as Error).message || '上传失败' }) }
    }
    // WEB-23：仍停留在上传目标目录才刷新列表；用户已导航离开则只提示完成，
    // 不把视图强行拉回上传目标（上传目标本身始终是发起时的 targetPath）。
    if (pathRef.current === targetPath) await load(targetPath)
    else toast.info('上传任务已结束（文件已写入 ' + targetPath + '）')
  }

  useEffect(() => {
    let cancelled = false
    const timer = window.setTimeout(() => {
      void load(initialPath).then((success) => { if (!cancelled && success) { setNavHistory([initialPath]); setNavIndex(0) } })
    }, 0)
    const close = () => closeMenu()
    document.addEventListener('click', close)
    document.addEventListener('scroll', close, true)
    return () => { cancelled = true; window.clearTimeout(timer); document.removeEventListener('click', close); document.removeEventListener('scroll', close, true) }
    // 目录深链仅在挂载时读取。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  useEffect(() => () => { loadSequence.current++; searchSequence.current++; previewSequence.current++; revokePreview() }, [])

  return {
    path, pathInput, pathEditing, items, loading, selection, keyword, view, sortKey, sortAsc, navHistory, navIndex, clipboard, uploads,
    visibleItems, allSelected, someSelected: selection.length > 0 && !allSelected, selectedSize, dirEntries, isRoot: isRootPath(path), crumbs: pathCrumbs(path),
    setPathInput, setPathEditing, endPathEdit, setKeyword, setView, goPath, back, forward, applyPath, startPathEdit, reload, bindTreeRefresh, sortBy, toggleRow, toggleAll, clickRow, openRow,
    mkdir, newFile, rename, delOne, delSelected, compress, decompress, copySel, cutSel, paste, download,
    searchDlg, setSearchDlg, searchQ, setSearchQ, searchDirs, setSearchDirs, searchLoading, searchItems, searchInfo, runSearch, locateResult,
    tabs, activePath, setActivePath, editSaving, openTab, changeEditor, saveTab, saveAll, closeTab, closeAll,
    previewDlg, setPreviewDlg, previewRow, previewText, previewUrl, previewLoading, previewError, preview, editFromPreview,
    propDlg, setPropDlg, propRow, propMode, setPropMode, propSaving, propError, openProps, saveMode,
    menu, openRowMenu, closeMenu, runMenu, uploadFiles, isArchive
  }
}
