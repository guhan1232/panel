// Shared main/tag quality gate. The frontend is rebuilt in a temporary workspace:
// never silently replace the checked-in Go-embedded web/dist when it is stale.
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
  if (!names.length || !expected['index.html']) throw new Error('embedded frontend is empty/missing index.html');
  const changed = names.filter(name => expected[name] !== actual[name]);
  if (changed.length) throw new Error(`embedded frontend differs from clean build: ${changed.join(', ')}`);
  console.log(`frontend consistency: ${names.length} files match (SHA256)`);
}
export async function frontendGate(root, run = command) {
  const temporary = await mkdtemp(join(tmpdir(), 'panel-frontend-gate-'));
  try {
    const source = join(root, 'web'), work = join(temporary, 'web');
    await cp(source, work, { recursive: true, filter: path => !['node_modules', 'dist'].some(name => path === join(source, name)) });
    const options = { cwd: work, env: { CI: 'true' }, inherit: true };
    await run('npm', ['ci', '--no-audit', '--no-fund'], options);
    const pkg = JSON.parse(await readFile(join(work, 'package.json'), 'utf8'));
    for (const script of ['typecheck', 'test']) {
      if (pkg.scripts?.[script]) await run('npm', ['run', script], options);
      else console.log(`frontend ${script}: not defined; optional gate skipped`);
    }
    // Intentionally mandatory, NOT --if-present, even when typecheck/tests exist.
    await run('npm', ['run', 'build'], options);
    await compareDist(join(source, 'dist'), join(work, 'dist'));
  } finally { await rm(temporary, { recursive: true, force: true }); }
}
async function main() {
  const mode = process.argv[2] || 'all';
  if (!['all', 'frontend'].includes(mode)) throw new Error('usage: node scripts/ci-gate.mjs [all|frontend]');
  const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
  if (mode === 'all') {
    await command(process.execPath, ['--test', 'scripts/panel-release.test.mjs'], { cwd: root, inherit: true });
    await command('go', ['vet', './...'], { cwd: root, inherit: true });
    await command('go', ['test', './...'], { cwd: root, inherit: true });
  }
  await frontendGate(root);
  if (mode === 'all') await command('go', ['build', './...'], { cwd: root, env: { CGO_ENABLED: '0' }, inherit: true });
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch(error => { console.error(error.message); process.exitCode = 1; });
}
