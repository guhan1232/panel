import { readdir, readFile } from 'node:fs/promises'
import { dirname, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'

const webRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const srcRoot = resolve(webRoot, 'src')
const roots = ['app', 'pages', 'components/kit', 'feedback'].map((path) => resolve(srcRoot, path))
const prohibitedDirectories = ['ui', 'views', 'stores'].map((path) => resolve(srcRoot, path))
const prohibitedPackages = /^(?:vue|vue-router|pinia)(?:\/|$)/
const prohibitedSourcePaths = /^(?:@\/)?src\/(?:ui|views|stores)(?:\/|$)/
const importPattern = /(?:\b(?:import|export)\s+(?:[^'";]*?\s+from\s+)?|\bimport\s*\(\s*|\brequire\s*\(\s*)['"]([^'"]+)['"]/g
const errors = []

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

function isProhibitedImport(specifier, file) {
  if (prohibitedPackages.test(specifier) || prohibitedSourcePaths.test(specifier)) return true
  if (!specifier.startsWith('.')) return false
  const target = resolve(dirname(file), specifier)
  return prohibitedDirectories.some((directory) => target === directory || target.startsWith(`${directory}${sep}`))
}

function lineAt(content, index) {
  return content.slice(0, index).split('\n').length
}

for (const root of roots) {
  for (const file of await collectFiles(root)) {
    const content = await readFile(file, 'utf8')
    for (const match of content.matchAll(importPattern)) {
      if (isProhibitedImport(match[1], file)) {
        errors.push(`${relative(webRoot, file).split(sep).join('/')}:${lineAt(content, match.index)} prohibited import "${match[1]}"`)
      }
    }
    const withoutComments = content
      .replace(/\/\*[\s\S]*?\*\//g, '')
      .replace(/^\s*\/\/.*$/gm, '')
    // `--ui-*` are the sanctioned token aliases (styles/theme.css) and `ui-monospace` is the
    // CSS generic font-family keyword, neither is an old Kit class.
    for (const match of withoutComments.matchAll(/(?<![-\w])ui-(?!monospace\b)[a-z0-9-]+\b/g)) {
      errors.push(`${relative(webRoot, file).split(sep).join('/')}:${lineAt(withoutComments, match.index)} prohibited class "${match[0]}"`)
    }
  }
}

if (errors.length) {
  console.error(`[react-boundary] ${errors.length} violation(s):`)
  for (const error of errors) console.error(`  ${error}`)
  process.exitCode = 1
} else {
  console.log('[react-boundary] ok')
}
