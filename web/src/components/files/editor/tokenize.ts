// 自研分词器：整篇扫描（天然支持跨行注释/字符串）→ token 列表 → 高亮 HTML。
import type { LangSpec, StringSpec, TokKind } from './languages'

export interface Token { from: number; to: number; kind: TokKind }
export interface Mark { from: number; to: number; cls: string }
export interface OutlineItem { line: number; label: string; depth: number; kind: 'fn' | 'type' | 'key' | 'heading' }

const IDENT = /[A-Za-z_$][A-Za-z0-9_$]*/y
const NUMBER = /(?:0[xX][0-9a-fA-F_]+|0[bB][01_]+|0[oO][0-7_]+|\d[\d_]*(?:\.[\d_]*)?|\.\d[\d_]*)(?:[eE][+-]?\d+)?/y
const NUMBER_UNIT = /(?:0[xX][0-9a-fA-F_]+|0[bB][01_]+|0[oO][0-7_]+|\d[\d_]*(?:\.[\d_]*)?|\.\d[\d_]*)(?:[eE][+-]?\d+)?[A-Za-z%]*/y

function setOf(list: string[] | undefined, lower: boolean): Set<string> {
  const s = new Set<string>()
  for (const w of list ?? []) s.add(lower ? w.toLowerCase() : w)
  return s
}

function isWs(c: string): boolean {
  return c === ' ' || c === '\t' || c === '\n' || c === '\r'
}

/* ---------------- 通用扫描器 ---------------- */

function scanGeneric(text: string, s: LangSpec, out: Token[]): void {
  const n = text.length
  const idRe = s.identExtra ? new RegExp(`[A-Za-z_$][A-Za-z0-9_$${s.identExtra}]*`, 'y') : IDENT
  const numRe = s.numberUnits ? NUMBER_UNIT : NUMBER
  const kw = setOf(s.keywords, !!s.caseInsensitive)
  const bi = setOf(s.builtins, !!s.caseInsensitive)
  const ty = setOf(s.types, !!s.caseInsensitive)
  const co = setOf(s.constants, !!s.caseInsensitive)
  const lineC = s.lineComments ?? []
  const blockC = s.blockComments ?? []
  const strings = s.strings ?? []
  const vars = s.varPrefixes ?? []
  let i = 0
  let prevSig = ''
  let depth = 0

  while (i < n) {
    const ch = text[i]
    if (isWs(ch)) { i++; continue }

    let hit = false
    for (const lc of lineC) {
      if (ch === lc[0] && text.startsWith(lc, i)) {
        let end = text.indexOf('\n', i)
        if (end < 0) end = n
        out.push({ from: i, to: end, kind: 'comment' })
        i = end; hit = true
        break
      }
    }
    if (hit) continue

    for (const [open, close] of blockC) {
      if (ch === open[0] && text.startsWith(open, i)) {
        let end = text.indexOf(close, i + open.length)
        end = end < 0 ? n : end + close.length
        out.push({ from: i, to: end, kind: 'comment' })
        i = end; hit = true
        break
      }
    }
    if (hit) continue

    if (s.preprocessor && ch === s.preprocessor) {
      let end = text.indexOf('\n', i)
      if (end < 0) end = n
      out.push({ from: i, to: end, kind: 'meta' })
      i = end
      continue
    }

    if (s.decorator && ch === s.decorator) {
      idRe.lastIndex = i + 1
      const m = idRe.exec(text)
      if (m && m[0].length) {
        out.push({ from: i, to: i + 1 + m[0].length, kind: 'meta' })
        i += 1 + m[0].length
        continue
      }
    }

    if (vars.includes(ch)) {
      if (text[i + 1] === '{') {
        const e = text.indexOf('}', i)
        const to = e < 0 ? n : e + 1
        out.push({ from: i, to, kind: 'variable' })
        i = to
        continue
      }
      idRe.lastIndex = i + 1
      const m = idRe.exec(text)
      if (m && m[0].length) {
        out.push({ from: i, to: i + 1 + m[0].length, kind: 'variable' })
        i += 1 + m[0].length
        continue
      }
      if (/[0-9]/.test(text[i + 1] ?? '')) {
        out.push({ from: i, to: i + 2, kind: 'variable' })
        i += 2
        continue
      }
    }

    for (const sp of strings) {
      const open = sp.triple ? sp.q.repeat(3) : sp.q
      if (ch !== open[0] || !text.startsWith(open, i)) continue
      let j = i + open.length
      while (j < n) {
        if (sp.escape !== false && text[j] === '\\') { j += 2; continue }
        if (text.startsWith(open, j)) { j += open.length; break }
        if (!sp.triple && !sp.multiline && text[j] === '\n') break
        j++
      }
      if (j > n) j = n
      let kind: TokKind = 'string'
      if (s.jsonKeys) {
        let k = j
        while (k < n && (text[k] === ' ' || text[k] === '\t')) k++
        if (text[k] === ':') kind = 'property'
      }
      out.push({ from: i, to: j, kind })
      i = j; hit = true
      break
    }
    if (hit) continue

    if (s.cssLike && ch === '#') {
      const m = /^#[0-9a-fA-F]{3,8}\b/.exec(text.slice(i, i + 12))
      if (m) {
        out.push({ from: i, to: i + m[0].length, kind: 'constant' })
        i += m[0].length
        continue
      }
    }

    if ((ch >= '0' && ch <= '9') || (ch === '.' && (text[i + 1] ?? '') >= '0' && (text[i + 1] ?? '') <= '9')) {
      numRe.lastIndex = i
      const m = numRe.exec(text)
      if (m && m[0].length) {
        out.push({ from: i, to: i + m[0].length, kind: 'number' })
        i += m[0].length
        continue
      }
    }

    idRe.lastIndex = i
    const m = idRe.exec(text)
    if (m && m[0].length) {
      const word = m[0]
      const to = i + word.length
      const key = s.caseInsensitive ? word.toLowerCase() : word
      let kind: TokKind | null = null
      if (kw.has(key)) kind = 'keyword'
      else if (co.has(key)) kind = 'constant'
      else if (ty.has(key)) kind = 'type'
      else if (bi.has(key)) kind = 'builtin'
      else {
        let j = to
        while (j < n && (text[j] === ' ' || text[j] === '\t')) j++
        if (text[j] === '(') kind = 'function'
        else if (prevSig === '.') kind = 'property'
        else if (s.cssLike) {
          if (prevSig === '.' || prevSig === '#') kind = 'tag'
          else if (depth > 0 && text[j] === ':') kind = 'property'
        }
      }
      if (kind) out.push({ from: i, to, kind })
      prevSig = word[word.length - 1]
      i = to
      continue
    }

    if (s.cssLike) {
      if (ch === '{') depth++
      else if (ch === '}') depth = Math.max(0, depth - 1)
    }
    prevSig = ch
    i++
  }
}

/* ---------------- HTML / XML / Vue ---------------- */

function scanHtml(text: string, s: LangSpec, out: Token[]): void {
  const n = text.length
  let i = 0
  const nameRe = /[A-Za-z][\w:.-]*/y
  const attrRe = /[^\s=>/"']+/y
  while (i < n) {
    if (text.startsWith('<!--', i)) {
      const e = text.indexOf('-->', i + 4)
      const to = e < 0 ? n : e + 3
      out.push({ from: i, to, kind: 'comment' })
      i = to
      continue
    }
    if (text.startsWith('<!', i) || text.startsWith('<?', i)) {
      const e = text.indexOf('>', i)
      const to = e < 0 ? n : e + 1
      out.push({ from: i, to, kind: 'meta' })
      i = to
      continue
    }
    if (text[i] === '<' && /[A-Za-z/]/.test(text[i + 1] ?? '')) {
      const start = i
      i++
      if (text[i] === '/') { out.push({ from: start, to: i + 1, kind: 'punctuation' }); i++ }
      nameRe.lastIndex = i
      const nm = nameRe.exec(text)
      let tagName = ''
      if (nm && nm[0].length) {
        tagName = nm[0]
        out.push({ from: i, to: i + tagName.length, kind: 'tag' })
        i += tagName.length
      }
      while (i < n && text[i] !== '>') {
        const c = text[i]
        if (c === '"' || c === "'") {
          let j = i + 1
          while (j < n && text[j] !== c) j++
          j = Math.min(j + 1, n)
          out.push({ from: i, to: j, kind: 'string' })
          i = j
          continue
        }
        if (isWs(c)) { i++; continue }
        if (c === '=') { out.push({ from: i, to: i + 1, kind: 'punctuation' }); i++; continue }
        attrRe.lastIndex = i
        const am = attrRe.exec(text)
        if (am && am[0].length) {
          out.push({ from: i, to: i + am[0].length, kind: 'attr' })
          i += am[0].length
          continue
        }
        i++
      }
      if (text[i] === '>') { out.push({ from: i, to: i + 1, kind: 'punctuation' }); i++ }
      const lower = tagName.toLowerCase()
      if (lower === 'script' || lower === 'style') {
        const spec = lower === 'script' ? s.sub?.script : s.sub?.style
        const close = new RegExp(`</${lower}\\s*>`, 'i').exec(text.slice(i))
        const end = close ? i + close.index : n
        if (spec && end > i) {
          const inner = text.slice(i, end)
          if (inner.trim()) {
            const sub: Token[] = []
            scanGeneric(inner, spec, sub)
            for (const t of sub) out.push({ from: i + t.from, to: i + t.to, kind: t.kind })
          }
        }
        i = end
      }
      continue
    }
    i++
  }
}

/* ---------------- Markdown ---------------- */

function inlineMarkdown(line: string, base: number, out: Token[]): void {
  const n = line.length
  let i = 0
  while (i < n) {
    const c = line[i]
    if (c === '`') {
      const ticks = /^`+/.exec(line.slice(i))![0]
      const end = line.indexOf(ticks, i + ticks.length)
      if (end > 0) {
        out.push({ from: base + i, to: base + end + ticks.length, kind: 'string' })
        i = end + ticks.length
        continue
      }
      i += ticks.length
      continue
    }
    if (c === '*' || c === '_') {
      const strong = line[i + 1] === c
      const marker = strong ? c + c : c
      const close = line.indexOf(marker, i + marker.length)
      if (close > i) {
        out.push({ from: base + i, to: base + close + marker.length, kind: strong ? 'strong' : 'emphasis' })
        i = close + marker.length
        continue
      }
      i += marker.length
      continue
    }
    if (c === '~' && line[i + 1] === '~') {
      const close = line.indexOf('~~', i + 2)
      if (close > 0) {
        out.push({ from: base + i, to: base + close + 2, kind: 'deleted' })
        i = close + 2
        continue
      }
      i += 2
      continue
    }
    if (c === '[' || (c === '!' && line[i + 1] === '[')) {
      const open = line.indexOf('[', i)
      const close = line.indexOf(']', open)
      if (close > 0 && line[close + 1] === '(') {
        const paren = line.indexOf(')', close + 2)
        if (paren > 0) {
          out.push({ from: base + open, to: base + close + 1, kind: 'link' })
          out.push({ from: base + close + 1, to: base + paren + 1, kind: 'meta' })
          i = paren + 1
          continue
        }
      }
      i = (open > 0 ? open : i) + 1
      continue
    }
    i++
  }
}

function scanMarkdown(text: string, out: Token[]): void {
  const n = text.length
  let pos = 0
  let inFence = false
  while (pos < n) {
    let eol = text.indexOf('\n', pos)
    if (eol < 0) eol = n
    const line = text.slice(pos, eol)
    if (/^\s*(?:```|~~~)/.test(line)) {
      out.push({ from: pos, to: eol, kind: 'meta' })
      inFence = !inFence
    } else if (inFence) {
      out.push({ from: pos, to: eol, kind: 'string' })
    } else if (/^\s{0,3}#{1,6}\s/.test(line)) {
      out.push({ from: pos, to: eol, kind: 'heading' })
    } else if (/^\s*>/.test(line)) {
      out.push({ from: pos, to: eol, kind: 'comment' })
    } else if (/^\s*(?:[-*_]\s*){3,}$/.test(line)) {
      out.push({ from: pos, to: eol, kind: 'meta' })
    } else {
      const lm = /^(\s*)([-*+]|\d+[.)])(\s+)/.exec(line)
      if (lm) out.push({ from: pos + lm[1].length, to: pos + lm[1].length + lm[2].length, kind: 'punctuation' })
      inlineMarkdown(line, pos, out)
    }
    pos = eol + 1
  }
}

/* ---------------- YAML ---------------- */

function scanYaml(text: string, out: Token[]): void {
  const n = text.length
  let pos = 0
  while (pos < n) {
    let eol = text.indexOf('\n', pos)
    if (eol < 0) eol = n
    const line = text.slice(pos, eol)
    let i = /^\s*/.exec(line)![0].length
    if (/^(?:---|\.\.\.)\s*$/.test(line)) {
      out.push({ from: pos, to: eol, kind: 'meta' })
      pos = eol + 1
      continue
    }
    if (line[i] === '-' && (line[i + 1] === ' ' || i + 1 >= line.length)) {
      out.push({ from: pos + i, to: pos + i + 1, kind: 'punctuation' })
      i++
      while (line[i] === ' ') i++
    }
    const km = /^([^:#]+?)\s*:(?=\s|$)/.exec(line.slice(i))
    if (km && !/^\s/.test(km[1])) {
      const kfrom = pos + i
      out.push({ from: kfrom, to: kfrom + km[1].length, kind: 'property' })
      const colon = kfrom + km[0].length - 1
      out.push({ from: colon, to: colon + 1, kind: 'punctuation' })
      i += km[0].length
    }
    while (i < line.length) {
      const c = line[i]
      if (c === '#') { out.push({ from: pos + i, to: eol, kind: 'comment' }); break }
      if (c === '"' || c === "'") {
        let j = i + 1
        while (j < line.length && line[j] !== c) { if (line[j] === '\\') j++; j++ }
        j = Math.min(j + 1, line.length)
        out.push({ from: pos + i, to: pos + j, kind: 'string' })
        i = j
        continue
      }
      if (c === '&' || c === '*' || c === '|' || c === '>') {
        const m = /^[&*|>][\w-]*/.exec(line.slice(i))
        if (m) { out.push({ from: pos + i, to: pos + i + m[0].length, kind: 'meta' }); i += m[0].length; continue }
      }
      const nm = /^-?\d[\d_]*(?:\.\d+)?(?:[eE][+-]?\d+)?/.exec(line.slice(i))
      if (nm) { out.push({ from: pos + i, to: pos + i + nm[0].length, kind: 'number' }); i += nm[0].length; continue }
      const im = /[A-Za-z_][\w.-]*/.exec(line.slice(i))
      if (im && im.index === 0) {
        if (/^(?:true|false|null|yes|no|on|off|~)$/i.test(im[0])) {
          out.push({ from: pos + i, to: pos + i + im[0].length, kind: 'constant' })
        }
        i += im[0].length
        continue
      }
      i++
    }
    pos = eol + 1
  }
}

/* ---------------- INI / TOML / Properties ---------------- */

function scanIni(text: string, out: Token[]): void {
  const n = text.length
  let pos = 0
  while (pos < n) {
    let eol = text.indexOf('\n', pos)
    if (eol < 0) eol = n
    const line = text.slice(pos, eol)
    const lead = line.length - line.trimStart().length
    const trimmed = line.slice(lead)
    if (!trimmed) { pos = eol + 1; continue }
    if (trimmed[0] === ';' || trimmed[0] === '#') {
      out.push({ from: pos + lead, to: eol, kind: 'comment' })
      pos = eol + 1
      continue
    }
    if (trimmed[0] === '[') {
      out.push({ from: pos + lead, to: eol, kind: 'type' })
      pos = eol + 1
      continue
    }
    const sep = trimmed.search(/[=:]/)
    if (sep > 0) {
      const key = trimmed.slice(0, sep).trimEnd()
      out.push({ from: pos + lead, to: pos + lead + key.length, kind: 'property' })
      out.push({ from: pos + lead + sep, to: pos + lead + sep + 1, kind: 'punctuation' })
      let i = sep + 1
      while (i < trimmed.length && isWs(trimmed[i])) i++
      const vfrom = pos + lead + i
      const v = trimmed.slice(i)
      if (v[0] === '"' || v[0] === "'") {
        const e = v.indexOf(v[0], 1)
        out.push({ from: vfrom, to: vfrom + (e < 0 ? v.length : e + 1), kind: 'string' })
      } else if (/^-?\d/.test(v)) {
        const m = /^-?\d[\d_.]*/.exec(v)!
        out.push({ from: vfrom, to: vfrom + m[0].length, kind: 'number' })
      } else if (/^(?:true|false|null|yes|no|on|off)$/i.test(v.trim())) {
        out.push({ from: vfrom, to: eol, kind: 'constant' })
      }
    }
    pos = eol + 1
  }
}

/* ---------------- Diff ---------------- */

function scanDiff(text: string, out: Token[]): void {
  const n = text.length
  let pos = 0
  while (pos < n) {
    let eol = text.indexOf('\n', pos)
    if (eol < 0) eol = n
    const line = text.slice(pos, eol)
    let kind: TokKind | null = null
    if (/^(?:diff |index |--- |\+\+\+ |@@ |From |Date:|Subject:|commit )/.test(line)) kind = 'meta'
    else if (line[0] === '+') kind = 'inserted'
    else if (line[0] === '-') kind = 'deleted'
    if (kind) out.push({ from: pos, to: eol, kind })
    pos = eol + 1
  }
}

/* ---------------- 对外接口 ---------------- */

export function tokenize(text: string, spec: LangSpec): Token[] {
  const out: Token[] = []
  switch (spec.scanner) {
    case 'html': scanHtml(text, spec, out); break
    case 'markdown': scanMarkdown(text, out); break
    case 'yaml': scanYaml(text, out); break
    case 'ini': scanIni(text, out); break
    case 'diff': scanDiff(text, out); break
    default: scanGeneric(text, spec, out)
  }
  out.sort((a, b) => a.from - b.from || a.to - b.to)
  return out.filter(t => t.to > t.from)
}

export function escapeHtml(s: string): string {
  return s.replace(/[&<>]/g, c => (c === '&' ? '&amp;' : c === '<' ? '&lt;' : '&gt;'))
}

/** 把 token 与标记（搜索命中、当前命中）渲染成与 textarea 完全等宽的 HTML。 */
export function renderHtml(text: string, tokens: Token[], marks: Mark[] = []): string {
  if (!tokens.length && !marks.length) return escapeHtml(text)
  const pts: number[] = [0, text.length]
  for (const t of tokens) pts.push(t.from, t.to)
  for (const m of marks) pts.push(m.from, m.to)
  pts.sort((a, b) => a - b)
  const out: string[] = []
  let ti = 0
  let mi = 0
  let prev = -1
  for (let k = 0; k < pts.length - 1; k++) {
    const a = pts[k]
    const b = pts[k + 1]
    if (a === b || a === prev) continue
    prev = a
    while (ti < tokens.length && tokens[ti].to <= a) ti++
    while (mi < marks.length && marks[mi].to <= a) mi++
    const tok = ti < tokens.length && tokens[ti].from <= a && tokens[ti].to >= b ? tokens[ti] : null
    const mark = mi < marks.length && marks[mi].from <= a && marks[mi].to >= b ? marks[mi] : null
    const piece = escapeHtml(text.slice(a, b))
    const open = (tok ? `<span class="t-${tok.kind}">` : '') + (mark ? `<mark class="${mark.cls}">` : '')
    const close = (mark ? '</mark>' : '') + (tok ? '</span>' : '')
    out.push(open + piece + close)
  }
  return out.join('')
}

export function lineStarts(text: string): number[] {
  const out = [0]
  for (let i = 0; i < text.length; i++) if (text.charCodeAt(i) === 10) out.push(i + 1)
  return out
}

export function locate(starts: number[], offset: number): { line: number; col: number } {
  let lo = 0
  let hi = starts.length - 1
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1
    if (starts[mid] <= offset) lo = mid
    else hi = mid - 1
  }
  return { line: lo, col: offset - starts[lo] }
}

function inToken(tokens: Token[], offset: number): TokKind | null {
  let lo = 0
  let hi = tokens.length - 1
  while (lo <= hi) {
    const mid = (lo + hi) >> 1
    const t = tokens[mid]
    if (offset < t.from) hi = mid - 1
    else if (offset >= t.to) lo = mid + 1
    else return t.kind
  }
  return null
}

const OPEN: Record<string, string> = { '(': ')', '[': ']', '{': '}' }
const CLOSE: Record<string, string> = { ')': '(', ']': '[', '}': '{' }

/** 返回光标处括号及其配对位置；找不到配对时返回 null。 */
export function matchBracket(text: string, tokens: Token[], cursor: number): [number, number] | null {
  const candidates = [cursor, cursor - 1]
  for (const p of candidates) {
    if (p < 0 || p >= text.length) continue
    const ch = text[p]
    const skip = (i: number) => {
      const k = inToken(tokens, i)
      return k === 'string' || k === 'comment'
    }
    if (OPEN[ch]) {
      let depth = 0
      for (let i = p; i < text.length && i - p < 200000; i++) {
        if (skip(i)) continue
        const c = text[i]
        if (c === ch) depth++
        else if (c === OPEN[ch]) { depth--; if (depth === 0) return [p, i] }
      }
      return null
    }
    if (CLOSE[ch]) {
      let depth = 0
      for (let i = p; i >= 0 && p - i < 200000; i--) {
        if (skip(i)) continue
        const c = text[i]
        if (c === ch) depth++
        else if (c === CLOSE[ch]) { depth--; if (depth === 0) return [p, i] }
      }
      return null
    }
  }
  return null
}

export function outlineOf(text: string, spec: LangSpec): OutlineItem[] {
  const rules = spec.outline
  if (!rules?.length) return []
  const out: OutlineItem[] = []
  const lines = text.split('\n')
  for (let i = 0; i < lines.length && out.length < 400; i++) {
    const line = lines[i]
    if (!line.trim() || line.length > 400) continue
    for (const re of rules) {
      const m = re.exec(line)
      if (!m) continue
      const src = re.source
      let label = ''
      let depth = Math.floor(/^\s*/.exec(line)![0].replace(/\t/g, '  ').length / 2)
      let kind: OutlineItem['kind'] = 'fn'
      if (spec.scanner === 'markdown') {
        label = m[2] ?? ''
        depth = (m[1]?.length ?? 1) - 1
        kind = 'heading'
      } else if (spec.scanner === 'yaml') {
        label = m[2] ?? ''
        depth = Math.floor((m[1]?.length ?? 0) / 2)
        kind = 'key'
      } else {
        label = m[1] ?? ''
        if (/class|struct|interface|enum|trait|namespace|record|type|module|package/.test(src)) kind = 'type'
      }
      label = label.trim().slice(0, 80)
      if (label) out.push({ line: i, label, depth: Math.min(6, Math.max(0, depth)), kind })
      break
    }
  }
  return out
}

export type { StringSpec }
