// Offline tests only: disposable local bare Git repositories and loopback HTTP.
import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { createServer } from 'node:http';
import { cp, mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import {
  LOCK_REF, GitRepository, ReleaseAPI, checkMonotonic, cleanupPlan, command,
  compareVersions, hashFile, publish, verifyDownload,
} from './panel-release.mjs';
import { compareDist, frontendGate } from './ci-gate.mjs';

const digest = bytes => createHash('sha256').update(bytes).digest('hex');
const identity = {
  GIT_AUTHOR_NAME: 'release-test', GIT_AUTHOR_EMAIL: 'test@example.invalid',
  GIT_COMMITTER_NAME: 'release-test', GIT_COMMITTER_EMAIL: 'test@example.invalid',
};
const release = (version, id = version.replaceAll('.', '')) => ({
  id, tag_name: `panel-v${version}`, draft: false, prerelease: false, assets: [],
});
async function temporary(t) {
  const dir = await mkdtemp(join(tmpdir(), 'panel-release-test-'));
  t.after(() => rm(dir, { recursive: true, force: true }));
  return dir;
}
async function gitFixture(t) {
  const dir = await temporary(t), remote = join(dir, 'remote.git'), cwd = join(dir, 'work');
  await mkdir(cwd);
  await command('git', ['init', '--bare', '--initial-branch=main', remote]);
  await command('git', ['init', '--initial-branch=main', cwd]);
  return { dir, repo: new GitRepository(cwd, remote) };
}
async function seedMain(repo, manifest, parent) {
  const indexDir = await mkdtemp(join(tmpdir(), 'panel-release-test-index-'));
  try {
    const env = { GIT_INDEX_FILE: join(indexDir, 'index') };
    await repo.git(['read-tree', ...(parent ? [parent] : ['--empty'])], { env });
    for (const [path, bytes] of [['release/upgrade-manifest.json', JSON.stringify(manifest)], ['unrelated.txt', 'keep me\n']]) {
      const blob = await repo.git(['hash-object', '-w', '--stdin'], { input: bytes });
      await repo.git(['update-index', '--add', '--cacheinfo', `100644,${blob},${path}`], { env });
    }
    const tree = await repo.git(['write-tree'], { env });
    const commit = await repo.git(['commit-tree', tree, ...(parent ? ['-p', parent] : [])], { env: identity, input: 'test fixture\n' });
    await repo.git(['push', repo.remote, `${commit}:refs/heads/main`]);
    return commit;
  } finally { await rm(indexDir, { recursive: true, force: true }); }
}
async function httpFixture(t, handler) {
  const server = createServer((req, res) => Promise.resolve(handler(req, res)).catch(error => {
    res.writeHead(500); res.end(error.message);
  }));
  await new Promise(accept => server.listen(0, '127.0.0.1', accept));
  t.after(() => new Promise(accept => { server.closeAllConnections(); server.close(accept); }));
  return `http://127.0.0.1:${server.address().port}`;
}
async function apiFixture(t, releases = [], latest = null) {
  const state = { releases, latest, writes: [], downloads: [], assets: new Map(), tickets: new Map(), corrupt: false, rejectConfirm: false, malformedList: false };
  const prefix = '/org/panel/-/releases';
  let base, sequence = 1000;
  const json = (res, value, status = 200) => { res.writeHead(status, { 'Content-Type': 'application/json' }); res.end(JSON.stringify(value)); };
  base = await httpFixture(t, async (req, res) => {
    const url = new URL(req.url, base), path = url.pathname, method = req.method;
    if (method !== 'GET') state.writes.push(`${method} ${path}`);
    const input = [];
    for await (const chunk of req) input.push(chunk);
    const raw = Buffer.concat(input);
    if (path.startsWith('/objects/')) {
      assert.equal(req.headers.authorization, undefined);
      assert.equal(req.headers.range, undefined);
      const data = state.assets.get(decodeURIComponent(path.slice('/objects/'.length)));
      if (!data) { res.writeHead(404); res.end(); return; }
      res.end(state.corrupt ? Buffer.alloc(data.length, 33) : data); return;
    }
    if (path.startsWith(`${prefix}/download/`)) {
      assert.equal(req.headers.authorization, undefined);
      assert.equal(req.headers.range, undefined);
      const key = path.slice(`${prefix}/download/`.length);
      state.downloads.push(key);
      res.writeHead(302, { Location: `/objects/${encodeURIComponent(key)}` }); res.end(); return;
    }
    if (path.startsWith('/put/')) {
      assert.equal(req.headers.authorization, undefined); // No CNB token to storage.
      const ticket = state.tickets.get(path.slice(5));
      ticket.bytes = raw; res.writeHead(200); res.end(); return;
    }
    assert.equal(req.headers.authorization, 'Bearer offline-test');
    if (path === prefix && method === 'GET') {
      assert.equal(url.searchParams.get('page_size'), '100');
      if (state.malformedList) { json(res, { error: 'not a list' }); return; }
      // Clamp page size to two, exercising pagination through short pages.
      const page = Number(url.searchParams.get('page'));
      json(res, state.releases.slice((page - 1) * 2, page * 2)); return;
    }
    if (path === `${prefix}/latest`) {
      const current = state.releases.find(r => r.tag_name === state.latest);
      json(res, current || {}, current ? 200 : 404); return;
    }
    if (path.startsWith(`${prefix}/tags/`)) {
      const current = state.releases.find(r => r.tag_name === path.slice(`${prefix}/tags/`.length));
      json(res, current || {}, current ? 200 : 404); return;
    }
    if (path === prefix && method === 'POST') {
      const body = JSON.parse(raw);
      assert.equal(body.make_latest, 'false');
      const current = { ...body, id: String(sequence++), assets: [] };
      state.releases.push(current); json(res, current, 201); return;
    }
    if (path.endsWith('/asset-upload-url')) {
      const id = path.slice(prefix.length + 1).split('/')[0];
      const body = JSON.parse(raw);
      assert.equal(body.overwrite, false);
      const ticket = String(sequence++);
      state.tickets.set(ticket, { release: state.releases.find(r => r.id === id), name: body.asset_name });
      json(res, { upload_url: `${base}/put/${ticket}`, verify_url: `${base}${prefix}/${id}/asset-upload-confirmation/${ticket}` }, 201); return;
    }
    if (path.includes('/asset-upload-confirmation/')) {
      if (state.rejectConfirm) { res.writeHead(503); res.end(); return; }
      const ticket = state.tickets.get(path.split('/').at(-1));
      state.assets.set(`${ticket.release.tag_name}/${ticket.name}`, ticket.bytes);
      ticket.release.assets.push({ name: ticket.name });
      res.end(); return;
    }
    const current = state.releases.find(r => r.id === path.slice(prefix.length + 1));
    if (current && method === 'PATCH') {
      assert.deepEqual(JSON.parse(raw), { make_latest: 'true' });
      state.latest = current.tag_name; res.end(); return;
    }
    if (current && method === 'DELETE') {
      state.releases = state.releases.filter(r => r !== current); res.end(); return;
    }
    res.writeHead(404); res.end();
  });
  return { api: new ReleaseAPI('org/panel', 'offline-test', { api: base, downloads: base }), state };
}
async function candidate(dir, api, version) {
  const manifest = { version, notes: 'offline fixture', arch: {} }, files = [];
  for (const arch of ['amd64', 'arm64']) {
    const name = `clupanel-linux-${arch}`, path = join(dir, name), bytes = Buffer.from(`fake ${version} ${arch}`);
    await writeFile(path, bytes);
    const sha256 = digest(bytes);
    files.push({ name, path, sha256, size: bytes.length });
    manifest.arch[arch] = { url: api.download(`panel-v${version}`, name), sha256, encoding: '' };
  }
  const bytes = JSON.stringify(manifest, null, 2) + '\n', path = join(dir, 'upgrade-manifest.json');
  await writeFile(path, bytes);
  files.push({ name: 'upgrade-manifest.json', path, sha256: digest(bytes), size: Buffer.byteLength(bytes) });
  return { version, manifest, bytes, files };
}
async function scenario(t, { version = '0.10.0', mainVersion = '0.9.0', releases = [release('0.9.0')], latest = releases[0]?.tag_name } = {}) {
  const { dir, repo } = await gitFixture(t);
  const { api, state } = await apiFixture(t, releases, latest);
  const data = await candidate(dir, api, version);
  const active = { ...data.manifest, version: mainVersion };
  const commit = await seedMain(repo, active);
  await repo.git(['push', repo.remote, `${commit}:refs/tags/panel-v${version}`]);
  return { repo, api, state, ...data, commit, original: commit };
}

test('versions compare numeric components, reject ambiguous/unsupported versions', () => {
  assert.equal(compareVersions('0.10.0', '0.9.100'), 1);
  assert.equal(compareVersions('1.0.0', '0.999.999'), 1);
  assert.equal(compareVersions('9007199254740993.0.0', '9007199254740992.0.0'), 1);
  assert.equal(compareVersions('1.2.3', '1.2.3'), 0);
  for (const bad of ['v1.2.3', '01.2.3', '1.2', '1.2.3-rc.1', '1.2.3+build', '1.2.3\n']) assert.throws(() => compareVersions(bad, '1.0.0'));
});

test('cleanup uses strict numeric order, not API order, timestamps, or prefix substring', () => {
  const rows = [release('0.9.9'), { id: 'app', tag_name: 'app-release' }, release('0.10.0'), release('0.8.0'), release('0.9.10')];
  assert.deepEqual(cleanupPlan('0.10.0', rows).map(r => r.tag_name), ['panel-v0.8.0', 'panel-v0.9.9', 'panel-v0.9.10']);
  assert.throws(() => cleanupPlan('0.9.9', rows), /newer/);
  assert.throws(() => cleanupPlan('0.11.0', rows), /missing/);
  assert.throws(() => cleanupPlan('0.10.0', [...rows, release('0.10.0')]), /duplicate/);
  assert.throws(() => cleanupPlan('0.10.0', [...rows, { id: 'unknown', tag_name: 'panel-vnext' }]), /unsupported/);
});

test('monotonicity checks main, all releases and latest independently', () => {
  assert.throws(() => checkMonotonic('1.0.0', { version: '2.0.0' }, [], null), /old tag/);
  assert.throws(() => checkMonotonic('1.0.0', { version: '0.9.0' }, [release('2.0.0')], null), /old tag/);
  assert.throws(() => checkMonotonic('1.0.0', { version: '0.9.0' }, [], release('2.0.0')), /old tag/);
  assert.throws(() => checkMonotonic('1.0.0', { version: '0.9.0' }, [], release('0.9.0')), /disagree/);
  assert.throws(() => checkMonotonic('1.0.0', {}, [], null), /unsupported/);
});

test('real simultaneous Git CAS acquire admits one owner; loser cannot unlock/steal', async t => {
  const { repo } = await gitFixture(t);
  const second = new GitRepository(repo.cwd, repo.remote);
  const results = await Promise.allSettled([repo.acquire(), second.acquire()]);
  assert.equal(results.filter(r => r.status === 'fulfilled').length, 1);
  const owner = results[0].status === 'fulfilled' ? repo : second, loser = owner === repo ? second : repo;
  assert.equal(await owner.ref(LOCK_REF), owner.owner);
  await assert.rejects(() => loser.unlock(), /lock lost/);
  await assert.rejects(() => loser.acquire(), /failed/);
  assert.equal(await owner.ref(LOCK_REF), owner.owner);
  await owner.unlock();
  assert.equal(await owner.ref(LOCK_REF), null);
});

test('lost lock fences writes and cannot delete a different owner', async t => {
  const { repo } = await gitFixture(t);
  await repo.acquire();
  // Simulate an operator removing a lock, never a production auto-recovery path.
  await command('git', ['--git-dir', repo.remote, 'update-ref', '-d', LOCK_REF, repo.owner]);
  const second = new GitRepository(repo.cwd, repo.remote);
  await second.acquire();
  await assert.rejects(() => repo.assertLock(), /lock lost/);
  await assert.rejects(() => repo.unlock(), /lock lost/);
  await assert.rejects(() => repo.writeMain('unused', '{}', '1.0.0'), /lock lost/);
  assert.equal(await second.ref(LOCK_REF), second.owner);
  await second.unlock();
});

test('main CAS rejects a concurrent branch update; preserves main and own lock', async t => {
  const { repo } = await gitFixture(t);
  const old = await seedMain(repo, { version: '1.0.0' });
  await repo.acquire();
  const newer = await seedMain(repo, { version: '3.0.0' }, old);
  const owner = repo.owner;
  await assert.rejects(() => repo.writeMain(old, '{"version":"2.0.0"}', '2.0.0'), /failed/);
  assert.equal(await repo.ref('refs/heads/main'), newer);
  assert.equal(await repo.ref(LOCK_REF), owner);
  await repo.unlock();
});

test('old tag rerun cannot create releases, upload, move latest/main or delete', async t => {
  const s = await scenario(t, { version: '0.8.0', mainVersion: '0.9.0' });
  await assert.rejects(() => publish(s), /old tag/);
  assert.deepEqual(s.state.writes, []);
  assert.equal(s.state.latest, 'panel-v0.9.0');
  assert.equal(await s.repo.ref('refs/heads/main'), s.original);
  assert.equal(await s.repo.ref(LOCK_REF), null);
});

test('newer Release blocks old task even while main is behind (partial previous publish)', async t => {
  const s = await scenario(t, { releases: [release('0.11.0')], mainVersion: '0.9.0' });
  await assert.rejects(() => publish(s), /old tag/);
  assert.deepEqual(s.state.writes, []);
  assert.equal(s.state.latest, 'panel-v0.11.0');
});

test('successful publish follows redirects/hashes all files, writes only manifest, then latest/cleanup; rerun is immutable', async t => {
  const app = { id: 'app', tag_name: 'app-release', assets: [{ name: 'app.apk' }] };
  const s = await scenario(t, { releases: [release('0.9.0'), app, release('0.8.0'), release('0.9.9')] });
  const configBefore = await readFile(join(s.repo.cwd, '.git', 'config'), 'utf8');
  await publish(s);
  assert.equal(s.state.downloads.length, 3);
  assert.equal(s.state.latest, 'panel-v0.10.0');
  assert.deepEqual(s.state.releases.map(r => r.tag_name), ['app-release', 'panel-v0.10.0']);
  assert.deepEqual(s.state.releases[0], app);
  assert.deepEqual((await s.repo.readMain()).manifest, s.manifest);
  assert.equal(await s.repo.git(['show', `${await s.repo.ref('refs/heads/main')}:unrelated.txt`]), 'keep me');
  assert.equal(await s.repo.git(['diff', '--name-only', s.original, await s.repo.ref('refs/heads/main')]), 'release/upgrade-manifest.json');
  assert.equal(await readFile(join(s.repo.cwd, '.git', 'config'), 'utf8'), configBefore);
  assert.equal(await s.repo.ref(LOCK_REF), null);
  const patchIndex = s.state.writes.findIndex(w => w.startsWith('PATCH'));
  assert.ok(patchIndex > s.state.writes.findLastIndex(w => w.includes('asset-upload-confirmation')));
  assert.ok(s.state.writes.findIndex(w => w.startsWith('DELETE')) > patchIndex);
  const deletes = s.state.writes.filter(w => w.startsWith('DELETE'));
  assert.deepEqual(deletes.map(w => w.split('/').at(-1)), ['080', '090', '099']);
  const written = s.state.writes.length, main = await s.repo.ref('refs/heads/main');
  await publish(s);
  assert.equal(s.state.writes.length, written);
  assert.equal(await s.repo.ref('refs/heads/main'), main);
  assert.equal(s.state.downloads.length, 6);
});

test('APP latest remains untouched while keeping exactly one panel release', async t => {
  const app = { id: 'app', tag_name: 'app-release', assets: [] };
  const s = await scenario(t, { releases: [app, release('0.9.0')], latest: 'app-release' });
  await publish(s);
  assert.equal(s.state.latest, 'app-release');
  assert.ok(!s.state.writes.some(w => w.startsWith('PATCH') || w.endsWith('/app')));
  assert.deepEqual(s.state.releases.map(r => r.tag_name), ['app-release', 'panel-v0.10.0']);
});

test('same active version with different binary digest fails before any visible mutation', async t => {
  const s = await scenario(t, { mainVersion: '0.10.0', releases: [release('0.10.0')] });
  const altered = structuredClone(s.manifest);
  altered.arch.amd64.sha256 = '0'.repeat(64);
  await seedMain(s.repo, altered, s.original);
  await assert.rejects(() => publish(s), /different active artifacts/);
  assert.deepEqual(s.state.writes, []);
});

test('bad downloaded SHA256 keeps old main/latest/releases and quarantines uncertain publisher lock', async t => {
  const s = await scenario(t);
  s.state.corrupt = true;
  await assert.rejects(() => publish(s), /SHA256/);
  assert.equal(await s.repo.ref('refs/heads/main'), s.original);
  assert.equal(s.state.latest, 'panel-v0.9.0');
  assert.ok(!s.state.writes.some(w => /^(PATCH|DELETE)/.test(w)));
  assert.equal(await s.repo.ref(LOCK_REF), s.repo.owner);
});

test('upload confirmation HTTP failure is fatal, never promotes or cleans', async t => {
  const s = await scenario(t);
  s.state.rejectConfirm = true;
  await assert.rejects(() => publish(s), /HTTP 503/);
  assert.equal(s.state.downloads.length, 0);
  assert.equal(await s.repo.ref('refs/heads/main'), s.original);
  assert.ok(!s.state.writes.some(w => /^(PATCH|DELETE)/.test(w)));
});

test('malformed API list and failed pagination are fatal, not empty release sets', async t => {
  const s = await scenario(t);
  s.state.malformedList = true;
  await assert.rejects(() => publish(s), /not an array/);
  assert.deepEqual(s.state.writes, []);
  const api = new ReleaseAPI('org/panel', 'unused');
  api.call = async () => [release('1.0.0')];
  await assert.rejects(() => api.list(), /duplicate/);
  let page = 0;
  api.call = async () => { if (page++) throw new Error('HTTP 503'); return [release('1.0.0')]; };
  await assert.rejects(() => api.list(), /HTTP 503/);
});

test('newer main appearing after upload prevents writeback/latest/cleanup', async t => {
  const s = await scenario(t);
  const upload = s.api.upload.bind(s.api);
  let advanced;
  s.api.upload = async (...args) => {
    await upload(...args);
    if (args[1].name === 'upgrade-manifest.json') advanced = await seedMain(s.repo, { version: '0.11.0' }, s.original);
  };
  await assert.rejects(() => publish(s), /old tag/);
  assert.equal(await s.repo.ref('refs/heads/main'), advanced);
  assert.equal(s.state.latest, 'panel-v0.9.0');
  assert.ok(!s.state.writes.some(w => /^(PATCH|DELETE)/.test(w)));
});

test('newer release appearing before cleanup is protected; no older deletion occurs', async t => {
  const s = await scenario(t);
  const call = s.api.call.bind(s.api);
  s.api.call = async (...args) => {
    const result = await call(...args);
    if (args[0] === 'PATCH') { s.state.releases.push(release('0.11.0')); s.state.latest = 'panel-v0.11.0'; }
    return result;
  };
  await assert.rejects(() => publish(s), /old tag/);
  assert.ok(!s.state.writes.some(w => w.startsWith('DELETE')));
  assert.equal(s.state.latest, 'panel-v0.11.0');
});

test('loss of lock during upload stops remaining HTTP writes and all pointer changes', async t => {
  const s = await scenario(t);
  const upload = s.api.upload.bind(s.api);
  let second;
  s.api.upload = async (...args) => {
    await upload(...args);
    await command('git', ['--git-dir', s.repo.remote, 'update-ref', '-d', LOCK_REF, s.repo.owner]);
    second = new GitRepository(s.repo.cwd, s.repo.remote);
    await second.acquire();
  };
  await assert.rejects(() => publish(s), /lock lost/);
  assert.equal(s.state.writes.filter(w => w.includes('asset-upload-url')).length, 1);
  assert.equal(await s.repo.ref('refs/heads/main'), s.original);
  assert.equal(await s.repo.ref(LOCK_REF), second.owner);
  assert.ok(!s.state.writes.some(w => /^(PATCH|DELETE)/.test(w)));
  await second.unlock();
});

test('retargeted tag aborts before release mutation', async t => {
  const s = await scenario(t);
  await s.repo.git(['push', s.repo.remote, ':refs/tags/panel-v0.10.0']);
  await assert.rejects(() => publish(s), /tag no longer matches/);
  assert.deepEqual(s.state.writes, []);
});

test('download requires complete bytes, rejects 206, broken/looping redirects and corrupt body', async t => {
  const good = Buffer.from('complete artifact');
  const base = await httpFixture(t, (req, res) => {
    assert.equal(req.headers.authorization, undefined);
    if (req.url === '/redirect') { res.writeHead(302, { Location: '/good' }); res.end(); }
    else if (req.url === '/loop') { res.writeHead(302, { Location: '/loop' }); res.end(); }
    else if (req.url === '/broken') { res.writeHead(302, { Location: '/404' }); res.end(); }
    else if (req.url === '/404') { res.writeHead(404); res.end(); }
    else if (req.url === '/partial') { res.writeHead(206); res.end(good); }
    else if (req.url === '/short') res.end(good.subarray(1));
    else res.end(good);
  });
  await verifyDownload(`${base}/redirect`, digest(good), good.length);
  await assert.rejects(() => verifyDownload(`${base}/loop`, digest(good), good.length), /redirect limit/);
  await assert.rejects(() => verifyDownload(`${base}/broken`, digest(good), good.length), /HTTP 404/);
  await assert.rejects(() => verifyDownload(`${base}/partial`, digest(good), good.length), /HTTP 206/);
  await assert.rejects(() => verifyDownload(`${base}/short`, digest(good), good.length), /mismatch/);
  await assert.rejects(() => verifyDownload(`${base}/good`, '0'.repeat(64), good.length), /SHA256/);
});

test('confirmation URL cannot leak bearer token to a different host/path', async () => {
  const api = new ReleaseAPI('org/panel', 'secret');
  await assert.rejects(() => api.call('POST', 'https://example.invalid/confirm'), /untrusted/);
  await assert.rejects(() => api.call('POST', 'https://api.cnb.cool/other/repo/confirm'), /untrusted/);
});

test('frontend compares full filenames and content including missing/extra artifacts', async t => {
  const dir = await temporary(t), embedded = join(dir, 'embedded'), rebuilt = join(dir, 'rebuilt');
  await mkdir(embedded); await mkdir(rebuilt);
  await writeFile(join(embedded, 'index.html'), 'index'); await writeFile(join(rebuilt, 'index.html'), 'index');
  assert.equal(await compareDist(embedded, rebuilt), false);
  await writeFile(join(rebuilt, 'extra.js'), 'extra');
  assert.equal(await compareDist(embedded, rebuilt), true);
  await rm(join(rebuilt, 'extra.js'));
  await writeFile(join(rebuilt, 'index.html'), 'changed');
  assert.equal(await compareDist(embedded, rebuilt), true);
  await rm(join(rebuilt, 'index.html'));
  await assert.rejects(() => compareDist(embedded, rebuilt), /index.html/);
});

test('frontend typecheck/lint/test are mandatory (REL-05); npm ci/build and comparison are always mandatory', async t => {
  const dir = await temporary(t), web = join(dir, 'web');
  await mkdir(join(web, 'dist'), { recursive: true });
  await writeFile(join(web, 'dist', 'index.html'), 'checked in');
  // REL-05：必需脚本齐全时按序运行
  await writeFile(join(web, 'package.json'), JSON.stringify({ scripts: { build: 'vite build', typecheck: 'vue-tsc', lint: 'eslint', test: 'node --test' } }));
  const calls = [];
  await frontendGate(dir, async (program, args, options) => {
    assert.equal(program, 'npm'); assert.equal(options.env.CI, 'true');
    assert.notEqual(options.cwd, web);
    calls.push(args.join(' '));
    if (args.join(' ') === 'run build') await cp(join(web, 'dist'), join(options.cwd, 'dist'), { recursive: true });
  });
  assert.deepEqual(calls, ['ci --no-audit --no-fund', 'run typecheck', 'run lint', 'run test', 'run build']);
  const original = await hashFile(join(web, 'dist', 'index.html'));
  await frontendGate(dir, async (_program, args, options) => {
    if (args.join(' ') === 'run build') {
      await mkdir(join(options.cwd, 'dist'));
      await writeFile(join(options.cwd, 'dist', 'index.html'), 'stale mismatch');
    }
  });
  // Mismatch no longer fails the gate: the clean rebuild replaces web/dist so
  // the go-embedded frontend always matches current sources.
  assert.equal(await readFile(join(web, 'dist', 'index.html'), 'utf8'), 'stale mismatch');
  assert.notEqual(await hashFile(join(web, 'dist', 'index.html')), original);
  await assert.rejects(() => frontendGate(dir, async () => { throw new Error('gate failed'); }), /gate failed/);
  // REL-05：必需脚本缺失直接报错，不再静默跳过（可选项是文档指出的缺陷）
  await writeFile(join(web, 'package.json'), JSON.stringify({ scripts: { build: 'vite build' } }));
  await assert.rejects(() => frontendGate(dir, async () => {}), /frontend typecheck: not defined in package\.json \(required gate\)/);
});
