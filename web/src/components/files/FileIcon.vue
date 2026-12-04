<template>
  <span class="fx-ico" :class="[`fx-ico--${size}`, `fx-ico--${kind}`]" aria-hidden="true">
    <svg
      class="fx-ico__svg"
      viewBox="0 0 16 16"
      :width="px"
      :height="px"
      fill="none"
      stroke="currentColor"
      stroke-width="1.35"
      stroke-linecap="round"
      stroke-linejoin="round"
      focusable="false"
    >
      <path v-if="glyph.d" :d="glyph.d" />
      <path v-if="glyph.f" :d="glyph.f" fill="currentColor" stroke="none" />
    </svg>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'

/**
 * 文件类型图标：自绘 16×16 线性字形，单色。
 * 「机柜控制台」里颜色只表示状态 / 交互，所以类型区分靠形状而不是彩色。
 */
const props = withDefaults(
  defineProps<{ name: string; isDir?: boolean; link?: boolean; size?: 'sm' | 'md' | 'lg' }>(),
  { isDir: false, link: false, size: 'md' }
)

const SIZE: Record<string, number> = { sm: 14, md: 16, lg: 30 }
const px = computed(() => SIZE[props.size] ?? 16)

const GROUPS: Record<string, string[]> = {
  image: ['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'bmp', 'ico', 'avif', 'tiff'],
  archive: ['zip', 'tar', 'gz', 'tgz', 'bz2', 'xz', '7z', 'rar', 'zst', 'jar', 'war'],
  pdf: ['pdf'],
  word: ['doc', 'docx', 'rtf'],
  excel: ['xls', 'xlsx', 'csv'],
  ppt: ['ppt', 'pptx'],
  markdown: ['md', 'markdown'],
  code: [
    'js', 'mjs', 'cjs', 'ts', 'tsx', 'jsx', 'vue', 'go', 'py', 'java', 'kt', 'c', 'h', 'cpp', 'hpp',
    'cs', 'rs', 'php', 'rb', 'pl', 'sh', 'bash', 'zsh', 'ps1', 'sql', 'json', 'yaml', 'yml', 'toml',
    'xml', 'html', 'htm', 'css', 'scss', 'less', 'dockerfile', 'makefile'
  ],
  text: ['txt', 'log', 'conf', 'cfg', 'ini', 'properties', 'env', 'list', 'service', 'socket', 'timer'],
  db: ['db', 'sqlite', 'sqlite3', 'mdb']
}

interface Glyph {
  /** 描边路径 */
  d?: string
  /** 填充路径（实心块，用来区分 pdf / ppt） */
  f?: string
}

/** 文件外轮廓 + 折角 */
const BASE = 'M4 1.75H9.75L12.25 4.25V14.25H4Z M9.75 1.75V4.25H12.25'

const MARKS: Record<string, Glyph> = {
  image: { d: 'M6 7.5H10V12.5H6Z M6 11.5L7.75 9.5L9 10.75L10 9.75 M8.9 8.6h0.01' },
  archive: { d: 'M8 6.5V10.5 M6.5 10.5H9.5V13H6.5Z' },
  pdf: { d: 'M6 11.25H10 M6 12.75H8.5', f: 'M6.25 7.75H9.75V9.75H6.25Z' },
  word: { d: 'M5.75 7.5L7 12.5L8 9L9 12.5L10.25 7.5' },
  excel: { d: 'M6 7.5H10V12.5H6Z M8 7.5V12.5 M6 10H10' },
  ppt: { d: 'M6 7.5H10V12.5H6Z', f: 'M6.25 10H9.75V12.25H6.25Z' },
  markdown: { d: 'M6 12.5V7.5L8 10L10 7.5V12.5' },
  code: { d: 'M7.25 7.5L5.5 9.75L7.25 12 M8.75 7.5L10.5 9.75L8.75 12' },
  text: { d: 'M6 7.5H10 M6 10H10 M6 12.5H8.5' },
  db: {
    d:
      'M5.75 7.75C5.75 6.85 10.25 6.85 10.25 7.75C10.25 8.65 5.75 8.65 5.75 7.75Z ' +
      'M5.75 7.75V12C5.75 12.9 10.25 12.9 10.25 12V7.75 M5.75 9.9C5.75 10.8 10.25 10.8 10.25 9.9'
  },
  file: {}
}

const LINK: Glyph = {
  d: 'M7.25 8.75H6a2 2 0 0 0 0 4h1.25 M8.75 8.75H10a2 2 0 0 1 0 4H8.75 M6.5 10.75h3'
}

const FOLDER: Glyph = {
  f:
    'M1.75 4.25A1 1 0 0 1 2.75 3.25H6.1L7.35 4.75H13.25A1 1 0 0 1 14.25 5.75V12.25' +
    'A1 1 0 0 1 13.25 13.25H2.75A1 1 0 0 1 1.75 12.25Z'
}

// 无扩展名时按整名匹配（Dockerfile / Makefile 之类）。
const ext = computed(() => {
  const i = props.name.lastIndexOf('.')
  return (i > 0 ? props.name.slice(i + 1) : props.name).toLowerCase()
})

const kind = computed(() => {
  if (props.link) return 'link'
  if (props.isDir) return 'folder'
  for (const key of Object.keys(GROUPS)) {
    if (GROUPS[key].includes(ext.value)) return key
  }
  return 'file'
})

const glyph = computed<Glyph>(() => {
  if (props.link) return LINK
  if (props.isDir) return FOLDER
  const mark = MARKS[kind.value] ?? MARKS.file
  return { d: mark.d ? `${BASE} ${mark.d}` : BASE, f: mark.f }
})
</script>

<style scoped>
.fx-ico {
  display: inline-grid;
  place-items: center;
  flex: 0 0 auto;
  line-height: 0;
  color: var(--ui-ink-3);
}
.fx-ico--folder { color: var(--ui-ink-2); }
.fx-ico__svg { display: block; overflow: visible; }
</style>
