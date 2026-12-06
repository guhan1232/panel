import { defineConfig } from 'vite'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'

// 本地开发代理目标：面板端口为随机生成（10000-30000），通过环境变量指定，
// 例如 WM_PANEL_URL=https://154.8.165.155:27958 npm run dev（面板默认自签证书，secure:false 容忍）
const panelTarget = process.env.WM_PANEL_URL || 'http://127.0.0.1:24443'

export default defineConfig({
  plugins: [react({ include: /\.tsx$/ }), tailwindcss()],
  server: {
    // /s/<entrance> 必须一并代理：安全入口 Cookie（wm_entrance）由后端 HandleEntrance
    // 下发（HttpOnly），vite 吞掉该路径会导致 dev 下所有 /api 被 EntranceRequired 拦截，
    // 表现为登录页验证码永远转圈。localhost 属受信来源，后端附加的 Secure 标志可正常落 Cookie。
    proxy: {
      '/api': { target: panelTarget, changeOrigin: true, secure: false, ws: true },
      // 必须用 ^/s/ 正则而非 '/s' 前缀：前缀写法会误伤 /src/**（vite proxy 是前缀匹配），
      // 导致 main.tsx 等模块被代理到后端返回 text/html，dev 页面整体白屏
      '^/s/': { target: panelTarget, changeOrigin: true, secure: false }
    }
  },
  build: {
    // 字体禁止内联为 data: URI：CSP font-src 'self' 不放行 data:，默认 <4KB 内联
    // 会把 JetBrains Mono 的 cyrillic-ext/vietnamese 小子集变成 data: 并被浏览器拒绝
    assetsInlineLimit: (filePath) => /\.(woff2?|ttf|otf|eot)$/i.test(filePath) ? false : undefined,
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
