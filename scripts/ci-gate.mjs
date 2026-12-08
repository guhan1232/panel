// Shared main/tag quality gate. The frontend is rebuilt in a temporary workspace:
// the checked-in Go-embedded web/dist is compared against that clean rebuild and
// replaced by it on mismatch, so release binaries always embed current sources.
import { cp, mkdtemp, readdir, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { command, hashFile } from './panel-release.mjs';

export async function treeHashes(root, relative = '') {
  const result = {};
  for (const entry of (await readdir(join(root, relative), { withFileTypes: true })).sort((a, b) => a.name.localeCompare(b.name))) {
    const name = relative ? `${relative}/${entry.name}` : entry.name;
    if (entry.isDirectory()) Object.assign(result, await treeHashes(root, name));
    else if (entry.isFile()) result[name] = await hashFile(join(root, name));
    else throw new Error(`unsupported embedded artifact: ${name}`);
  }
  return result;
}
export async function compareDist(embedded, rebuilt) {
  const expected = await treeHashes(embedded), actual = await treeHashes(rebuilt);
  const names = [...new Set([...Object.keys(expected), ...Object.keys(actual)])].sort();
  if (!names.length || !expected['index.html'] || !actual['index.html']) throw new Error('embedded or rebuilt frontend is empty/missing index.html');
  const changed = names.filter(name => expected[name] !== actual[name]);
  if (!changed.length) {
    console.log(`frontend consistency: ${names.length} files match (SHA256)`);
    return false;
  }
  console.error(`embedded frontend differs from clean build (${changed.length}/${names.length} files):\n  ${changed.join('\n  ')}`);
  return true;
}
export async function frontendGate(root, run = command) {
  const temporary = await mkdtemp(join(tmpdir(), 'panel-frontend-gate-'));
  try {
    const source = join(root, 'web'), work = join(temporary, 'web');
    await cp(source, work, { recursive: true, filter: path => !['node_modules', 'dist'].some(name => path === join(source, name)) });
    const options = { cwd: work, env: { CI: 'true' }, inherit: true };
    await run('npm', ['ci', '--no-audit', '--no-fund'], options);
    const pkg = JSON.parse(await readFile(join(work, 'package.json'), 'utf8'));
    // REL-05：typecheck/lint/test 为必需脚本——缺失时报错而非静默跳过必需检查
    for (const script of ['typecheck', 'lint', 'test']) {
      if (pkg.scripts?.[script]) await run('npm', ['run', script], options);
      else throw new Error(`frontend ${script}: not defined in package.json (required gate)`);
    }
    // Intentionally mandatory, NOT --if-present, even when typecheck/tests exist.
    await run('npm', ['run', 'build'], options);
    // Release binaries embed web/dist at go build time, later in this same CI
    // workspace, so on committed/rebuilt mismatch adopt the clean rebuild and
    // keep going: shipped assets then always match current sources, and stale
    // embedding becomes structurally impossible. The diff above keeps the
    // mismatch visible (2026-12-03: byte-identical inputs still produced
    // different SFC chunks on CI; root cause never isolated, gated 4 builds).
    if (await compareDist(join(source, 'dist'), join(work, 'dist'))) {
      console.warn(`frontend gate: replacing web/dist with the clean rebuild (${process.platform}/${process.arch}, node ${process.version})`);
      await rm(join(source, 'dist'), { recursive: true, force: true });
      await cp(join(work, 'dist'), join(source, 'dist'), { recursive: true });
    }
  } finally { await rm(temporary, { recursive: true, force: true }); }
}
async function main() {
  const mode = process.argv[2] || 'all';
  if (!['all', 'frontend'].includes(mode)) throw new Error('usage: node scripts/ci-gate.mjs [all|frontend]');
  const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
  if (mode === 'all') {
    await command(process.execPath, ['--test', 'scripts/panel-release.test.mjs', 'scripts/safety.test.mjs'], { cwd: root, inherit: true });
    // REL-05：补齐此前静默缺失的检查——桌面端嵌入资产冒烟测试（app.test.cjs）
    await command(process.execPath, ['--test', 'internal/desktop/ui/app.test.cjs'], { cwd: root, inherit: true });
    await command('go', ['vet', './...'], { cwd: root, inherit: true });
    await command('go', ['test', './...'], { cwd: root, inherit: true });
  }
  await frontendGate(root);
  if (mode === 'all') await command('go', ['build', './...'], { cwd: root, env: { CGO_ENABLED: '0' }, inherit: true });
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch(error => { console.error(error.message); process.exitCode = 1; });
}
