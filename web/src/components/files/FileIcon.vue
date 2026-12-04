<template>
  <span class="fx-ico" :class="[`fx-ico--${kind}`, `fx-ico--${size}`]" aria-hidden="true">
    <component :is="icon" />
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import {
  FolderFilled, LinkOutlined, FileImageOutlined, FileZipOutlined, FilePdfOutlined,
  FileWordOutlined, FileExcelOutlined, FilePptOutlined, FileMarkdownOutlined,
  CodeOutlined, FileTextOutlined, DatabaseOutlined, FileOutlined
} from '@ant-design/icons-vue'

const props = withDefaults(
  defineProps<{ name: string; isDir?: boolean; link?: boolean; size?: 'sm' | 'md' | 'lg' }>(),
  { isDir: false, link: false, size: 'md' }
)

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

const ICONS: Record<string, any> = {
  folder: FolderFilled,
  link: LinkOutlined,
  image: FileImageOutlined,
  archive: FileZipOutlined,
  pdf: FilePdfOutlined,
  word: FileWordOutlined,
  excel: FileExcelOutlined,
  ppt: FilePptOutlined,
  markdown: FileMarkdownOutlined,
  code: CodeOutlined,
  text: FileTextOutlined,
  db: DatabaseOutlined,
  file: FileOutlined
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

const icon = computed(() => ICONS[kind.value] || FileOutlined)
</script>

<style scoped>
.fx-ico { display: inline-grid; place-items: center; flex: 0 0 auto; line-height: 1; }
.fx-ico--sm { font-size: 14px; }
.fx-ico--md { font-size: 18px; }
.fx-ico--lg { font-size: 34px; }
.fx-ico--folder { color: var(--wm-p-amber); }
.fx-ico--link { color: var(--wm-p-cyan); }
.fx-ico--image { color: var(--wm-p-green); }
.fx-ico--archive { color: var(--wm-p-orange); }
.fx-ico--pdf { color: var(--wm-p-red); }
.fx-ico--word { color: var(--wm-p-blue); }
.fx-ico--excel { color: var(--wm-p-green); }
.fx-ico--ppt { color: var(--wm-p-orange); }
.fx-ico--markdown { color: var(--wm-ink-2); }
.fx-ico--code { color: var(--wm-p-violet); }
.fx-ico--text { color: var(--wm-ink-2); }
.fx-ico--db { color: var(--wm-p-indigo); }
.fx-ico--file { color: var(--wm-ink-3); }
</style>
