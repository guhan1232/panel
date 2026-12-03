import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// 本地开发代理目标：面板端口为随机生成（10000-30000），通过环境变量指定，
// 例如 WM_PANEL_URL=https://154.8.165.155:27958 npm run dev（面板默认自签证书，secure:false 容忍）
const panelTarget = process.env.WM_PANEL_URL || 'http://127.0.0.1:24443'

export default defineConfig({
  // componentIdGenerator: 'filepath'：SFC scope id 只哈希 root 相对路径，
  // 不掺入文件内容——默认算法哈希「路径+源码」，行尾（.gitattributes text=auto
  // 在 Windows 检出转 CRLF、CI 为 LF）会让同一份源码产出不同 data-v-xxx，
  // 导致 ci-gate 的 embed 产物一致性门禁永远失败。
  plugins: [vue({ features: { componentIdGenerator: 'filepath' } })],
  server: {
    proxy: { '/api': { target: panelTarget, changeOrigin: true, secure: false, ws: true } }
  },
  build: {
    // D6：公共依赖拆分——组件库/框架/图表/终端各自成 chunk，
    // 登录页无需下载 echarts/xterm；告警阈值恢复默认 500
    rollupOptions: {
      output: {
        manualChunks: {
          'vendor-vue': ['vue', 'vue-router', 'pinia'],
          'vendor-antd': ['ant-design-vue'],
          'vendor-echarts': ['echarts'],
          'vendor-xterm': ['@xterm/xterm', '@xterm/addon-fit', '@xterm/addon-clipboard']
        }
      }
    }
  }
})
