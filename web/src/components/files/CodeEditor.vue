<template>
  <div class="vsc" :class="{ 'is-dark': dark }">
    <div class="vsc-tabs">
      <div class="vsc-tab" :class="{ 'is-dirty': dirty }">
        <FileIcon :name="fileName" size="sm" class="vsc-tab__ico" />
        <span class="vsc-tab__name" :title="path">{{ fileName }}</span>
        <span v-if="dirty" class="vsc-tab__dot" title="有未保存的修改" />
        <button type="button" class="vsc-tab__close" title="关闭 (Esc)" @click="emit('close')">
          <CloseOutlined />
        </button>
      </div>
      <div class="vsc-tabs__spacer" />
      <div class="vsc-tabs__actions">
        <button
          type="button"
          class="vsc-btn"
          :disabled="saving"
          title="保存 (Ctrl+S)"
          @click="emit('save')"
        >
          <SaveOutlined /> {{ saving ? '保存中…' : '保存' }}
        </button>
        <button type="button" class="vsc-btn vsc-btn--ghost" title="关闭 (Esc)" @click="emit('close')">
          <CloseOutlined />
        </button>
      </div>
    </div>

    <div class="vsc-body">
      <div ref="host" class="vsc-host" />
      <canvas
        v-show="showMinimap"
        ref="mapEl"
        class="vsc-minimap"
        @mousedown="onMapDown"
      />
    </div>

    <div class="vsc-status">
      <span class="vsc-status__item">行 {{ cursor.line }}，列 {{ cursor.col }}</span>
      <span v-if="selected" class="vsc-status__item">已选择 {{ selected }} 个字符</span>
      <span class="vsc-status__spacer" />
      <span class="vsc-status__item">空格: 2</span>
      <span class="vsc-status__item">UTF-8</span>
      <span class="vsc-status__item">{{ eolLabel }}</span>
      <span class="vsc-status__item vsc-status__lang">{{ langName }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Compartment, EditorState, type Extension } from '@codemirror/state'
import {
  EditorView, crosshairCursor, drawSelection, highlightActiveLine, highlightActiveLineGutter,
  highlightSpecialChars, keymap, lineNumbers, rectangularSelection
} from '@codemirror/view'
import {
  defaultKeymap, history, historyKeymap, indentWithTab, toggleComment
} from '@codemirror/commands'
import {
  HighlightStyle, bracketMatching, foldGutter, foldKeymap, indentOnInput, indentUnit,
  syntaxHighlighting, syntaxTree, ensureSyntaxTree, StreamLanguage
} from '@codemirror/language'
import {
  autocompletion, closeBrackets, closeBracketsKeymap, completionKeymap
} from '@codemirror/autocomplete'
import {
  closeSearchPanel, gotoLine, highlightSelectionMatches, openSearchPanel, search, searchKeymap,
  searchPanelOpen, selectNextOccurrence
} from '@codemirror/search'
import { highlightTree, tags as t, type Highlighter, type Tag } from '@lezer/highlight'
import { CloseOutlined, SaveOutlined } from '@ant-design/icons-vue'
import FileIcon from './FileIcon.vue'

const props = withDefaults(
  defineProps<{
    path: string
    modelValue: string
    saving?: boolean
    /** 每次成功保存后递增，用于把「未保存」标记复位。 */
    savedSeq?: number
  }>(),
  { saving: false, savedSeq: 0 }
)

const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'update:dirty', value: boolean): void
  (e: 'save'): void
  (e: 'close'): void
}>()

/* ---------- 语言识别 ---------- */

type Loader = () => Promise<Extension>

const LANGUAGES: Record<string, { name: string; load: Loader }> = {
  javascript: { name: 'JavaScript', load: () => import('@codemirror/lang-javascript').then(m => m.javascript({ jsx: true })) },
  typescript: { name: 'TypeScript', load: () => import('@codemirror/lang-javascript').then(m => m.javascript({ jsx: true, typescript: true })) },
  json: { name: 'JSON', load: () => import('@codemirror/lang-json').then(m => m.json()) },
  html: { name: 'HTML', load: () => import('@codemirror/lang-html').then(m => m.html()) },
  css: { name: 'CSS', load: () => import('@codemirror/lang-css').then(m => m.css()) },
  markdown: { name: 'Markdown', load: () => import('@codemirror/lang-markdown').then(m => m.markdown()) },
  yaml: { name: 'YAML', load: () => import('@codemirror/lang-yaml').then(m => m.yaml()) },
  xml: { name: 'XML', load: () => import('@codemirror/lang-xml').then(m => m.xml()) },
  sql: { name: 'SQL', load: () => import('@codemirror/lang-sql').then(m => m.sql()) },
  php: { name: 'PHP', load: () => import('@codemirror/lang-php').then(m => m.php()) },
  java: { name: 'Java', load: () => import('@codemirror/lang-java').then(m => m.java()) },
  cpp: { name: 'C/C++', load: () => import('@codemirror/lang-cpp').then(m => m.cpp()) },
  go: { name: 'Go', load: () => import('@codemirror/lang-go').then(m => m.go()) },
  rust: { name: 'Rust', load: () => import('@codemirror/lang-rust').then(m => m.rust()) },
  python: { name: 'Python', load: () => import('@codemirror/lang-python').then(m => m.python()) },
  shell: { name: 'Shell Script', load: () => import('@codemirror/legacy-modes/mode/shell').then(m => StreamLanguage.define(m.shell)) },
  nginx: { name: 'Nginx', load: () => import('@codemirror/legacy-modes/mode/nginx').then(m => StreamLanguage.define(m.nginx)) },
  properties: { name: 'Properties', load: () => import('@codemirror/legacy-modes/mode/properties').then(m => StreamLanguage.define(m.properties)) },
  toml: { name: 'TOML', load: () => import('@codemirror/legacy-modes/mode/toml').then(m => StreamLanguage.define(m.toml)) },
  dockerfile: { name: 'Dockerfile', load: () => import('@codemirror/legacy-modes/mode/dockerfile').then(m => StreamLanguage.define(m.dockerFile)) },
  lua: { name: 'Lua', load: () => import('@codemirror/legacy-modes/mode/lua').then(m => StreamLanguage.define(m.lua)) },
  perl: { name: 'Perl', load: () => import('@codemirror/legacy-modes/mode/perl').then(m => StreamLanguage.define(m.perl)) },
  ruby: { name: 'Ruby', load: () => import('@codemirror/legacy-modes/mode/ruby').then(m => StreamLanguage.define(m.ruby)) },
  powershell: { name: 'PowerShell', load: () => import('@codemirror/legacy-modes/mode/powershell').then(m => StreamLanguage.define(m.powerShell)) },
  diff: { name: 'Diff', load: () => import('@codemirror/legacy-modes/mode/diff').then(m => StreamLanguage.define(m.diff)) }
}

const BY_EXT: Record<string, string> = {
  js: 'javascript', mjs: 'javascript', cjs: 'javascript', jsx: 'javascript',
  ts: 'typescript', mts: 'typescript', cts: 'typescript', tsx: 'typescript',
  json: 'json', jsonc: 'json', json5: 'json',
  html: 'html', htm: 'html', xhtml: 'html', vue: 'html', svelte: 'html',
  css: 'css', scss: 'css', sass: 'css', less: 'css',
  md: 'markdown', markdown: 'markdown', mdown: 'markdown',
  yaml: 'yaml', yml: 'yaml',
  xml: 'xml', svg: 'xml', plist: 'xml', xsl: 'xml', xslt: 'xml', rss: 'xml',
  sql: 'sql', mysql: 'sql', pgsql: 'sql',
  php: 'php', phtml: 'php',
  java: 'java',
  c: 'cpp', h: 'cpp', cc: 'cpp', cpp: 'cpp', cxx: 'cpp', hpp: 'cpp', hxx: 'cpp', hh: 'cpp',
  go: 'go', mod: 'go',
  rs: 'rust',
  py: 'python', pyw: 'python', pyi: 'python',
  sh: 'shell', bash: 'shell', zsh: 'shell', ksh: 'shell', fish: 'shell',
  conf: 'nginx', nginx: 'nginx', vhost: 'nginx',
  ini: 'properties', cfg: 'properties', env: 'properties', properties: 'properties',
  service: 'properties', desktop: 'properties', socket: 'properties', timer: 'properties',
  editorconfig: 'properties', gitconfig: 'properties', npmrc: 'properties',
  toml: 'toml',
  lua: 'lua',
  pl: 'perl', pm: 'perl',
  rb: 'ruby', gemspec: 'ruby',
  ps1: 'powershell', psm1: 'powershell',
  diff: 'diff', patch: 'diff'
}

const BY_NAME: Record<string, string> = {
  dockerfile: 'dockerfile',
  makefile: 'plain',
  gnumakefile: 'plain',
  bashrc: 'shell',
  zshrc: 'shell',
  profile: 'shell',
  '.bash_profile': 'shell',
  '.env': 'properties',
  '.gitconfig': 'properties',
  '.editorconfig': 'properties'
}

const fileName = computed(() => props.path.split(/[\\/]/).pop() || props.path || '未命名')

const languageId = computed(() => {
  const lower = fileName.value.toLowerCase()
  if (BY_NAME[lower]) return BY_NAME[lower]
  const dot = lower.lastIndexOf('.')
  if (dot <= 0) return 'plain'
  return BY_EXT[lower.slice(dot + 1)] || 'plain'
})

const langName = computed(() => LANGUAGES[languageId.value]?.name || 'Plain Text')

/* ---------- 配色：VS Code Dark+ / Light+ ---------- */

interface Spec { tag: readonly Tag[]; color: string; fontStyle?: string; fontWeight?: string; textDecoration?: string }

const DARK_SPECS: Spec[] = [
  { tag: [t.comment, t.lineComment, t.blockComment, t.docComment], color: '#6a9955', fontStyle: 'italic' },
  { tag: [t.keyword, t.modifier, t.operatorKeyword], color: '#569cd6' },
  { tag: [t.controlKeyword, t.moduleKeyword], color: '#c586c0' },
  { tag: [t.string, t.special(t.string)], color: '#ce9178' },
  { tag: [t.regexp], color: '#d16969' },
  { tag: [t.number, t.integer, t.float, t.unit], color: '#b5cea8' },
  { tag: [t.bool, t.null, t.atom, t.self], color: '#569cd6' },
  { tag: [t.variableName, t.labelName], color: '#9cdcfe' },
  { tag: [t.propertyName, t.attributeName], color: '#9cdcfe' },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.function(t.className)], color: '#dcdcaa' },
  { tag: [t.className, t.typeName, t.namespace], color: '#4ec9b0' },
  { tag: [t.tagName], color: '#569cd6' },
  { tag: [t.angleBracket], color: '#808080' },
  { tag: [t.operator, t.compareOperator, t.arithmeticOperator, t.logicOperator], color: '#d4d4d4' },
  { tag: [t.punctuation, t.separator, t.bracket, t.paren, t.brace, t.squareBracket], color: '#d4d4d4' },
  { tag: [t.constant(t.name), t.standard(t.name)], color: '#4fc1ff' },
  { tag: [t.heading], color: '#569cd6', fontWeight: 'bold' },
  { tag: [t.link, t.url], color: '#3794ff', textDecoration: 'underline' },
  { tag: [t.emphasis], fontStyle: 'italic', color: '#d4d4d4' },
  { tag: [t.strong], fontWeight: 'bold', color: '#d4d4d4' },
  { tag: [t.meta, t.processingInstruction, t.documentMeta], color: '#808080' },
  { tag: [t.escape, t.special(t.character), t.character], color: '#d7ba7d' },
  { tag: [t.invalid], color: '#f48771' }
]

const LIGHT_SPECS: Spec[] = [
  { tag: [t.comment, t.lineComment, t.blockComment, t.docComment], color: '#008000', fontStyle: 'italic' },
  { tag: [t.keyword, t.modifier, t.operatorKeyword], color: '#0000ff' },
  { tag: [t.controlKeyword, t.moduleKeyword], color: '#af00db' },
  { tag: [t.string, t.special(t.string)], color: '#a31515' },
  { tag: [t.regexp], color: '#811f3f' },
  { tag: [t.number, t.integer, t.float, t.unit], color: '#098658' },
  { tag: [t.bool, t.null, t.atom, t.self], color: '#0000ff' },
  { tag: [t.variableName, t.labelName], color: '#001080' },
  { tag: [t.propertyName], color: '#001080' },
  { tag: [t.attributeName], color: '#e50000' },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.function(t.className)], color: '#795e26' },
  { tag: [t.className, t.typeName, t.namespace], color: '#267f99' },
  { tag: [t.tagName], color: '#800000' },
  { tag: [t.angleBracket], color: '#800000' },
  { tag: [t.operator, t.compareOperator, t.arithmeticOperator, t.logicOperator], color: '#000000' },
  { tag: [t.punctuation, t.separator, t.bracket, t.paren, t.brace, t.squareBracket], color: '#000000' },
  { tag: [t.constant(t.name), t.standard(t.name)], color: '#0070c1' },
  { tag: [t.heading], color: '#800000', fontWeight: 'bold' },
  { tag: [t.link, t.url], color: '#0000ff', textDecoration: 'underline' },
  { tag: [t.emphasis], fontStyle: 'italic', color: '#000000' },
  { tag: [t.strong], fontWeight: 'bold', color: '#000000' },
  { tag: [t.meta, t.processingInstruction, t.documentMeta], color: '#808080' },
  { tag: [t.escape, t.special(t.character), t.character], color: '#ee0000' },
  { tag: [t.invalid], color: '#cd3131' }
]

const darkHighlight = HighlightStyle.define(DARK_SPECS)
const lightHighlight = HighlightStyle.define(LIGHT_SPECS)

const MINI_COLORS = {
  dark: { base: '#5a5a5a', viewport: 'rgba(255,255,255,0.12)' },
  light: { base: '#a0a0a0', viewport: 'rgba(0,0,0,0.10)' }
}

function miniHighlighter(specs: Spec[]): Highlighter {
  return {
    style(tags) {
      for (let i = specs.length - 1; i >= 0; i--) {
        const spec = specs[i]
        for (const tag of tags) if (spec.tag.includes(tag)) return spec.color
      }
      return null
    }
  }
}

const FONT = '"Cascadia Code", Consolas, "SFMono-Regular", "Liberation Mono", Menlo, monospace'

function uiTheme(isDark: boolean): Extension {
  const c = isDark
    ? {
        bg: '#1e1e1e', fg: '#d4d4d4', caret: '#aeafad', selection: '#264f78',
        inactiveSelection: '#3a3d41', activeLine: '#2a2d2e', gutterBg: '#1e1e1e',
        gutterFg: '#858585', gutterActiveFg: '#c6c6c6', gutterBorder: '#2b2b2b',
        panelBg: '#252526', panelFg: '#cccccc', panelBorder: '#454545',
        inputBg: '#3c3c3c', inputFg: '#cccccc', inputBorder: '#3c3c3c',
        widgetBg: '#252526', widgetBorder: '#454545', selectedBg: '#04395e',
        matchBg: 'rgba(234,92,0,0.28)', bracketBg: 'rgba(0,100,0,0.25)', bracketLine: '#888888',
        scrollThumb: 'rgba(121,121,121,0.4)', scrollThumbHover: 'rgba(100,100,100,0.7)'
      }
    : {
        bg: '#ffffff', fg: '#000000', caret: '#000000', selection: '#add6ff',
        inactiveSelection: '#e5ebf1', activeLine: '#f5f5f5', gutterBg: '#ffffff',
        gutterFg: '#237893', gutterActiveFg: '#0b216f', gutterBorder: '#e5e5e5',
        panelBg: '#f3f3f3', panelFg: '#333333', panelBorder: '#c8c8c8',
        inputBg: '#ffffff', inputFg: '#333333', inputBorder: '#cecece',
        widgetBg: '#f8f8f8', widgetBorder: '#c8c8c8', selectedBg: '#0074e8',
        matchBg: 'rgba(234,92,0,0.22)', bracketBg: 'rgba(0,100,0,0.10)', bracketLine: '#b9b9b9',
        scrollThumb: 'rgba(100,100,100,0.4)', scrollThumbHover: 'rgba(100,100,100,0.7)'
      }
  return [
    EditorView.theme({
      '&': { color: c.fg, backgroundColor: c.bg, height: '100%' },
      '&.cm-focused': { outline: 'none' },
      '.cm-scroller': { fontFamily: FONT, fontSize: '13px', lineHeight: '1.6', overflow: 'auto' },
      '.cm-content': { caretColor: c.caret, padding: '6px 0' },
      '.cm-cursor, .cm-dropCursor': { borderLeftColor: c.caret, borderLeftWidth: '2px' },
      '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection':
        { backgroundColor: c.selection },
      '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground': { backgroundColor: c.selection },
      '.cm-selectionLayer .cm-selectionBackground': { backgroundColor: c.inactiveSelection },
      '.cm-activeLine': { backgroundColor: c.activeLine },
      '.cm-activeLineGutter': { backgroundColor: c.activeLine, color: c.gutterActiveFg },
      '.cm-gutters': { backgroundColor: c.gutterBg, color: c.gutterFg, borderRight: `1px solid ${c.gutterBorder}`, userSelect: 'none' },
      '.cm-lineNumbers .cm-gutterElement': { padding: '0 14px 0 18px', minWidth: '44px' },
      '.cm-foldGutter .cm-gutterElement': { padding: '0 4px', color: c.gutterFg },
      '.cm-foldPlaceholder': { backgroundColor: c.panelBg, border: `1px solid ${c.panelBorder}`, color: c.panelFg, padding: '0 6px', margin: '0 2px', borderRadius: '3px' },
      '.cm-matchingBracket': { backgroundColor: c.bracketBg, outline: `1px solid ${c.bracketLine}` },
      '.cm-nonmatchingBracket': { backgroundColor: 'rgba(255,0,0,0.18)' },
      '.cm-selectionMatch': { backgroundColor: c.matchBg },
      '.cm-searchMatch': { backgroundColor: 'rgba(234,92,0,0.33)', outline: '1px solid rgba(234,92,0,0.6)' },
      '.cm-searchMatch.cm-searchMatch-selected': { backgroundColor: 'rgba(234,92,0,0.6)' },
      '.cm-panels': { backgroundColor: c.panelBg, color: c.panelFg, borderTop: `1px solid ${c.panelBorder}` },
      '.cm-panels.cm-panels-top': { borderTop: 'none', borderBottom: `1px solid ${c.panelBorder}` },
      '.cm-panel.cm-search': { padding: '6px 10px', fontFamily: 'var(--wm-font-sans, sans-serif)', fontSize: '12px' },
      '.cm-panel.cm-search input, .cm-panel.cm-search button, .cm-panel.cm-search label': { fontFamily: 'inherit', fontSize: '12px' },
      '.cm-panel.cm-search input[type=text]': {
        backgroundColor: c.inputBg, color: c.inputFg, border: `1px solid ${c.inputBorder}`,
        borderRadius: '2px', padding: '2px 6px', outline: 'none'
      },
      '.cm-panel.cm-search input[type=text]:focus': { borderColor: '#007acc' },
      '.cm-panel.cm-search button': {
        backgroundColor: c.inputBg, color: c.inputFg, border: `1px solid ${c.inputBorder}`,
        borderRadius: '2px', padding: '2px 8px', marginLeft: '4px', cursor: 'pointer'
      },
      '.cm-panel.cm-search button:hover': { backgroundColor: isDark ? '#4a4a4a' : '#e8e8e8' },
      '.cm-tooltip': { backgroundColor: c.widgetBg, border: `1px solid ${c.widgetBorder}`, color: c.panelFg, borderRadius: '3px' },
      '.cm-tooltip-autocomplete > ul': { fontFamily: FONT, fontSize: '12px' },
      '.cm-tooltip-autocomplete > ul > li[aria-selected]': { backgroundColor: c.selectedBg, color: '#ffffff' },
      '.cm-completionDetail': { color: isDark ? '#808080' : '#6b6b6b', fontStyle: 'normal' },
      '.cm-scroller::-webkit-scrollbar': { width: '10px', height: '10px' },
      '.cm-scroller::-webkit-scrollbar-thumb': { backgroundColor: c.scrollThumb, borderRadius: '5px' },
      '.cm-scroller::-webkit-scrollbar-thumb:hover': { backgroundColor: c.scrollThumbHover },
      '.cm-scroller::-webkit-scrollbar-corner': { backgroundColor: 'transparent' }
    }, { dark: isDark }),
    syntaxHighlighting(isDark ? darkHighlight : lightHighlight)
  ]
}

/* ---------- 状态 ---------- */

const host = ref<HTMLDivElement>()
const mapEl = ref<HTMLCanvasElement>()
const dark = ref(false)
const cursor = ref({ line: 1, col: 1 })
const selected = ref(0)
const dirty = ref(false)
const showMinimap = ref(true)
const eolLabel = computed(() => (props.modelValue.includes('\r\n') ? 'CRLF' : 'LF'))

let view: EditorView | null = null
let applyingExternal = false
let themeObserver: MutationObserver | null = null
let rafId = 0

const languageCompartment = new Compartment()
const themeCompartment = new Compartment()

function syncCursor(state: EditorState) {
  const head = state.selection.main.head
  const line = state.doc.lineAt(head)
  cursor.value = { line: line.number, col: head - line.from + 1 }
  selected.value = Math.abs(state.selection.main.to - state.selection.main.from)
}

function setDirty(value: boolean) {
  if (dirty.value === value) return
  dirty.value = value
  emit('update:dirty', value)
}

function scheduleMinimap() {
  if (rafId) return
  rafId = requestAnimationFrame(() => {
    rafId = 0
    drawMinimap()
  })
}

/* ---------- 迷你地图 ---------- */

const MM_W = 78
const MM_LINE = 3
const MM_CHAR = 1
const MM_MAX_LINES = 20000
const MM_MAX_COL = 300

function drawMinimap() {
  const cv = mapEl.value
  if (!view || !cv) return
  const state = view.state
  const total = state.doc.lines
  if (total > MM_MAX_LINES) {
    showMinimap.value = false
    return
  }
  showMinimap.value = true

  const h = cv.clientHeight
  if (!h) return
  const dpr = Math.min(window.devicePixelRatio || 1, 2)
  if (cv.width !== Math.round(MM_W * dpr) || cv.height !== Math.round(h * dpr)) {
    cv.width = Math.round(MM_W * dpr)
    cv.height = Math.round(h * dpr)
  }
  const ctx = cv.getContext('2d')
  if (!ctx) return
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
  ctx.clearRect(0, 0, MM_W, h)

  const isDark = dark.value
  const base = MINI_COLORS[isDark ? 'dark' : 'light'].base
  const specs = isDark ? DARK_SPECS : LIGHT_SPECS
  const tree = ensureSyntaxTree(state, state.doc.length, 60) || syntaxTree(state)

  // 预先把每行的字符列宽算好（tab 按 2 列），避免逐 token 重复扫描。
  const texts: string[] = []
  const cols: Int16Array[] = []
  for (let n = 1; n <= total; n++) {
    const text = state.doc.line(n).text
    const limit = Math.min(text.length, MM_MAX_COL)
    const col = new Int16Array(limit + 1)
    let c = 0
    for (let i = 0; i < limit; i++) {
      col[i] = c
      c += text.charCodeAt(i) === 9 ? 2 : 1
    }
    col[limit] = c
    texts.push(text)
    cols.push(col)
  }

  const paint = (line: number, from: number, to: number, color: string) => {
    const col = cols[line - 1]
    if (!col) return
    const a = Math.min(from, col.length - 1)
    const b = Math.min(to, col.length - 1)
    const x = 4 + col[a] * MM_CHAR
    const w = (col[b] - col[a]) * MM_CHAR
    if (w <= 0) return
    ctx.fillStyle = color
    ctx.fillRect(x, (line - 1) * MM_LINE, w, MM_LINE - 1)
  }

  const covered = new Uint8Array(total + 1)
  highlightTree(tree, miniHighlighter(specs), (from, to, style) => {
    let pos = from
    while (pos < to) {
      const line = state.doc.lineAt(pos)
      const end = Math.min(to, line.to)
      paint(line.number, pos - line.from, end - line.from, style)
      covered[line.number] = 1
      pos = end
    }
  }, 0, state.doc.length)
  for (let n = 1; n <= total; n++) {
    if (covered[n]) continue
    const len = Math.min(texts[n - 1].length, MM_MAX_COL)
    if (len) paint(n, 0, len, base)
  }

  // 视口滑块
  const first = state.doc.lineAt(view.viewport.from).number
  const last = state.doc.lineAt(view.viewport.to).number
  ctx.fillStyle = MINI_COLORS[isDark ? 'dark' : 'light'].viewport
  ctx.fillRect(0, (first - 1) * MM_LINE, MM_W, Math.max(MM_LINE, (last - first + 1) * MM_LINE))
}

function onMapDown(event: MouseEvent) {
  if (!view || !mapEl.value) return
  const rect = mapEl.value.getBoundingClientRect()
  const line = Math.max(1, Math.min(view.state.doc.lines, Math.floor((event.clientY - rect.top) / MM_LINE) + 1))
  const pos = view.state.doc.line(line).from
  view.dispatch({ effects: EditorView.scrollIntoView(pos, { y: 'center' }) })
}

/* ---------- 生命周期 ---------- */

function buildExtensions(): Extension[] {
  const eol = props.modelValue.includes('\r\n') ? '\r\n' : '\n'
  return [
    lineNumbers(),
    highlightActiveLineGutter(),
    highlightSpecialChars(),
    history(),
    foldGutter(),
    drawSelection(),
    indentOnInput(),
    bracketMatching(),
    closeBrackets(),
    autocompletion(),
    rectangularSelection(),
    crosshairCursor(),
    highlightActiveLine(),
    highlightSelectionMatches(),
    search({ top: true }),
    indentUnit.of('  '),
    EditorState.tabSize.of(2),
    EditorState.lineSeparator.of(eol),
    EditorView.contentAttributes.of({ spellcheck: 'false' }),
    keymap.of([
      { key: 'Mod-s', preventDefault: true, run: () => { emit('save'); return true } },
      {
        key: 'Escape',
        run: v => {
          if (searchPanelOpen(v.state)) { closeSearchPanel(v); return true }
          emit('close')
          return true
        }
      },
      { key: 'Mod-g', run: gotoLine },
      { key: 'Mod-d', run: selectNextOccurrence },
      { key: 'Mod-/', run: toggleComment },
      { key: 'Mod-f', run: openSearchPanel },
      ...closeBracketsKeymap,
      ...defaultKeymap,
      ...searchKeymap,
      ...historyKeymap,
      ...foldKeymap,
      ...completionKeymap,
      indentWithTab
    ]),
    languageCompartment.of([]),
    themeCompartment.of(uiTheme(dark.value)),
    EditorView.updateListener.of(update => {
      if (update.docChanged) {
        if (!applyingExternal) {
          emit('update:modelValue', update.state.doc.toString())
          setDirty(true)
        }
        scheduleMinimap()
      }
      if (update.selectionSet || update.docChanged) syncCursor(update.state)
      if (update.viewportChanged) scheduleMinimap()
    })
  ]
}

async function applyLanguage() {
  const entry = LANGUAGES[languageId.value]
  if (!view) return
  if (!entry) {
    view.dispatch({ effects: languageCompartment.reconfigure([]) })
    return
  }
  try {
    const ext = await entry.load()
    if (!view) return
    view.dispatch({ effects: languageCompartment.reconfigure(ext) })
    scheduleMinimap()
  } catch {
    // 语言包加载失败时保持纯文本高亮，不影响编辑与保存。
  }
}

function syncDark() {
  dark.value = document.documentElement.classList.contains('dark')
}

onMounted(() => {
  syncDark()
  if (!host.value) return
  view = new EditorView({
    state: EditorState.create({ doc: props.modelValue, extensions: buildExtensions() }),
    parent: host.value
  })
  syncCursor(view.state)
  applyLanguage()
  scheduleMinimap()
  view.focus()

  themeObserver = new MutationObserver(() => {
    const next = document.documentElement.classList.contains('dark')
    if (next === dark.value) return
    dark.value = next
    view?.dispatch({ effects: themeCompartment.reconfigure(uiTheme(next)) })
    scheduleMinimap()
  })
  themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
})

onBeforeUnmount(() => {
  if (rafId) cancelAnimationFrame(rafId)
  rafId = 0
  themeObserver?.disconnect()
  themeObserver = null
  view?.destroy()
  view = null
})

// 外部内容变化（重新载入文件）时整体替换文档。
watch(() => props.modelValue, next => {
  if (!view) return
  const current = view.state.doc.toString()
  if (next === current) return
  applyingExternal = true
  try {
    view.dispatch({
      changes: { from: 0, to: current.length, insert: next },
      selection: { anchor: 0 }
    })
  } finally {
    applyingExternal = false
  }
  setDirty(false)
  scheduleMinimap()
})

watch(() => props.savedSeq, () => setDirty(false))

watch(languageId, () => applyLanguage())
</script>

<style scoped>
.vsc {
  --vsc-tabbar: #252526;
  --vsc-tab-active: #1e1e1e;
  --vsc-tab-inactive: #2d2d2d;
  --vsc-border: #2b2b2b;
  --vsc-ink: #cccccc;
  --vsc-ink-dim: #8b949e;
  --vsc-accent: #007acc;
  --vsc-status-bg: #007acc;
  --vsc-status-ink: #ffffff;
  --vsc-btn-bg: #3c3c3c;
  --vsc-btn-hover: #4a4a4a;
  --vsc-minimap-bg: #1e1e1e;
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  background: var(--vsc-tab-active);
  color: var(--vsc-ink);
  font-family: var(--wm-font-sans, sans-serif);
}

.vsc.is-dark { color-scheme: dark; }

.vsc:not(.is-dark) {
  --vsc-tabbar: #f3f3f3;
  --vsc-tab-active: #ffffff;
  --vsc-tab-inactive: #ececec;
  --vsc-border: #e5e5e5;
  --vsc-ink: #333333;
  --vsc-ink-dim: #6b6b6b;
  --vsc-btn-bg: #ffffff;
  --vsc-btn-hover: #e8e8e8;
  --vsc-minimap-bg: #ffffff;
}

/* 标签栏 */
.vsc-tabs {
  display: flex;
  align-items: stretch;
  height: 35px;
  flex: 0 0 35px;
  background: var(--vsc-tabbar);
  border-bottom: 1px solid var(--vsc-border);
}

.vsc-tab {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 120px;
  max-width: 320px;
  padding: 0 6px 0 12px;
  background: var(--vsc-tab-active);
  border-right: 1px solid var(--vsc-border);
  box-shadow: inset 0 1px 0 var(--vsc-accent);
  font-size: 13px;
}

.vsc-tab__ico { flex: 0 0 auto; }
.vsc-tab__name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; flex: 1 1 auto; }
.vsc-tab__dot {
  flex: 0 0 auto;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--vsc-ink);
}
.vsc-tab__close,
.vsc-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  border: none;
  background: transparent;
  color: inherit;
  font: inherit;
  cursor: pointer;
  border-radius: 4px;
}
.vsc-tab__close { width: 22px; height: 22px; flex: 0 0 auto; color: var(--vsc-ink-dim); }
.vsc-tab__close:hover { background: rgba(128, 128, 128, 0.28); color: var(--vsc-ink); }

.vsc-tabs__spacer { flex: 1 1 auto; }
.vsc-tabs__actions { display: flex; align-items: center; gap: 6px; padding: 0 10px; }

.vsc-btn {
  height: 24px;
  padding: 0 10px;
  font-size: 12px;
  background: var(--vsc-accent);
  color: #ffffff;
}
.vsc-btn:hover:not(:disabled) { filter: brightness(1.12); }
.vsc-btn:disabled { opacity: 0.5; cursor: not-allowed; }
.vsc-btn--ghost { background: transparent; color: var(--vsc-ink-dim); padding: 0 6px; }
.vsc-btn--ghost:hover { background: rgba(128, 128, 128, 0.28); color: var(--vsc-ink); }

/* 编辑区 */
.vsc-body { position: relative; flex: 1 1 auto; min-height: 0; display: flex; }
.vsc-host { flex: 1 1 auto; min-width: 0; height: 100%; }
.vsc-host :deep(.cm-editor) { height: 100%; }

.vsc-minimap {
  flex: 0 0 78px;
  width: 78px;
  height: 100%;
  background: var(--vsc-minimap-bg);
  border-left: 1px solid var(--vsc-border);
  cursor: pointer;
}

/* 状态栏 */
.vsc-status {
  display: flex;
  align-items: center;
  gap: 14px;
  height: 22px;
  flex: 0 0 22px;
  padding: 0 12px;
  background: var(--vsc-status-bg);
  color: var(--vsc-status-ink);
  font-size: 12px;
  white-space: nowrap;
  overflow: hidden;
}
.vsc-status__item { flex: 0 0 auto; }
.vsc-status__spacer { flex: 1 1 auto; }
.vsc-status__lang { font-weight: 600; }
</style>
