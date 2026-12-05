import { defineConfig } from 'vite'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'

// 本地开发代理目标：面板端口为随机生成（10000-30000），通过环境变量指定，
// 例如 WM_PANEL_URL=https://154.8.165.155:27958 npm run dev（面板默认自签证书，secure:false 容忍）
const panelTarget = process.env.WM_PANEL_URL || 'http://127.0.0.1:24443'

export default defineConfig({
  plugins: [react({ include: /\.tsx$/ }), tailwindcss()],
  server: {
    proxy: { '/api': { target: panelTarget, changeOrigin: true, secure: false, ws: true } }
  },
  build: {
    // D6：公共依赖拆分——框架/图表/终端各自成 chunk，
    // 登录页无需下载 echarts/xterm；告警阈值恢复默认 500
    rollupOptions: {
      output: {
        codeSplitting: {
          groups: [
            {
              name: 'vendor-react',
              test: /node_modules\/(?:react|react-dom|react-router|scheduler|@heroui|react-aria|react-aria-components|react-stately|react-types|@react-aria|@react-stately|@react-types|@internationalized|lucide-react|qrcode\.react)\//
            },
            { name: 'vendor-echarts', test: /node_modules\/(?:echarts|zrender)\// },
            { name: 'vendor-xterm', test: /node_modules\/@xterm\// }
          ]
        }
      }
    }
  }
})
