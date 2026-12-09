import { useEffect, useRef, useState } from 'react'
import { Archive, ArrowLeft, ArrowRight, ClipboardPaste, Copy, FilePlus2, FolderPlus, Grid2X2, List, MoreHorizontal, PanelLeft, Recycle, RefreshCw, Scissors, Search, Trash2, Upload } from 'lucide-react'
import { Alert, Button, DataTable, Descriptions, Dialog, Drawer, EmptyState, FormField, Input, PageHeader, Panel, SelectField, StatusPill, type DataTableColumn } from '../../components/kit'
import { FileIcon } from '../../components/files/FileIcon'
import { FileTree, type FileTreeHandle } from '../../components/files/FileTree'
import { RecyclePanel } from '../../components/files/RecyclePanel'
import { VscEditor } from '../../components/files/editor/VscEditor'
import { fmtBytes, fmtTime } from '../../utils'
import { MAX_EDIT_SIZE } from './file-utils'
import { useFilesModel } from './useFilesModel'
import type { FileRow } from './file-utils'

export default function FilesPage() {
  const model = useFilesModel()
  const tree = useRef<FileTreeHandle>(null)
  const uploadInput = useRef<HTMLInputElement>(null)
  const [sideOpen, setSideOpen] = useState(false)
  const [binOpen, setBinOpen] = useState(false)
  const [dragging, setDragging] = useState(false)
  const [editorMax, setEditorMax] = useState(false)
  const [editorW, setEditorW] = useState(() => Number(localStorage.getItem('fx_editor_w')) || Math.round(Math.min(820, Math.max(380, window.innerWidth * 0.42))))
  const split = useRef<HTMLDivElement>(null)

  useEffect(() => { model.bindTreeRefresh(tree.current?.refresh || null) })
  useEffect(() => {
    const resize = () => {
      if (!model.tabs.length) return
      const width = split.current?.clientWidth || window.innerWidth
      const treeWidth = window.innerWidth > 1240 ? 264 : 0
      setEditorW((current) => Math.round(Math.min(Math.max(380, width - treeWidth - 236), Math.max(380, current))))
    }
    window.addEventListener('resize', resize)
    return () => window.removeEventListener('resize', resize)
  }, [model.tabs.length])

  const startResize = (event: React.PointerEvent) => {
    const startX = event.clientX
    const startW = editorW
    let latestW = editorW
    const move = (next: PointerEvent) => {
      const width = split.current?.clientWidth || window.innerWidth
      const treeWidth = window.innerWidth > 1240 ? 264 : 0
      const max = Math.max(380, width - treeWidth - 236)
      latestW = Math.round(Math.min(max, Math.max(380, startW + startX - next.clientX)))
      setEditorW(latestW)
    }
    const up = () => { window.removeEventListener('pointermove', move); window.removeEventListener('pointerup', up); localStorage.setItem('fx_editor_w', String(latestW)) }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
    event.preventDefault()
  }

  const columns: DataTableColumn<FileRow>[] = [
    { key: 'select', header: <input type="checkbox" aria-label="全选" checked={model.allSelected} ref={(element) => { if (element) element.indeterminate = model.someSelected }} onChange={model.toggleAll} />, width: 40, cell: (row) => <input type="checkbox" aria-label={`选择 ${row.name}`} checked={model.selection.some((item) => item.path === row.path)} onChange={() => model.toggleRow(row)} /> },
    { key: 'name', header: '名称', width: 260, cell: (row) => <button type="button" className="flex min-w-0 items-center gap-2 text-left" onDoubleClick={() => { if (!row.is_dir) model.openRow(row) }} onClick={() => { if (row.is_dir) model.openRow(row); else model.clickRow(row, false) }} onContextMenu={(event) => model.openRowMenu(event, row)}><FileIcon name={row.name} isDir={row.is_dir} link={row.link} /><span className={`truncate ${row.is_dir ? 'font-semibold' : 'font-mono'}`}>{row.name}{row.is_dir ? '/' : ''}</span>{row.link ? <span className="text-xs text-muted">链接</span> : null}</button> },
    { key: 'size', header: '大小', width: 110, align: 'end', cell: (row) => <span className="font-mono">{row.is_dir ? '-' : fmtBytes(row.size)}</span> },
    { key: 'mtime', header: '修改时间', width: 180, cell: (row) => <span className="font-mono text-muted">{fmtTime(row.mtime)}</span> },
    { key: 'mode', header: '权限', width: 120, cell: (row) => <span className="font-mono text-muted">{row.mode}</span> },
    { key: 'actions', header: '操作', width: 90, align: 'end', cell: (row) => <button type="button" aria-label={`${row.name} 更多操作`} className="rounded p-1 text-muted hover:bg-surface-secondary" onClick={(event) => model.openRowMenu({ clientX: event.clientX, clientY: event.clientY, preventDefault: () => {} }, row)}><MoreHorizontal className="size-4" /></button> }
  ]
  const menuGroups = model.menu.row ? [
    { label: '打开', items: [...(model.menu.row.is_dir ? [{ key: 'open', label: '打开' }] : [{ key: 'preview', label: '预览' }, ...(!model.menu.row.link && model.menu.row.size <= MAX_EDIT_SIZE ? [{ key: 'edit', label: '编辑' }] : []), ...(!model.menu.row.link ? [{ key: 'download', label: '下载' }] : [])])] },
    { label: '整理', items: [{ key: 'copy', label: '复制' }, { key: 'cut', label: '剪切' }, { key: 'rename', label: '重命名' }, ...(model.isArchive(model.menu.row.name) ? [{ key: 'unzip', label: '解压' }] : []), { key: 'zip', label: '压缩为 .zip' }, { key: 'targz', label: '压缩为 .tar.gz' }, { key: 'props', label: '属性与权限' }] },
    { label: '危险操作', items: [{ key: 'del', label: '删除' }] }
  ] : []

  return (
    <main className={`flex min-w-0 flex-col gap-3 ${dragging ? 'outline-2 outline-accent' : ''}`} onDragOver={(event) => { event.preventDefault(); setDragging(true) }} onDragLeave={() => setDragging(false)} onDrop={(event) => { event.preventDefault(); setDragging(false); const files = Array.from(event.dataTransfer.files); if (files.length) void model.uploadFiles(files) }}>
      <PageHeader title="文件管理" description="浏览、编辑、上传下载、压缩解压与回收站" actions={<div className="flex flex-wrap gap-2"><Button size="sm" icon={PanelLeft} onClick={() => setSideOpen(true)}>目录树</Button><Button size="sm" icon={Recycle} onClick={() => setBinOpen(true)}>回收站</Button><Button size="sm" icon={Search} onClick={() => model.setSearchDlg(true)}>全盘搜索</Button><Button size="sm" icon={Upload} onClick={() => uploadInput.current?.click()}>上传</Button></div>} />
      <input ref={uploadInput} type="file" multiple className="hidden" onChange={(event) => { const files = Array.from(event.target.files || []); if (files.length) void model.uploadFiles(files); event.target.value = '' }} />

      <Panel dense>
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" icon={ArrowLeft} ariaLabel="后退" disabled={model.navIndex <= 0} onClick={model.back} /><Button size="sm" icon={ArrowRight} ariaLabel="前进" disabled={model.navIndex >= model.navHistory.length - 1} onClick={model.forward} />
          {model.isRoot ? <span className="px-2 text-sm text-muted">/</span> : <Button size="sm" onClick={() => void model.goPath('/')}>根目录</Button>}
          <div className="flex min-w-48 flex-1 flex-wrap items-center gap-1 text-sm">{model.crumbs.map((crumb, index) => <span key={crumb.path} className="flex items-center gap-1"><span className="text-muted">/</span><button type="button" className="rounded px-1 hover:bg-surface-secondary hover:text-accent" onClick={() => void model.goPath(crumb.path)}>{crumb.name}</button>{index === model.crumbs.length - 1 && model.pathEditing ? <Input autoFocus aria-label="目录路径" value={model.pathInput} onChange={model.setPathInput} onKeyDown={(event) => { if (event.key === 'Enter') void model.applyPath(); if (event.key === 'Escape') model.endPathEdit() }} className="h-8 min-w-48 font-mono" /> : null}</span>)}</div>
          {/* 编辑中不隐藏按钮（一闪即失像「无法输入」）：失焦不关闭，Enter 确认 / Esc 取消 / 点「完成」提交 */}
          <Button size="sm" type="text" onClick={() => (model.pathEditing ? void model.applyPath() : model.startPathEdit())}>{model.pathEditing ? '完成' : '编辑路径'}</Button>
          <Button size="sm" icon={RefreshCw} onClick={() => void model.reload()}>刷新</Button>
        </div>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Button size="sm" icon={FolderPlus} onClick={() => void model.mkdir()}>新建目录</Button><Button size="sm" icon={FilePlus2} onClick={() => void model.newFile()}>新建文件</Button><Button size="sm" icon={Copy} disabled={!model.selection.length} onClick={() => model.copySel(model.selection)}>复制</Button><Button size="sm" icon={Scissors} disabled={!model.selection.length} onClick={() => model.cutSel(model.selection)}>剪切</Button><Button size="sm" icon={ClipboardPaste} disabled={!model.clipboard} onClick={() => void model.paste()}>粘贴</Button><Button size="sm" icon={Archive} disabled={!model.selection.length} onClick={() => void model.compress('zip')}>压缩</Button><Button size="sm" icon={Trash2} type="danger-ghost" disabled={!model.selection.length} onClick={() => void model.delSelected()}>删除</Button>
          <div className="ml-auto flex flex-wrap items-center gap-2"><Input aria-label="筛选当前目录" value={model.keyword} onChange={model.setKeyword} placeholder="筛选当前目录" className="h-8 w-44" /><SelectField ariaLabel="排序字段" className="w-28" value={model.sortKey} onChange={(value) => model.sortBy(String(value) as 'name' | 'size' | 'mtime')} options={[{ value: 'name', label: '名称' }, { value: 'size', label: '大小' }, { value: 'mtime', label: '时间' }]} /><Button size="sm" onClick={() => model.sortBy(model.sortKey)}>{model.sortAsc ? '升序' : '降序'}</Button><Button size="sm" icon={model.view === 'table' ? Grid2X2 : List} onClick={() => model.setView(model.view === 'table' ? 'grid' : 'table')}>{model.view === 'table' ? '图标' : '列表'}</Button></div>
        </div>
        {model.selection.length ? <p className="mt-2 text-xs text-muted">已选 {model.selection.length} 项 · {fmtBytes(model.selectedSize)}</p> : null}
        {model.clipboard ? <p className="mt-1 text-xs text-accent">剪贴板：{model.clipboard.mode === 'copy' ? '复制' : '剪切'} {model.clipboard.items.length} 项</p> : null}
      </Panel>

      {model.uploads.length ? <Panel title="上传任务" dense><div className="flex flex-col gap-2">{model.uploads.map((task) => { const percent = task.size ? Math.min(100, Math.round(task.loaded / task.size * 100)) : task.status === 'done' ? 100 : 0; return <div key={task.id} className="flex items-center gap-3 text-xs"><span className="w-40 truncate font-mono">{task.name}</span><div className="h-1.5 min-w-16 flex-1 overflow-hidden rounded-full bg-surface-tertiary"><div className={`h-full ${task.status === 'error' ? 'bg-danger' : 'bg-accent'}`} style={{ width: `${percent}%` }} /></div><StatusPill label={task.status === 'done' ? '完成' : task.status === 'error' ? task.error || '上传失败' : `${percent}%`} tone={task.status === 'done' ? 'ok' : task.status === 'error' ? 'danger' : 'info'} /></div> })}</div></Panel> : null}

      <div ref={split} className="flex min-w-0 items-start gap-3">
        <aside className="hidden w-64 shrink-0 rounded-2xl bg-surface shadow-[var(--card-shadow)] lg:block"><div className="border-b border-separator px-3 py-2 text-xs font-semibold">目录</div><div className="max-h-[70vh] overflow-auto"><FileTree ref={tree} path={model.path} onSelect={(target) => void model.goPath(target)} /></div></aside>
        <section className="min-w-0 flex-1 rounded-2xl bg-surface shadow-[var(--card-shadow)] p-3">
          {model.view === 'table' ? <DataTable columns={columns} rows={model.visibleItems} rowKey={(row) => row.path} loading={model.loading} emptyTitle="空目录" emptyDescription="上传文件或新建目录开始管理。" ariaLabel="文件列表" /> : <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-5">{model.visibleItems.map((row) => <button type="button" key={row.path} title={row.path} onClick={() => { if (row.is_dir) model.openRow(row); else model.clickRow(row, false) }} onDoubleClick={() => { if (!row.is_dir) model.openRow(row) }} onContextMenu={(event) => model.openRowMenu(event, row)} className={`flex min-w-0 flex-col items-center gap-2 rounded-lg border p-4 ${model.selection.some((item) => item.path === row.path) ? 'border-accent bg-accent-soft' : 'border-separator hover:bg-surface-secondary'}`}><FileIcon name={row.name} isDir={row.is_dir} link={row.link} size="lg" /><span className="w-full truncate text-center font-mono text-xs">{row.name}</span>{!row.is_dir ? <span className="text-[10px] text-muted">{fmtBytes(row.size)}</span> : null}</button>)}{!model.visibleItems.length && !model.loading ? <div className="col-span-full"><EmptyState title="空目录" compact /></div> : null}</div>}
        </section>
        {model.tabs.length ? <><div className="hidden h-[520px] w-1 shrink-0 cursor-col-resize rounded bg-border lg:block" onPointerDown={startResize} /><section className="hidden min-w-0 lg:block" style={{ width: editorW }}><VscEditor tabs={model.tabs} activePath={model.activePath} saving={model.editSaving} entries={model.dirEntries} maximized={editorMax && model.tabs.length > 0} onChange={model.changeEditor} onSave={(target) => void model.saveTab(target)} onSaveAll={() => void model.saveAll()} onClose={(target) => void model.closeTab(target)} onCloseAll={() => void model.closeAll()} onActivate={model.setActivePath} onOpen={(target) => void model.openTab(target)} onToggleMax={() => setEditorMax((current) => !current)} /></section></> : null}
      </div>
      {model.tabs.length ? <section className="lg:hidden"><VscEditor tabs={model.tabs} activePath={model.activePath} saving={model.editSaving} entries={model.dirEntries} maximized={editorMax && model.tabs.length > 0} onChange={model.changeEditor} onSave={(target) => void model.saveTab(target)} onSaveAll={() => void model.saveAll()} onClose={(target) => void model.closeTab(target)} onCloseAll={() => void model.closeAll()} onActivate={model.setActivePath} onOpen={(target) => void model.openTab(target)} onToggleMax={() => setEditorMax((current) => !current)} /></section> : null}

      <Drawer open={sideOpen} title="目录树" width={360} onOpenChange={setSideOpen}><FileTree path={model.path} onSelect={(target) => { setSideOpen(false); void model.goPath(target) }} /></Drawer>
      <Drawer open={model.searchDlg} title="全盘搜索" width={820} onOpenChange={model.setSearchDlg}>
        <div className="flex flex-wrap items-end gap-2"><FormField label="关键字"><Input value={model.searchQ} onChange={model.setSearchQ} placeholder="文件名" /></FormField><label className="flex items-center gap-2 pb-2 text-sm"><input type="checkbox" checked={model.searchDirs} onChange={(event) => model.setSearchDirs(event.target.checked)} />包含目录</label><Button type="primary" loading={model.searchLoading} onClick={() => void model.runSearch()}>搜索</Button></div>
        {model.searchInfo ? <p className="text-xs text-muted">扫描 {model.searchInfo.scanned} 项 · {model.searchInfo.elapsed_ms}ms{model.searchInfo.truncated ? ' · 结果已截断' : ''}</p> : null}
        <DataTable columns={[{ key: 'name', header: '名称', cell: (row) => <span className="font-mono">{row.name}{row.is_dir ? '/' : ''}</span> }, { key: 'path', header: '路径', cell: (row) => <span className="font-mono text-xs text-muted">{row.path}</span> }, { key: 'actions', header: '操作', align: 'end', cell: (row) => <div className="flex justify-end gap-1"><Button size="sm" type="text" onClick={() => void model.locateResult(row)}>定位</Button>{!row.is_dir ? <Button size="sm" type="text" onClick={() => { model.setSearchDlg(false); void model.openTab(row.path) }}>编辑</Button> : null}</div> }]} rows={model.searchItems} rowKey={(row) => row.path} loading={model.searchLoading} emptyTitle={model.searchQ ? '没有匹配结果' : '输入关键字开始搜索'} ariaLabel="搜索结果" />
      </Drawer>

      <Dialog open={model.previewDlg} title={model.previewRow?.name || '预览'} width={860} showFooter={false} onOpenChange={model.setPreviewDlg}>
        {model.previewLoading ? <p className="text-sm text-muted">正在加载预览…</p> : model.previewError ? <Alert tone="danger">{model.previewError}</Alert> : model.previewUrl ? <img src={model.previewUrl} alt={model.previewRow?.name || ''} className="max-h-[65vh] w-full rounded-lg bg-white object-contain" /> : <pre className="max-h-[65vh] overflow-auto rounded-lg bg-surface-secondary p-3 font-mono text-xs text-foreground">{model.previewText}</pre>}
        {model.previewRow && !model.previewRow.link && model.previewRow.size <= MAX_EDIT_SIZE ? <div className="flex justify-end"><Button size="sm" onClick={model.editFromPreview}>在编辑器中打开</Button></div> : null}
      </Dialog>

      <Dialog open={model.propDlg} title={`属性与权限 · ${model.propRow?.name || ''}`} width={560} okText="保存" confirmLoading={model.propSaving} onOpenChange={model.setPropDlg} onOk={() => void model.saveMode()}>
        {model.propRow ? <Descriptions columns={1} items={[{ label: '路径', value: <span className="font-mono text-xs">{model.propRow.path}</span> }, { label: '类型', value: model.propRow.is_dir ? '目录' : model.propRow.link ? '链接' : '文件' }, { label: '大小', value: fmtBytes(model.propRow.size) }, { label: '修改时间', value: fmtTime(model.propRow.mtime) }, { label: '当前权限', value: <span className="font-mono">{model.propRow.mode}</span> }]} /> : null}
        <FormField label="八进制权限" error={model.propError}><Input value={model.propMode} onChange={model.setPropMode} className="font-mono" placeholder="644" /></FormField>
      </Dialog>
      <RecyclePanel open={binOpen} onOpenChange={setBinOpen} onChanged={() => void model.reload()} />

      {model.menu.open && model.menu.row ? <div className="fixed z-50 w-56 rounded-2xl bg-surface shadow-[var(--card-shadow)] p-1 shadow-xl" style={{ left: model.menu.x, top: model.menu.y }} onClick={(event) => event.stopPropagation()}>{menuGroups.map((group) => <div key={group.label} className="border-b border-separator py-1 last:border-0"><p className="px-2 py-1 text-[10px] uppercase text-muted">{group.label}</p>{group.items.map((item) => <button type="button" key={item.key} className={`block w-full rounded px-2 py-1.5 text-left text-sm hover:bg-surface-secondary ${item.key === 'del' ? 'text-danger' : 'text-foreground'}`} onClick={() => model.runMenu(item.key)}>{item.label}</button>)}</div>)}</div> : null}
      {dragging ? <div className="fixed inset-0 z-40 grid place-items-center bg-accent/10 pointer-events-none"><div className="rounded-xl border border-accent bg-surface px-6 py-4 text-sm font-semibold text-accent">释放以上传到 {model.path}</div></div> : null}
    </main>
  )
}
