import { File, FileCode2, FileSpreadsheet, FileText, Folder, Image, Link2, Archive } from 'lucide-react'

export function FileIcon({ name, isDir = false, link = false, size = 'md' }: { name: string; isDir?: boolean; link?: boolean; size?: 'sm' | 'md' | 'lg' }) {
  const className = size === 'sm' ? 'size-3.5' : size === 'lg' ? 'size-7' : 'size-4'
  if (link) return <Link2 className={`${className} shrink-0 text-muted`} />
  if (isDir) return <Folder className={`${className} shrink-0 text-warning`} />
  const extension = name.toLowerCase().split('.').pop() || ''
  if (/^(png|jpe?g|gif|webp|bmp|ico|avif|svg)$/.test(extension)) return <Image className={`${className} shrink-0 text-muted`} />
  if (/^(zip|tar|gz|tgz|bz2|xz|7z|rar|zst|jar|war)$/.test(extension)) return <Archive className={`${className} shrink-0 text-muted`} />
  if (/^(xls|xlsx|csv)$/.test(extension)) return <FileSpreadsheet className={`${className} shrink-0 text-muted`} />
  if (/^(js|ts|tsx|jsx|vue|go|py|java|c|h|cpp|cs|rs|php|sh|json|ya?ml|toml|xml|html|css|scss|conf)$/.test(extension)) return <FileCode2 className={`${className} shrink-0 text-muted`} />
  if (/^(txt|log|md|ini|properties|env|pdf|docx?|pptx?)$/.test(extension)) return <FileText className={`${className} shrink-0 text-muted`} />
  return <File className={`${className} shrink-0 text-muted`} />
}
