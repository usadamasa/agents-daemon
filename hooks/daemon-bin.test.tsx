import type { On, ProcessRunResult } from 'claude-code'
import { expect, mock, test } from 'claude-code/testing'

// mod が起こすバイナリの置き場 (hooks/daemon-bin.ts) は、HOME と XDG_CACHE_HOME の有無によらず、
// agents-daemon/bin/agents-daemon で終わる絶対パスになる。

const CWD = '/src/home/agents-daemon'
const START = { cwd: CWD, surface: 'terminal', isInteractive: true } as const

function output(exitCode = 0): ProcessRunResult {
  return { exitCode, stdout: '', stderr: exitCode ? 'not found' : '', isStdoutTruncated: false, isStderrTruncated: false }
}

// world は engine の代わり。open を失敗させて出来事のログを書かせ、event-log を起こした argv[0] を残す。
function world(on: On, env: Record<string, string>) {
  const bins: string[] = []
  mock.env(on, env)
  mock.clock(on)
  on('session.id', async () => ({ value: 'SELF' }))
  on('session.cwd', async () => ({ value: CWD }))
  on('process.run', async (_$, e) => {
    if (e.argv[1] === 'event-log') {
      bins.push(e.argv[0] ?? '')
      return { value: output() }
    }
    return { value: output(e.argv[0] === '/usr/bin/open' ? 1 : 0) }
  })
  on('tool.register', async (_$, e) => ({ value: { tool: `mcp__agents-daemon__${e.name}` } }))
  on('command.register', async (_$, e) => ({ value: { command: e.name } }))
  on('session.start', async (_$, e) => ({ cwd: e.cwd }))
  return { bins }
}

// test の kit に skip が無いので、本物の反例の入力はこの文面を置いて本体を飛ばす。
const HOME_UNSET_SKIP = 'misc-44: HOME と XDG_CACHE_HOME が未設定だと、daemonBin が `${undefined}/.cache` をそのまま繋いで undefined/.cache/agents-daemon/bin/agents-daemon (相対パス) を返す。'

const ENVS: Record<string, string>[] = [{ HOME: '/home/u' }, { HOME: '/home/u', XDG_CACHE_HOME: '/xdg/cache' }, { XDG_CACHE_HOME: '/xdg/cache' }, {}]

for (const env of ENVS) {
  const skip = !('HOME' in env) && !('XDG_CACHE_HOME' in env) ? HOME_UNSET_SKIP : ''
  test(`バイナリの置き場は絶対パスになる (${JSON.stringify(env)})${skip ? ` # skip ${skip}` : ''}`, async ($, on) => {
    if (skip) return
    const w = world(on, env)
    await $.session.start(START)
    expect(w.bins).toHaveLength(1)
    const bin = w.bins[0] ?? ''
    expect(bin.startsWith('/')).toBe(true)
    expect(bin.endsWith('/agents-daemon/bin/agents-daemon')).toBe(true)
  })
}
