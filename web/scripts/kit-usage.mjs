import { readdir, readFile } from 'node:fs/promises'
import { dirname, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const webRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const kitRoot = resolve(webRoot, 'src/components/kit')
const scanRoots = ['src/app', 'src/pages', 'src/components', 'src/feedback'].map((path) => resolve(webRoot, path))
const json = process.argv.includes('--json')

async function collectFiles(directory) {
  let entries
  try {
    entries = await readdir(directory, { withFileTypes: true })
  } catch (error) {
    if (error?.code === 'ENOENT') return []
    throw error
  }
  const files = []
  for (const entry of entries) {
    const path = resolve(directory, entry.name)
    if (entry.isDirectory()) files.push(...await collectFiles(path))
    else if (/\.(?:ts|tsx|js|jsx)$/.test(entry.name)) files.push(path)
  }
  return files
}

// 组件名 = kit/*.tsx 中导出的 PascalCase 函数 / 常量；小写的辅助函数与 interface（类型）不计。
const componentNames = new Set()
for (const file of await collectFiles(kitRoot)) {
  if (!file.endsWith('.tsx')) continue
  const source = await readFile(file, 'utf8')
  for (const match of source.matchAll(/export\s+(?:function|const)\s+([A-Z][A-Za-z0-9]*)/g)) componentNames.add(match[1])
}

// kit 自身的实现不计入引用；components 下 kit 以外的封装（files / certs / AppBindDialog）照常扫描。
const toSourcePath = (path) => relative(webRoot, path).replace(/\\/g, '/')
const files = (await Promise.all(scanRoots.map(collectFiles))).flat()
  .filter((path) => !toSourcePath(path).startsWith('src/components/kit/'))

// 只统计从 kit 导入后的用法：同名标识符若来自其他库（如 react-aria 的 Dialog），不计。
const importPattern = /import\s+(type\s+)?([\s\S]*?)\s+from\s+['"]([^'"]+)['"]/g
const kitSpecifier = /(?:^|\/)kit(?:\/[A-Za-z0-9]+)?$/
const counts = Object.fromEntries([...componentNames].sort().map((name) => [name, 0]))
for (const file of files) {
  const source = await readFile(file, 'utf8')
  for (const [, typeOnly, clause, specifier] of source.matchAll(importPattern)) {
    if (typeOnly || !kitSpecifier.test(specifier)) continue
    const named = clause.match(/\{([^}]*)\}/)?.[1] ?? ''
    for (const item of named.split(',')) {
      const local = item.replace(/^\s*type\s+/, '').trim().split(/\s+as\s+/).pop().trim()
      if (!componentNames.has(local)) continue
      counts[local] += source.match(new RegExp(`\\b${local}\\b`, 'g'))?.length ?? 0
    }
  }
}

const rows = Object.entries(counts)
  .map(([name, count]) => ({ name, count }))
  .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name))

if (json) {
  console.log(JSON.stringify(rows, null, 2))
} else {
  console.log('Kit component usage:')
  for (const row of rows) console.log(`${String(row.count).padStart(4)}  ${row.name}`)
  console.log(`\n${rows.filter((row) => row.count === 0).length} component(s) with zero references`)
}
