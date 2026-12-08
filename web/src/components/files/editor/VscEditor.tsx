import { useEffect, useMemo, useRef, useState } from 'react'
import { FileCode2, X } from 'lucide-react'
import { Button } from '../../kit'
import type { DirEntry, EditorTab } from './types'
import { detectLang, langName } from './languages'
import { escapeHtml, locate, lineStarts, outlineOf, renderHtml, tokenize } from './tokenize'
import './editor.css'

export interface VscEditorProps {
  tabs: EditorTab[]
  activePath: string
  saving?: boolean
  entries?: DirEntry[]
  maximized?: boolean
  onChange: (path: string, content: string) => void
  onSave: (path: string) => void
  onSaveAll: () => void
  onClose: (path: string) => void
  onCloseAll: () => void
  onActivate: (path: string) => void
  onOpen: (path: string) => void
  onToggleMax: () => void
}

export function VscEditor({ tabs, activePath, saving, entries = [], maximized, onChange, onSave, onSaveAll, onClose, onCloseAll, onActivate, onOpen, onToggleMax }: VscEditorProps) {
  const active = tabs.find((tab) => tab.path === activePath)
  const [query, setQuery] = useState('')
  const [replacement, setReplacement] = useState('')
  const [cursor, setCursor] = useState({ line: 0, col: 0 })
  const [side, setSide] = useState<'files' | 'outline'>('files')
  const highlight = useRef<HTMLPreElement>(null)
  const gutter = useRef<HTMLPreElement>(null)
  const textarea = useRef<HTMLTextAreaElement>(null)
  const language = detectLang(active?.name || '')
  const html = useMemo(() => {
    if (!active) return ''
    if (active.content.length > 500000) return escapeHtml(active.content)
    return renderHtml(active.content, tokenize(active.content, language))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active?.content, active?.name, language])
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const outline = useMemo(() => active && active.content.length <= 500000 ? outlineOf(active.content, language) : [], [active?.content, language])
  const starts = useMemo(() => lineStarts(active?.content || ''), [active?.content])
  // WEB-07：行数复用行首索引推导（此前每次渲染全文 split；光标更新也触发未缓存工作）
  const lines = starts.length
  const lineH = 24 // leading-6
  // WEB-07：大文件行号按可视区渲染——仅记录滚动位置，行号 DOM 只画可视窗口
  const [gutterView, setGutterView] = useState({ top: 0, height: 480 })
  const gutterRaf = useRef(0)
  const syncGutter = () => {
    if (gutterRaf.current) return
    gutterRaf.current = window.requestAnimationFrame(() => {
      gutterRaf.current = 0
      if (!textarea.current) return
      setGutterView({ top: textarea.current.scrollTop, height: textarea.current.clientHeight || 480 })
    })
  }
  useEffect(() => () => { if (gutterRaf.current) window.cancelAnimationFrame(gutterRaf.current) }, [])
  const virtualGutter = lines > 2000
  const gutterFirst = virtualGutter ? Math.max(0, Math.floor(gutterView.top / lineH) - 20) : 0
  const gutterRows = virtualGutter
    ? Array.from({ length: Math.min(Math.ceil(gutterView.height / lineH) + 40, lines - gutterFirst) }, (_, index) => gutterFirst + index)
    : Array.from({ length: lines }, (_, index) => index)

  const syncScroll = () => {
    if (highlight.current && textarea.current) { highlight.current.scrollTop = textarea.current.scrollTop; highlight.current.scrollLeft = textarea.current.scrollLeft }
    if (gutter.current && textarea.current) gutter.current.scrollTop = textarea.current.scrollTop
  }
  const syncCursor = () => {
    if (!active || !textarea.current) return
    setCursor(locate(starts, textarea.current.selectionStart))
    syncGutter()
  }
  const gotoLine = (line: number) => {
    if (!textarea.current) return
    const offset = starts[line - 1] || 0
    textarea.current.focus()
    textarea.current.setSelectionRange(offset, offset)
    setCursor({ line: line - 1, col: 0 })
  }
  const replaceAll = () => {
    if (!active || !query) return
    onChange(active.path, active.content.split(query).join(replacement))
  }

  return <div className={`flex h-full min-h-[420px] w-full flex-col overflow-hidden rounded-2xl bg-surface shadow-[var(--card-shadow)] ${maximized ? 'fixed inset-2 z-50 h-auto shadow-2xl' : ''}`}>
    <div className="flex items-center gap-1 overflow-x-auto border-b border-separator bg-surface-secondary px-2 py-1.5">
      {tabs.map((tab) => <div key={tab.path} className={`flex shrink-0 items-center gap-1.5 rounded-t-md px-2.5 py-1.5 text-xs ${tab.path === activePath ? 'bg-surface text-foreground' : 'text-muted hover:bg-surface-tertiary'}`}>
        <button type="button" title={tab.path} onClick={() => onActivate(tab.path)}><FileCode2 className="mr-1 inline size-3.5" />{tab.name}</button>
        {tab.content !== tab.savedContent ? <span className="size-1.5 rounded-full bg-accent" title="有未保存的修改" /> : null}
        <button type="button" aria-label={`关闭 ${tab.name}`} onClick={() => onClose(tab.path)}><X className="size-3" /></button>
      </div>)}
      <div className="ml-auto flex shrink-0 items-center gap-1"><Button size="sm" type="primary" loading={saving} disabled={!active || active.loading} onClick={() => active && onSave(active.path)}>保存</Button><Button size="sm" onClick={onSaveAll}>全部保存</Button><Button size="sm" onClick={onToggleMax}>{maximized ? '还原' : '放大'}</Button><Button size="sm" onClick={onCloseAll}>退出</Button></div>
    </div>
    <div className="flex min-h-0 flex-1">
      <div className="hidden w-44 shrink-0 flex-col border-r border-separator bg-surface-secondary p-2 md:flex">
        <div className="mb-2 flex gap-1 text-xs"><button type="button" className={side === 'files' ? 'font-semibold text-accent' : 'text-muted'} onClick={() => setSide('files')}>资源管理器</button><button type="button" className={side === 'outline' ? 'font-semibold text-accent' : 'text-muted'} onClick={() => setSide('outline')}>大纲</button></div>
        <div className="min-h-0 flex-1 overflow-auto">
          {side === 'files' ? <><p className="px-1 py-1 text-[10px] uppercase text-muted">打开的编辑器</p>{tabs.map((tab) => <button type="button" key={tab.path} title={tab.path} onClick={() => onActivate(tab.path)} className={`block w-full truncate rounded px-1.5 py-1 text-left text-xs ${tab.path === activePath ? 'bg-accent-soft text-accent' : 'text-muted hover:bg-surface-tertiary'}`}>{tab.name}</button>)}<p className="px-1 py-1 text-[10px] uppercase text-muted">当前目录</p>{entries.map((entry) => <button type="button" key={entry.path} title={entry.path} onClick={() => onOpen(entry.path)} className="block w-full truncate rounded px-1.5 py-1 text-left text-xs text-muted hover:bg-surface-tertiary">{entry.name}{entry.is_dir ? '/' : ''}</button>)}</> : <>{outline.map((item) => <button type="button" key={`${item.line}-${item.label}`} title={`第 ${item.line + 1} 行`} onClick={() => gotoLine(item.line + 1)} className="block w-full truncate rounded px-1.5 py-1 text-left text-xs text-muted hover:bg-surface-tertiary" style={{ paddingLeft: 6 + item.depth * 10 }}>{item.label}</button>)}{!outline.length ? <p className="p-2 text-xs text-muted">未识别到符号</p> : null}</>}
        </div>
      </div>
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex flex-wrap items-center gap-1 border-b border-separator px-2 py-1 text-xs text-muted"><span className="truncate">{active?.path}</span><input aria-label="查找" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="查找" className="ml-auto w-32 rounded border border-separator bg-surface px-1.5 py-1" /><input aria-label="替换为" value={replacement} onChange={(event) => setReplacement(event.target.value)} placeholder="替换为" className="w-32 rounded border border-separator bg-surface px-1.5 py-1" /><Button size="sm" onClick={replaceAll}>全部替换</Button></div>
        {active ? <div className="relative min-h-0 flex-1 overflow-hidden bg-[var(--ui-code-bg)]">
          <pre ref={gutter} aria-hidden="true" className="pointer-events-none absolute bottom-0 left-0 top-0 w-12 overflow-hidden border-r border-separator bg-surface-secondary py-2 text-right font-mono text-xs leading-6 text-muted">
            {/* WEB-07：大文件仅渲染可视区行号（绝对定位行号 + 高度占位撑起滚动一致性） */}
            {virtualGutter ? <div aria-hidden style={{ height: lines * lineH }} /> : null}
            {gutterRows.map((ln) => virtualGutter
              ? <div key={ln} style={{ position: 'absolute', top: ln * lineH, right: 8 }}>{ln + 1}</div>
              : <div key={ln} className="pr-2">{ln + 1}</div>)}
          </pre>
          <div className="absolute bottom-0 left-12 right-0 top-0">
            <pre ref={highlight} aria-hidden="true" className="pointer-events-none absolute inset-0 overflow-hidden whitespace-pre p-2 font-mono text-[13px] leading-6 text-foreground" dangerouslySetInnerHTML={{ __html: html + '\n' }} />
            <textarea ref={textarea} aria-label={`编辑 ${active.name}`} value={active.content} disabled={active.loading} wrap="off" spellCheck={false} className="absolute inset-0 h-full w-full resize-none overflow-auto whitespace-pre bg-transparent p-2 font-mono text-[13px] leading-6 text-transparent caret-foreground outline-none" onChange={(event) => { onChange(active.path, event.target.value); syncCursor() }} onScroll={() => { syncScroll(); syncGutter() }} onSelect={syncCursor} onClick={syncCursor} onKeyUp={syncCursor} onKeyDown={(event) => { if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') { event.preventDefault(); if (event.shiftKey) onSaveAll(); else onSave(active.path) } }} />
            {active.loading ? <div className="absolute inset-0 grid place-items-center bg-surface/80 text-sm text-muted">正在读取文件…</div> : null}
          </div>
        </div> : <div className="flex flex-1 items-start px-4 pt-4"><p className="text-sm text-muted">从文件列表打开文件开始编辑</p></div>}
        <div className="flex flex-wrap items-center gap-3 border-t border-separator px-3 py-1 text-[11px] text-muted"><span>行 {cursor.line + 1}，列 {cursor.col + 1}</span><span className="ml-auto">{active?.eol || 'LF'}</span><span>UTF-8</span><span className="font-medium text-foreground">{active ? langName(active.name) : ''}</span></div>
      </div>
    </div>
  </div>
}
