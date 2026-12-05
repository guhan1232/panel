export interface FileRow {
  name: string
  path: string
  size: number
  mtime: string
  mode: string
  is_dir: boolean
  link?: boolean
}

export const CHUNK_SIZE = 5 * 1024 * 1024
export const MAX_EDIT_SIZE = 2 * 1024 * 1024

export function isRootPath(path: string): boolean {
  return path === '/' || /^[A-Za-z]:[\\/]?$/.test(path)
}
export function pathCrumbs(path: string): Array<{ name: string; path: string }> {
  const output: Array<{ name: string; path: string }> = []
  const pattern = /[^\\/]+/g
  let match: RegExpExecArray | null
  while ((match = pattern.exec(path))) {
    let target = path.slice(0, match.index + match[0].length)
    if (/^[A-Za-z]:$/.test(target)) target += '\\'
    output.push({ name: match[0], path: target })
  }
  return output
}
export function parentPath(path: string): string {
  const trimmed = path.replace(/[\\/]+$/, '')
  const index = Math.max(trimmed.lastIndexOf('\\'), trimmed.lastIndexOf('/'))
  if (index <= 0) return /^[A-Za-z]:/.test(trimmed) ? trimmed : '/'
  let parent = trimmed.slice(0, index)
  if (/^[A-Za-z]:$/.test(parent)) parent += '/'
  return parent || '/'
}
export function joinPath(directory: string, name: string): string {
  const separator = directory.includes('\\') ? '\\' : '/'
  return directory.replace(/[\\/]+$/, '') + separator + name
}
export function baseName(path: string): string {
  return path.split(/[\\/]/).filter(Boolean).pop() || path
}
export function modeToOctal(mode: string): string {
  const value = String(mode || '').slice(-9)
  let output = ''
  for (let index = 0; index < 9; index += 3) {
    let digit = 0
    if (value[index] === 'r') digit += 4
    if (value[index + 1] === 'w') digit += 2
    if ('xst'.includes(value[index + 2])) digit += 1
    output += digit
  }
  return /^[0-7]{3}$/.test(output) ? output : ''
}
export function isArchive(name: string): boolean {
  const value = name.toLowerCase()
  return value.endsWith('.zip') || value.endsWith('.tar.gz') || value.endsWith('.tgz')
}
export function isImage(name: string): boolean {
  return /\.(png|jpe?g|gif|webp|bmp|ico|avif|svg)$/i.test(name)
}
export function sortFiles(rows: FileRow[], key: 'name' | 'size' | 'mtime', ascending: boolean, keyword = ''): FileRow[] {
  const filter = keyword.trim().toLowerCase()
  const list = filter ? rows.filter((row) => row.name.toLowerCase().includes(filter)) : rows.slice()
  const direction = ascending ? 1 : -1
  return list.sort((left, right) => {
    if (left.is_dir !== right.is_dir) return left.is_dir ? -1 : 1
    if (key === 'size') return (left.size - right.size) * direction
    if (key === 'mtime') return (new Date(left.mtime).getTime() - new Date(right.mtime).getTime()) * direction
    return left.name.localeCompare(right.name, undefined, { numeric: true }) * direction
  })
}
