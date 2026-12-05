import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react({ include: /\.tsx$/ })],
  test: {
    environment: 'happy-dom',
    include: ['tests/react/**/*.test.{ts,tsx}'],
    setupFiles: ['tests/react/setup.ts'],
    restoreMocks: true
  }
})
