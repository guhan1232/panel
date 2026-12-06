# AGENTS.md

## 层序圣律（勿动 · 全局失效级陷阱）

`web/index.html` 头部的内联 `<style>@layer theme, base, components, utilities;</style>`、`web/src/styles/theme.css` 与 `web/src/components/kit/kit.css` 顶部的同名裸 `@layer` 声明，三者共同锁定 CSS 层序（theme < base < components < utilities）。

**除非整体重构项目的样式体系，禁止删除、移动、改名或"合并"这三处声明中的任何一处。**

原因（详见 web/index.html 内注释）：Tailwind v4 编译器会从产物中剥掉裸 `@layer` 声明，且生产构建把 CSS 按 chunk 拆成多个文件——kit.css（components 层）永远是文档里第一个 `<link>`。没有 index.html 里的内联声明，层序会变成 base > components，preflight 的 `* { padding: 0 }` 反杀全部组件的 `padding-inline`/`padding-block`：全站按钮/输入框/下拉/表格文字贴边被裁、首字符被切（v0.42.99 修复的全站裁字根因）。dev 模式靠 main.tsx 先 import theme.css 保序，是同一约束的另一端。

改动 CSS 加载顺序、合并样式文件或升级 Tailwind/HeroUI 前，先读完 `web/index.html` 的注释，并在构建产物上实测：任选 `.select__trigger`、`table tbody td`、`.list-box-item`，computed `padding-inline` 必须非 0。
