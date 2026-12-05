import { readdir, readFile } from 'node:fs/promises'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const webRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const uiRoot = resolve(webRoot, 'src/ui')
const scanRoots = ['src/views', 'src/components', 'src/layouts'].map((path) => resolve(webRoot, path))
const appFile = resolve(webRoot, 'src/App.vue')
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
    else if (/\.(?:vue|ts|tsx|js|jsx)$/.test(entry.name)) files.push(path)
  }
  return files
}

const componentNames = new Set()
for (const group of ['controls', 'data', 'display', 'overlays']) {
  const indexPath = resolve(uiRoot, group, 'index.ts')
  let source
  try {
    source = await readFile(indexPath, 'utf8')
  } catch (error) {
    if (error?.code === 'ENOENT') continue
    throw error
  }
  for (const match of source.matchAll(/default\s+as\s+(Ui[A-Za-z0-9]+)/g)) componentNames.add(match[1])
}

const files = [...(await Promise.all(scanRoots.map(collectFiles))).flat(), appFile].filter(Boolean)
const counts = Object.fromEntries([...componentNames].sort().map((name) => [name, 0]))
for (const file of files) {
  let source
  try {
    source = await readFile(file, 'utf8')
  } catch (error) {
    if (error?.code === 'ENOENT') continue
    throw error
  }
  for (const name of componentNames) {
    counts[name] += source.match(new RegExp(`\\b${name}\\b`, 'g'))?.length ?? 0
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
