import type { On, ProcessRunResult } from 'claude-code'
import { expect, mock, test } from 'claude-code/testing'

// mod が起こすバイナリの置き場 (hooks/daemon-bin.ts) は、HOME と XDG_CACHE_HOME の有無によらず、
// agents-daemon/bin/agents-daemon で終わる絶対パスになる。

const CWD = '/src/home/agents-daemon'
const START = { cwd: CWD, surface: 'terminal', isInteractive: true } as const

function output(exitCode = 0): ProcessRunResult {
  return { exitCode, stdout: '', stderr: exitCode ? 'not found' : '', isStdoutTruncated: false, isStderrTruncated: false }
}

// world は engine の代わり。open を失敗させて出来事のログを書かせ、event-log を起こした argv[0] と、open 以外で
// 起こした argv[0] の全部を残す。
function world(on: On, env: Record<string, string>) {
  const bins: string[] = []
  const argv0: string[] = []
  mock.env(on, env)
  mock.clock(on)
  on('session.id', async () => ({ value: 'SELF' }))
  on('session.cwd', async () => ({ value: CWD }))
  on('process.run', async (_$, e) => {
    if (e.argv[0] !== '/usr/bin/open') argv0.push(e.argv[0] ?? '')
    if (e.argv[1] === 'event-log') {
      bins.push(e.argv[0] ?? '')
      return { value: output() }
    }
    return { value: output(e.argv[0] === '/usr/bin/open' ? 1 : 0) }
  })
  on('tool.register', async (_$, e) => ({ value: { tool: `mcp__agents-daemon__${e.name}` } }))
  on('command.register', async (_$, e) => ({ value: { command: e.name } }))
  on('session.start', async (_$, e) => ({ cwd: e.cwd }))
  return { bins, argv0 }
}

// 置き場を決められる環境と、その置き場。XDG_CACHE_HOME は絶対パスのときだけ使い、相対と空白だけの値は未設定として扱う。
const PLACED: [Record<string, string>, string][] = [
  [{ HOME: '/home/u' }, '/home/u/.cache'],
  [{ HOME: '/home/u', XDG_CACHE_HOME: '/xdg/cache' }, '/xdg/cache'],
  [{ XDG_CACHE_HOME: '/xdg/cache' }, '/xdg/cache'],
  [{ HOME: '', XDG_CACHE_HOME: '/xdg/cache' }, '/xdg/cache'],
  [{ HOME: '/home/u', XDG_CACHE_HOME: 'rel/cache' }, '/home/u/.cache'],
  [{ HOME: '/home/u', XDG_CACHE_HOME: ' ' }, '/home/u/.cache'],
  [{ HOME: '/home/u', XDG_CACHE_HOME: '' }, '/home/u/.cache'],
]

for (const [env, cache] of PLACED) {
  test(`バイナリの置き場は絶対パスになる (${JSON.stringify(env)})`, async ($, on) => {
    const w = world(on, env)
    await $.session.start(START)
    expect(w.bins).toEqual([`${cache}/agents-daemon/bin/agents-daemon`])
  })
}

// HOME が空・未設定・相対で XDG_CACHE_HOME も使えなければ、置き場を決められない。相対パスのバイナリを起こさず、
// セッションの開始は止めない。
const UNPLACED: Record<string, string>[] = [{}, { HOME: '' }, { HOME: 'rel' }, { XDG_CACHE_HOME: 'rel/cache' }, { HOME: ' ', XDG_CACHE_HOME: ' ' }]

for (const env of UNPLACED) {
  test(`置き場を決められなければバイナリを起こさない (${JSON.stringify(env)})`, async ($, on) => {
    const w = world(on, env)
    await $.session.start(START)
    expect(w.argv0).toEqual([])
  })
}
