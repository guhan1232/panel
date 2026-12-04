export interface EditorTab {
  path: string
  name: string
  /** LF 归一化后的内容（textarea 的 API 值天然是 LF） */
  content: string
  /** 最近一次保存/读取时的内容，用于判断是否已修改 */
  savedContent: string
  eol: 'LF' | 'CRLF'
  loading?: boolean
}

export interface DirEntry {
  name: string
  path: string
  is_dir?: boolean
}
