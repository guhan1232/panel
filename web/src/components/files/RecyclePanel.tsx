import { useEffect, useState } from 'react'
import { History, RefreshCw, Trash2 } from 'lucide-react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'
import { fmtBytes, fmtTime } from '../../utils'
import { Button, DataTable, Dialog, type DataTableColumn } from '../kit'
import { FileIcon } from './FileIcon'

export interface RecycleItem { id: string; name: string; path?: string; is_dir: boolean; size: number; deleted_at?: string; restorable?: boolean }

export function RecyclePanel({ open, onOpenChange, onChanged }: { open: boolean; onOpenChange: (open: boolean) => void; onChanged: () => void }) {
  const [items, setItems] = useState<RecycleItem[]>([])
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState('')
  const load = async () => {
    setLoading(true)
    try { const result = await api.get('/files/recycle') as { items?: RecycleItem[] }; setItems(Array.isArray(result?.items) ? result.items : []) } finally { setLoading(false) }
  }
  useEffect(() => { if (open) { const timer = window.setTimeout(() => void load(), 0); return () => window.clearTimeout(timer) } }, [open])
  const restore = async (item: RecycleItem) => {
    setBusy(item.id)
    try {
      const result = await api.post('/files/restore', { ids: [item.id] }) as { failed?: Array<{ error?: string }> }
      const failed = Array.isArray(result?.failed) ? result.failed : []
      if (failed.length) toast.warning(failed[0].error || '还原失败'); else toast.success('已还原 ' + item.name)
      await load()
      onChanged()
    } finally { setBusy('') }
  }
  const purge = async (item: RecycleItem) => {
    try { await confirmBox({ title: '彻底删除', content: `彻底删除「${item.name}」？此操作不可恢复。`, okText: '彻底删除', cancelText: '取消', danger: true }) } catch { return }
    setBusy(item.id)
    try { await api.post('/files/recycle-clear', { ids: [item.id] }); toast.success('已彻底删除'); await load() } finally { setBusy('') }
  }
  const clearAll = async () => {
    try { await confirmBox({ title: '清空回收站', content: `清空回收站中的 ${items.length} 项？此操作不可恢复。`, okText: '清空', cancelText: '取消', danger: true }) } catch { return }
    setLoading(true)
    try { await api.post('/files/recycle-clear', { all: true }); toast.success('回收站已清空'); await load() } finally { setLoading(false) }
  }
  const columns: DataTableColumn<RecycleItem>[] = [
    { key: 'name', header: '名称', width: 200, cell: (item) => <div className="flex min-w-0 items-center gap-2"><FileIcon name={item.name} isDir={item.is_dir} size="sm" /><span className="truncate" title={item.name}>{item.name}</span></div> },
    { key: 'path', header: '原路径', width: 240, cell: (item) => <span className="block truncate font-mono text-xs text-muted" title={item.path}>{item.path || '未知原路径（早期删除的条目）'}</span> },
    { key: 'deleted', header: '删除时间', width: 160, align: 'end', cell: (item) => <span className="font-mono">{fmtTime(item.deleted_at)}</span> },
    { key: 'size', header: '大小', width: 100, align: 'end', cell: (item) => <span className="font-mono">{item.is_dir ? '-' : fmtBytes(item.size)}</span> },
    { key: 'actions', header: '操作', width: 190, align: 'end', cell: (item) => <div className="flex justify-end gap-1"><Button size="sm" icon={History} disabled={!item.restorable} loading={busy === item.id} title={item.restorable ? '还原到原路径' : '缺少还原信息，无法还原'} onClick={() => void restore(item)}>还原</Button><Button size="sm" type="danger-ghost" icon={Trash2} disabled={busy === item.id} onClick={() => void purge(item)}>彻底删除</Button></div> }
  ]
  return <Dialog open={open} title="回收站" width={900} showFooter={false} onOpenChange={onOpenChange}>
    <div className="flex flex-wrap items-center justify-between gap-3"><span className="text-xs text-muted">共 {items.length} 项 · 还原后回到删除前的原路径</span><div className="flex gap-2"><Button size="sm" icon={RefreshCw} disabled={loading} onClick={() => void load()}>刷新</Button><Button size="sm" type="danger-ghost" icon={Trash2} disabled={!items.length || loading} onClick={() => void clearAll()}>清空回收站</Button></div></div>
    <DataTable columns={columns} rows={items} rowKey={(item) => item.id} loading={loading} emptyTitle="回收站是空的" emptyDescription="在文件列表中删除的文件会先移到这里，可随时还原。" ariaLabel="回收站" />
  </Dialog>
}
