import js from '@eslint/js'
import tseslint from 'typescript-eslint'
import reactHooks from 'eslint-plugin-react-hooks'

const reactFiles = [
  'src/app/**/*.{ts,tsx}',
  'src/pages/**/*.{ts,tsx}',
  'src/feedback/**/*.{ts,tsx}',
  'src/components/**/*.{ts,tsx}',
  'tests/react/**/*.{ts,tsx}'
]

export default tseslint.config(
  {
    ignores: [
      'dist/**',
      'node_modules/**'
    ]
  },
  { files: ['**/*.{js,mjs,cjs}'], ...js.configs.recommended },
  {
    files: ['scripts/**/*.mjs'],
    languageOptions: {
      globals: { console: 'readonly', process: 'readonly' }
    }
  },
  ...tseslint.configs.recommended.map((config) => ({ ...config, files: reactFiles })),
  {
    files: reactFiles,
    plugins: { 'react-hooks': reactHooks },
    rules: {
      ...reactHooks.configs.recommended.rules,
      '@typescript-eslint/no-explicit-any': 'off'
    }
  }
)
