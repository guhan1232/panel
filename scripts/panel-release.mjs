// CNB API contract: https://api.cnb.cool/swagger.json (checked 2026-12-03).
// No CNB-specific concurrency keyword: every publisher must use this Git CAS lock.
// No TTL/stealing. A killed or uncertain writer leaves its lock for manual review;
// stop the owning job and inspect remote state before an operator removes that ref.
import { spawn } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { createReadStream } from 'node:fs';
import { mkdtemp, mkdir, rm, stat, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

// REL-08：发布保留锁 fail-closed（不自动抢锁）是正确行为；锁异常人工恢复 runbook：
//   1. 核验：git ls-remote origin refs/heads/ci-panel-release-lock 确认锁仍在；
//      检查 origin/main 的 release/upgrade-manifest.json 版本与期望发布是否一致
//      （manifest 已回写=发布实质完成，锁是残留；未回写=发布中断）。
//   2. 残留清理：确认对应 tag 的 Release/双架构资产已存在且可下载后，人工
//      git push origin --delete refs/heads/ci-panel-release-lock 释放锁；
//      资产不完整则删除 tag 重推 CI 重发（不得保留半成品 Release）。
//   3. 回滚目标评估：本仓库策略为「只保留最新一个正式 Release + 本地
//      clupanel.bak-* 备份兜底回滚」，与 install.sh 升级备份链共同满足回滚需求；
//      如需多版本保留须产品决策，不擅自改 cleanup 策略。
//   完成信号：manifest 回写之后还有 latest 指针、旧 Release cleanup 与锁释放
//   三个阶段，「二进制及清单可用」≠「发布全部完成」。
export const LOCK_REF = 'refs/heads/ci-panel-release-lock';
const MAIN_REF = 'refs/heads/main';
const MANIFEST = 'release/upgrade-manifest.json';
// 发版回写提交作者：git@hanyuxin.cn 是 CNB 帐号实名邮箱——平台校验 push 提交
// email 必须已注册，改任意未注册邮箱会被 pre-receive 拒绝（v0.42.185 首发踩坑）。
const identity = {
  GIT_AUTHOR_NAME: 'clupanel', GIT_AUTHOR_EMAIL: 'git@hanyuxin.cn',
  GIT_COMMITTER_NAME: 'clupanel', GIT_COMMITTER_EMAIL: 'git@hanyuxin.cn',
};

export function command(program, args, { cwd, env = {}, input, inherit = false } = {}) {
  return new Promise((accept, reject) => {
    // REL-06：Windows 上 npm 是 npm.cmd——spawn 不解析 .cmd 扩展名（ENOENT），
    // 显式补扩展名；stdout/stderr 聚合加 4MB 总量上限，子进程输出不再无界。
    const resolved = process.platform === 'win32' && ['npm', 'npx', 'node'].includes(program) ? `${program}.cmd` : program;
    const child = spawn(resolved, args, {
      cwd, env: { ...process.env, ...env },
      stdio: ['pipe', inherit ? 'inherit' : 'pipe', inherit ? 'inherit' : 'pipe'],
    });
    let out = '', err = '', outFull = false, errFull = false;
    const cap = 4 << 20;
    child.stdout?.on('data', data => {
      if (out.length < cap) { out += data; if (out.length > cap) { out = out.slice(0, cap); outFull = true; } }
    });
    child.stderr?.on('data', data => {
      if (err.length < cap) { err += data; if (err.length > cap) { err = err.slice(0, cap); errFull = true; } }
    });
    child.on('error', reject);
    child.stdin.on('error', () => {}); // Report the process failure, not a secondary EPIPE.
    child.on('close', code => code === 0 ? accept(out.trim()) :
      reject(new Error(`${program} ${args[0]} failed (${code}): ${err.trim()}${errFull ? '\n…[stderr 已截断]' : ''}${outFull ? '\n…[stdout 已截断]' : ''}`)));
    child.stdin.end(input);
  });
}

// Only canonical stable panel-vMAJOR.MINOR.PATCH tags are published. Unknown
// panel versions fail closed rather than being silently treated as older releases.
export function versionParts(version) {
  if (typeof version !== 'string' || version.trim() !== version || !/^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(version)) {
    throw new Error(`unsupported panel version: ${version}`);
  }
  return version.split('.').map(BigInt);
}
export function compareVersions(a, b) {
  const av = versionParts(a), bv = versionParts(b);
  for (let i = 0; i < 3; i++) if (av[i] !== bv[i]) return av[i] < bv[i] ? -1 : 1;
  return 0;
}
function panelVersion(tag) {
  if (typeof tag !== 'string') throw new Error('missing release tag_name');
  if (!tag.startsWith('panel-v')) return null;
  const version = tag.slice(7);
  versionParts(version);
  return version;
}
function releaseID(release) {
  const id = release?.id;
  if ((typeof id !== 'string' && !Number.isSafeInteger(id)) || !/^[a-zA-Z0-9_-]+$/.test(String(id))) {
    throw new Error('invalid release id');
  }
  return String(id);
}
function validateReleases(releases) {
  if (!Array.isArray(releases)) throw new Error('release list is not an array');
  const ids = new Set(), tags = new Set();
  for (const release of releases) {
    const id = releaseID(release);
    panelVersion(release.tag_name);
    if (ids.has(id) || tags.has(release.tag_name)) throw new Error('duplicate release in pagination');
    ids.add(id); tags.add(release.tag_name);
  }
  return releases;
}
export function checkMonotonic(version, manifest, releases, latest) {
  versionParts(version);
  if (compareVersions(version, manifest?.version) < 0) throw new Error(`old tag ${version}: main is ${manifest.version}`);
  validateReleases(releases);
  for (const release of [...releases, ...(latest ? [latest] : [])]) {
    const rv = panelVersion(release.tag_name);
    if (rv && compareVersions(version, rv) < 0) throw new Error(`old tag ${version}: release/latest is ${rv}`);
  }
  if (latest && panelVersion(latest.tag_name) && !releases.some(r => r.tag_name === latest.tag_name && releaseID(r) === releaseID(latest))) {
    throw new Error('latest/list disagree; refusing publication');
  }
}
export function cleanupPlan(version, releases) {
  validateReleases(releases);
  const current = releases.find(r => r.tag_name === `panel-v${version}`);
  if (!current || current.draft !== false || current.prerelease !== false) throw new Error('current formal release missing; refusing cleanup');
  const panel = releases.filter(r => panelVersion(r.tag_name) !== null);
  if (panel.some(r => compareVersions(panelVersion(r.tag_name), version) > 0)) throw new Error('newer release exists; refusing cleanup');
  return panel.filter(r => compareVersions(panelVersion(r.tag_name), version) < 0)
    .sort((a, b) => compareVersions(panelVersion(a.tag_name), panelVersion(b.tag_name)));
}

export class GitRepository {
  constructor(cwd, remote, env = {}) { this.cwd = cwd; this.remote = remote; this.env = env; }
  git(args, options = {}) { return command('git', args, { cwd: this.cwd, env: { ...this.env, ...options.env }, input: options.input }); }
  async ref(ref) {
    const lines = await this.git(['ls-remote', '--refs', this.remote, ref]);
    if (!lines) return null;
    const entries = lines.split('\n').map(line => line.split(/\s+/));
    if (entries.length !== 1 || entries[0][1] !== ref || !/^[a-f0-9]{40,64}$/.test(entries[0][0])) throw new Error('invalid remote ref response');
    return entries[0][0];
  }
  async checkTag(tag, commit) {
    const lines = await this.git(['ls-remote', this.remote, `refs/tags/${tag}`, `refs/tags/${tag}^{}`]);
    const refs = new Map(lines.split('\n').filter(Boolean).map(line => line.split(/\s+/).reverse()));
    if ((refs.get(`refs/tags/${tag}^{}`) || refs.get(`refs/tags/${tag}`)) !== commit) throw new Error('remote tag no longer matches built commit');
  }
  async token() {
    const tree = await this.git(['hash-object', '-t', 'tree', '-w', '--stdin'], { input: '' });
    return this.git(['commit-tree', tree], { env: identity, input: `panel release lock ${randomUUID()}\n` });
  }
  async acquire() {
    const token = await this.token();
    console.log(`acquiring ${LOCK_REF} owner=${token}`);
    // Empty expected value means create-only, NOT force/replace an existing lock.
    await this.git(['push', `--force-with-lease=${LOCK_REF}:`, this.remote, `${token}:${LOCK_REF}`]);
    this.owner = token;
    await this.assertLock();
  }
  async assertLock() {
    if (!this.owner || await this.ref(LOCK_REF) !== this.owner) throw new Error('release lock lost; refusing write');
  }
  async unlock() {
    await this.assertLock();
    await this.git(['push', `--force-with-lease=${LOCK_REF}:${this.owner}`, this.remote, `:${LOCK_REF}`]);
    this.owner = null;
  }
  async readMain() {
    await this.git(['fetch', '--no-tags', this.remote, MAIN_REF]);
    const oid = await this.git(['rev-parse', 'FETCH_HEAD']);
    // Missing or malformed main manifest is an error, not permission to publish.
    const manifest = JSON.parse(await this.git(['show', `${oid}:${MANIFEST}`]));
    versionParts(manifest.version);
    return { oid, manifest };
  }
  async writeMain(base, bytes, version) {
    await this.assertLock();
    const dir = await mkdtemp(join(tmpdir(), 'panel-release-index-'));
    try {
      const env = { GIT_INDEX_FILE: join(dir, 'index') };
      await this.git(['read-tree', base], { env });
      const blob = await this.git(['hash-object', '-w', '--stdin'], { input: bytes });
      await this.git(['update-index', '--add', '--cacheinfo', `100644,${blob},${MANIFEST}`], { env });
      const tree = await this.git(['write-tree'], { env });
      if (tree === await this.git(['rev-parse', `${base}^{tree}`])) return; // Still run promotion/cleanup on reruns.
      const commit = await this.git(['commit-tree', tree, '-p', base], {
        env: identity, input: `release: panel v${version} (CNB Release build)\n`,
      });
      const nextOwner = await this.token();
      // Change the lock token in the SAME atomic Git transaction as main. A no-op
      // lock refspec would not fence a lock removed after push advertisement.
      console.log(`manifest CAS base=${base} lock=${this.owner} next=${nextOwner}`);
      await this.git(['push', '--atomic', `--force-with-lease=${MAIN_REF}:${base}`,
        `--force-with-lease=${LOCK_REF}:${this.owner}`, this.remote,
        `${commit}:${MAIN_REF}`, `${nextOwner}:${LOCK_REF}`]);
      this.owner = nextOwner;
      await this.assertLock();
    } finally { await rm(dir, { recursive: true, force: true }); }
  }
}

function safeURL(value) {
  const url = new URL(value);
  const local = url.protocol === 'http:' && url.hostname === '127.0.0.1'; // Offline fixtures only.
  if ((url.protocol !== 'https:' && !local) || url.username || url.password) throw new Error('unsafe transport URL');
  return url;
}
async function request(url, options = {}) {
  safeURL(url);
  try { return await fetch(url, { redirect: 'error', signal: AbortSignal.timeout(300_000), ...options }); }
  catch { throw new Error('HTTP transport failed (URL/credentials redacted)'); }
}
export async function hashFile(path) {
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(path)) hash.update(chunk);
  return hash.digest('hex');
}
export async function verifyDownload(url, sha256, size) {
  if (!/^[a-f0-9]{64}$/.test(sha256) || !Number.isSafeInteger(size) || size <= 0) throw new Error('invalid expected attachment digest/size');
  for (let hop = 0; hop <= 5; hop++) {
    const response = await request(url, { redirect: 'manual' }); // Anonymous, including all redirects.
    if ([301, 302, 303, 307, 308].includes(response.status)) {
      await response.body?.cancel();
      const location = response.headers.get('location');
      if (!location) throw new Error('download redirect lacks Location');
      url = new URL(location, url).href;
      continue;
    }
    if (response.status !== 200 || !response.body) {
      await response.body?.cancel();
      throw new Error(`download HTTP ${response.status}; full 200 response required`);
    }
    const hash = createHash('sha256');
    let received = 0;
    for await (const chunk of response.body) {
      received += chunk.length;
      if (received > size) throw new Error('download size mismatch');
      hash.update(chunk);
    }
    if (received !== size || hash.digest('hex') !== sha256) throw new Error('download SHA256/size mismatch');
    return;
  }
  throw new Error('download redirect limit exceeded');
}

export class ReleaseAPI {
  constructor(slug, token, { api = 'https://api.cnb.cool', downloads = 'https://cnb.cool' } = {}) {
    this.base = `${api}/${slug}/-/releases`;
    this.downloads = `${downloads}/${slug}/-/releases/download`;
    this.token = token;
  }
  async call(method, path = '', body, { optional = false, json = true } = {}) {
    const url = path.startsWith('https:') || path.startsWith('http:') ? path : `${this.base}${path}`;
    if (new URL(url).origin !== new URL(this.base).origin || !url.startsWith(`${this.base}/`) && url !== this.base && !url.startsWith(`${this.base}?`)) {
      throw new Error('untrusted API/confirmation URL');
    }
    const response = await request(url, { method, headers: {
      Authorization: `Bearer ${this.token}`, Accept: 'application/json',
      ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
    }, body: body === undefined ? undefined : JSON.stringify(body) });
    if (optional && response.status === 404) { await response.body?.cancel(); return null; }
    if (!response.ok) { await response.body?.cancel(); throw new Error(`release API ${method} HTTP ${response.status}`); }
    if (!json) { await response.body?.cancel(); return; }
    return response.json();
  }
  async list() {
    const all = [];
    // Continue to an EMPTY page, not a short page (server may clamp page_size).
    for (let page = 1; page <= 1000; page++) {
      const rows = await this.call('GET', `?page=${page}&page_size=100`);
      if (!Array.isArray(rows)) throw new Error('release list is not an array');
      all.push(...rows);
      validateReleases(all);
      if (!rows.length) return all;
    }
    throw new Error('release pagination limit exceeded');
  }
  latest() { return this.call('GET', '/latest', undefined, { optional: true }); }
  download(tag, name) { return `${this.downloads}/${encodeURIComponent(tag)}/${encodeURIComponent(name)}`; }
  async upload(release, file, mutate) {
    const ticket = await mutate(() => this.call('POST', `/${releaseID(release)}/asset-upload-url`, {
      asset_name: file.name, size: file.size, overwrite: false, ttl: 0,
    }));
    if (!ticket.upload_url || !ticket.verify_url) throw new Error('upload/confirmation URL missing');
    await mutate(async () => {
      const body = createReadStream(file.path);
      try {
        const response = await request(ticket.upload_url, { method: 'PUT', body, duplex: 'half', headers: { 'Content-Length': String(file.size) } });
        await response.body?.cancel();
        if (![200, 201, 204].includes(response.status)) throw new Error(`asset PUT HTTP ${response.status}`);
      } finally { body.destroy(); }
    });
    await mutate(() => this.call('POST', ticket.verify_url, undefined, { json: false }));
  }
}

function sameArtifacts(a, b) {
  return ['amd64', 'arm64'].every(arch => a.arch?.[arch]?.sha256 === b.arch?.[arch]?.sha256 &&
    a.arch?.[arch]?.url === b.arch?.[arch]?.url && a.arch?.[arch]?.encoding === b.arch?.[arch]?.encoding);
}
export async function publish({ repo, api, version, commit, manifest, bytes, files }) {
  versionParts(version);
  const tag = `panel-v${version}`;
  if (manifest.version !== version || JSON.stringify(JSON.parse(bytes)) !== JSON.stringify(manifest)) throw new Error('candidate manifest mismatch');
  // Validate the manifest AND local binaries before acquiring a remote lock.
  for (const arch of ['amd64', 'arm64']) {
    const file = files.find(f => f.name === `clupanel-linux-${arch}`);
    if (!file || manifest.arch?.[arch]?.sha256 !== file.sha256 || manifest.arch?.[arch]?.url !== api.download(tag, file.name) || manifest.arch?.[arch]?.encoding !== '') throw new Error('candidate attachment mismatch');
  }
  const manifestFile = files.find(f => f.name === 'upgrade-manifest.json');
  if (files.length !== 3 || !manifestFile || manifestFile.sha256 !== createHash('sha256').update(bytes).digest('hex')) throw new Error('manifest attachment mismatch');
  for (const file of files) {
    if (await hashFile(file.path) !== file.sha256 || (await stat(file.path)).size !== file.size) throw new Error('local artifact changed');
  }
  let dirty = false;
  await repo.acquire(); // A failed CAS is fatal; NEVER retry, expire or take over.
  const guard = async () => {
    await repo.assertLock();
    await repo.checkTag(tag, commit);
    const main = await repo.readMain();
    const releases = await api.list(), latest = await api.latest();
    checkMonotonic(version, main.manifest, releases, latest);
    if (main.manifest.version === version && !sameArtifacts(main.manifest, manifest)) throw new Error('same version has different active artifacts; use a new tag');
    await repo.assertLock();
    return { ...main, releases, latest };
  };
  const mutate = async action => { await guard(); dirty = true; return action(); };
  try {
    let state = await guard();
    let release = state.releases.find(r => r.tag_name === tag);
    if (!release) {
      release = await mutate(() => api.call('POST', '', {
        tag_name: tag, target_commitish: commit, name: `clupanel ${version}`,
        body: manifest.notes, draft: false, prerelease: false, make_latest: 'false',
      }));
    }
    if (release.tag_name !== tag || release.draft !== false || release.prerelease !== false) throw new Error('unexpected release state');
    releaseID(release);
    const detail = await api.call('GET', `/tags/${tag}`);
    if (detail.tag_name !== tag || releaseID(detail) !== releaseID(release) || !Array.isArray(detail.assets)) throw new Error('invalid release details');
    for (const file of files) {
      // Published assets are immutable. Identical reruns verify/skip, never overwrite.
      if (!detail.assets.some(asset => asset.name === file.name)) await api.upload(release, file, mutate);
      await verifyDownload(api.download(tag, file.name), file.sha256, file.size);
      console.log(`verified ${file.name} sha256=${file.sha256} bytes=${file.size}`);
    }
    state = await guard(); // Fresh main/version check immediately before CAS writeback.
    dirty = true;
    await repo.writeMain(state.oid, bytes, version);
    state = await guard();
    if (state.manifest.version !== version || !sameArtifacts(state.manifest, manifest)) throw new Error('main writeback not visible; refusing promotion/cleanup');
    // Repository latest is shared with APP releases: leave an APP latest untouched.
    if (!state.latest || panelVersion(state.latest.tag_name) !== null) {
      if (state.latest?.tag_name !== tag) await mutate(() => api.call('PATCH', `/${releaseID(release)}`, { make_latest: 'true' }, { json: false }));
      state = await guard();
      if (state.latest?.tag_name !== tag) throw new Error('latest promotion not visible; refusing cleanup');
    }
    state = await guard();
    for (const old of cleanupPlan(version, state.releases)) {
      const fresh = await guard(); // Recheck on EACH delete, including loss of lock/newer main.
      if (fresh.manifest.version !== version || !cleanupPlan(version, fresh.releases).some(r => releaseID(r) === releaseID(old) && r.tag_name === old.tag_name)) throw new Error('cleanup state changed');
      dirty = true;
      await api.call('DELETE', `/${releaseID(old)}`, undefined, { json: false });
      console.log(`deleted strictly older panel release ${old.tag_name}`);
    }
    state = await guard();
    if (cleanupPlan(version, state.releases).length) throw new Error('cleanup incomplete');
    await repo.unlock();
    console.log(`published ${tag}; retained exactly one panel Release`);
  } catch (error) {
    if (!dirty) await repo.unlock();
    else console.error(`publication stopped; lock retained for review: ${LOCK_REF} owner=${repo.owner}. No automatic takeover.`);
    throw error;
  }
}

async function main() {
  if (process.argv[2] !== 'publish') throw new Error('usage: node scripts/panel-release.mjs publish (CI only)');
  const tag = process.env.CNB_BRANCH || '';
  if (!tag.startsWith('panel-v')) { console.log('skip: not a panel tag'); return; }
  const version = tag.slice(7); versionParts(version);
  const slug = process.env.CNB_REPO_SLUG, token = process.env.CNB_TOKEN;
  if (!slug || !/^[\w.-]+(?:\/[\w.-]+)+$/.test(slug) || !token) throw new Error('CNB_REPO_SLUG/CNB_TOKEN required');
  const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
  // Per-process auth only: no git config or remote set-url, no token in command args.
  const repo = new GitRepository(root, `https://cnb.cool/${slug}.git`, {
    GIT_TERMINAL_PROMPT: '0', GIT_CONFIG_COUNT: '1',
    GIT_CONFIG_KEY_0: 'http.https://cnb.cool/.extraHeader',
    GIT_CONFIG_VALUE_0: `Authorization: Basic ${Buffer.from(`cnb:${token}`).toString('base64')}`,
  });
  const api = new ReleaseAPI(slug, token);
  const commit = await repo.git(['rev-parse', 'HEAD']);
  await repo.checkTag(tag, commit);
  await mkdir(join(root, 'dist'), { recursive: true });
  const manifest = { version, notes: `clupanel ${version} (CNB cloud build)`, arch: {} };
  const files = [];
  for (const arch of ['amd64', 'arm64']) {
    const name = `clupanel-linux-${arch}`, path = join(root, 'dist', name);
    await command('go', ['build', '-ldflags', `-s -w -X cnb.cool/hanyuxin/panel/internal/core.Version=${version}`, '-o', path, './cmd/server'], {
      cwd: root, env: { GOOS: 'linux', GOARCH: arch, CGO_ENABLED: '0' }, inherit: true,
    });
    const sha256 = await hashFile(path);
    files.push({ name, path, sha256, size: (await stat(path)).size });
    manifest.arch[arch] = { url: api.download(tag, name), sha256, encoding: '' };
  }
  const bytes = JSON.stringify(manifest, null, 2) + '\n';
  const path = join(root, 'dist', 'upgrade-manifest.json');
  await writeFile(path, bytes);
  files.push({ name: 'upgrade-manifest.json', path, sha256: await hashFile(path), size: Buffer.byteLength(bytes) });
  await publish({ repo, api, version, commit, manifest, bytes, files });
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch(error => { console.error(error.message); process.exitCode = 1; });
}
