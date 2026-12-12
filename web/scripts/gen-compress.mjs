// 构建期预压缩（NET-OPT P1-5/E1/E2）：vite build 之后为 dist 内可压缩文本资源
// 生成 .gz/.br 同名兄弟文件，运行时 ServeStatic 按客户端 Accept-Encoding 直接发送，
// 不再逐请求压缩。仅新增文件、不改写原文件；woff2/png 等已压缩格式跳过。
import { readdirSync, readFileSync, writeFileSync, statSync } from 'node:fs'
import { dirname, extname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { brotliCompressSync, constants, gzipSync } from 'node:zlib'

const dist = resolve(dirname(fileURLToPath(import.meta.url)), '..', 'dist')
const EXTENSIONS = new Set(['.js', '.css', '.html', '.svg', '.json', '.txt'])
const MIN_BYTES = 1024

let count = 0
let saved = 0

function walk(dir) {
  for (const name of readdirSync(dir)) {
    const full = join(dir, name)
    const st = statSync(full)
    if (st.isDirectory()) {
      walk(full)
      continue
    }
    if (!EXTENSIONS.has(extname(name)) || st.size < MIN_BYTES) continue
    const data = readFileSync(full)
    const gz = gzipSync(data, { level: 9 })
    const br = brotliCompressSync(data, { params: { [constants.BROTLI_PARAM_QUALITY]: 9 } })
    if (gz.length < st.size) writeFileSync(full + '.gz', gz)
    if (br.length < st.size) writeFileSync(full + '.br', br)
    count++
    saved += st.size - Math.min(gz.length, br.length, st.size)
  }
}

walk(dist)
console.log(`[gen-compress] ${count} 个文件已生成 .gz/.br，最大可省 ${(saved / 1024).toFixed(0)} KB`)
