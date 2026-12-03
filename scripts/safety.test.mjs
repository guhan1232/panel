import test from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, readFileSync, writeFileSync, rmSync, existsSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const root = fileURLToPath(new URL('..', import.meta.url))
const bash = process.platform === 'win32' ? 'C:/Program Files/Git/bin/bash.exe' : 'bash'
const posix = (value) => value.replaceAll('\\', '/').replace(/^([A-Za-z]):/, (_, drive) => `/${drive.toLowerCase()}`)
const cleanupFunction = readFileSync(join(root, 'scripts/uninstall.sh'), 'utf8').match(/^remove_owned_runtime_link\(\) \{[\s\S]*?^\}/m)?.[0]
assert.ok(cleanupFunction)

for (const [name, target, symlink, removed] of [
  ['node', '/opt/external/node', false, false],
  ['node', '/opt/external/node', true, false],
  ['java', '/opt/java/jdk-21/bin/java', true, false],
  ['node', '/opt/hanyuxin/data/runtimes/nodejs/22/node-22/bin/node', true, true],
  ['java', '/opt/hanyuxin/data/runtimes/openjdk/21/jdk-21/bin/java', true, true],
  ['node', '/opt/hanyuxin/data/apps/node-22/node', true, true],
  ['npm', '/opt/hanyuxin/data/runtimes/nodejs/22/node-22/lib/node_modules/npm/bin/npm-cli.js', true, true],
  ['node', '/opt/hanyuxin-backup/data/apps/node/node', true, false],
  ['node', '/opt/hanyuxin/data/runtimes/openjdk/21/bin/java', true, false],
  ['java', '/opt/hanyuxin/data/runtimes/openjdk/missing/bin/java', true, true],
]) {
  test(`uninstall ownership: ${name}, ${target}, symlink=${symlink}`, () => {
    const script = `${cleanupFunction}
INSTALL_DIR=/opt/hanyuxin
[() { if test "$1" = -L; then test "$IS_LINK" = 1; else test "$@"; fi; }
realpath() { if test "$3" = "$INSTALL_DIR"; then printf '%s\\n' "$INSTALL_DIR"; else printf '%s\\n' "$TARGET"; fi; }
rm() { printf 'REMOVED\\n'; }
remove_owned_runtime_link "/usr/local/bin/$NAME"
`
    const result = spawnSync(bash, ['-c', script], {
      env: { ...process.env, TARGET: target, NAME: name, IS_LINK: symlink ? '1' : '0' }, encoding: 'utf8',
    })
    assert.equal(result.status, 0, result.stderr)
    assert.equal(result.stdout.includes('REMOVED'), removed)
  })
}

const curlMock = `#!/bin/bash
out=""; cookies=""; url=""; method=GET
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -c) cookies="$2"; shift 2 ;;
    -X) method="$2"; shift 2 ;;
    -w|-b|-H|--connect-timeout|--max-time|--data-binary|-d) shift 2 ;;
    http*) url="$1"; shift ;;
    *) shift ;;
  esac
done
printf '%s %s\\n' "$method" "$url" >> "$TRACE"
if [ -n "$cookies" ]; then printf 'localhost\\tFALSE\\t/\\tFALSE\\t0\\twm_session\\t%064d\\n' 1 > "$cookies"; fi
body='{ "code" : 0, "data" : {} }'; status=200
if [[ "$url" == */setting/info && "$MODE" == failure ]]; then body='{"code":500}'; fi
if [[ "$url" == */setting/info && "$MODE" == invalid ]]; then body='not-json'; fi
if [[ "$url" == */auth/login && "$MODE" == login-failure ]]; then status=401; body='{"code":401}'; fi
if [ -n "$out" ]; then printf '%s' "$body" > "$out"; fi
printf '%s' "$status"
`
const jqMock = `#!/bin/bash
if [ "$1" = -n ]; then printf '{"username":"test","password":"synthetic"}'; exit 0; fi
body=$(<"$3")
[[ "$body" =~ ^\\{.*\\\"code\\\"[[:space:]]*:[[:space:]]*0[,[:space:]] ]]
`
for (const mode of ['success', 'failure', 'invalid', 'login-failure']) {
  test(`smoke exit and cleanup: ${mode}`, () => {
    const dir = mkdtempSync(join(tmpdir(), 'panel-smoke-test-'))
    try {
      writeFileSync(join(dir, 'curl'), curlMock, { mode: 0o700 })
      writeFileSync(join(dir, 'jq'), jqMock, { mode: 0o700 })
      const trace = join(dir, 'trace')
      const result = spawnSync(bash, ['-c', 'PATH="$MOCK_BIN:$PATH"; export PATH; bash "$SMOKE_SCRIPT"'], {
        env: { ...process.env, MOCK_BIN: posix(dir), TRACE: posix(trace), MODE: mode,
          SMOKE_SCRIPT: posix(resolve(root, 'scripts/smoke.sh')),
          PANEL_BASE: 'http://localhost:1', PANEL_ENTRANCE: 'test-entrance', PANEL_USER: 'test', PANEL_PASS: 'synthetic',
          PANEL_SMOKE_ALLOW_WRITES: '0' }, encoding: 'utf8', timeout: 30000,
      })
      assert.equal(result.status, mode === 'success' ? 0 : 1, `${result.stdout}\n${result.stderr}`)
      const calls = existsSync(trace) ? readFileSync(trace, 'utf8') : ''
      assert.equal(calls.includes('/auth/logout'), mode !== 'login-failure')
      assert.ok(!calls.includes('/auth/qr/') && !calls.includes('/setting/app-config'))
      assert.ok(!result.stdout.includes('synthetic'))
    } finally { rmSync(dir, { recursive: true, force: true }) }
  })
}
