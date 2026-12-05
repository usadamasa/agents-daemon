import { atom, update } from 'claude-code'
import type { EngineInterface, Register, ToolCallResult } from 'claude-code'

import { runDaemon } from './daemon-bin'
import { logChange, logEvent, reason, settle } from './log'
import type { ParkingItem, ParkingItemList, Work } from '../types'

// model がファイルを読む・書いたら、そのファイルを files に持つパーキングのメモを tool の結果の context で model に
// 伝える (#89)。人には出さない (メモの一覧は依存図の pane が持つ)。
// - メモは tool の結果のたびに `park list` でこの repo の open のメモを読んで選ぶ
// - このセッションだけが置いたメモは model が自分で置いたものなので伝えない
// - 伝えるのは 1 つの context の中で 1 回。選ぶのと notified に足すのを 1 回の update で行い、並列の tool の hook が
//   同じメモを 2 回添えないようにする (models/handoff/FileNotice.tla の AtMostOnce)
// - main の会話が compact されたら、compact の後に触ったファイルのメモを伝え直す (同じモデルの Informed)。添えたメモが
//   要約に残るかは決まらないので、残らない側に倒す。compact は作業の記録の compactions (SessionStart の hook が数える)
//   で知る。session.compact の mod の hook は、組織が管理する Claude Code では install した plugin に届かない (#812)
// - subagent の tool は main の model に届かないので、伝えず notified にも足さない
// cc-premise: 2.1.310 mods tool.call の結果の context は model だけが読み、e.agentId は subagent の呼び出しにだけ付く
// cc-premise: 2.1.337 hooks SessionStart (source compact) は compact の後の最初の tool の呼び出しより前に済み、hook と境目の間に tool は走らない (2026-11-28〜12-05 の 39 回の実測、models/handoff の FileNoticeLag.cfg)

const notified = atom({ plugin: 'agents-daemon', key: 'notified' } as const, { compactions: 0, ids: [] })

// kindLabel はメモの種類の語 (park tool の kind の語のまま)。終了したセッションから移したメモ (origin adopted) は
// adopted を添える。アプリ (gui/frontend/src/memo.js) とバイナリ (parkhand) も同じ語で出す。
export function kindLabel(memo: { kind: string; origin?: string }): string {
  return memo.origin === 'adopted' ? `${memo.kind}・adopted` : memo.kind
}

// repo の下に置く worktree (Claude Code の EnterWorktree の置き場)。
const WORKTREES = '/.claude/worktrees/'

export const registerNotice: Register = on => {
  on('tool.call', { tool: 'Read' }, async ($, e, next) => notice($, e.tool, e.file_path, e.agentId, await next(e)))
  on('tool.call', { tool: 'Edit' }, async ($, e, next) => notice($, e.tool, e.file_path, e.agentId, await next(e)))
  on('tool.call', { tool: 'Write' }, async ($, e, next) => notice($, e.tool, e.file_path, e.agentId, await next(e)))
}

// notice は tool の結果に path のメモを添える。通知は補助なので、失敗しても tool の結果はそのまま返す。
async function notice<R extends ToolCallResult>($: EngineInterface, tool: string, path: string, agentId: string | undefined, ran: R): Promise<R> {
  if (ran.deny !== undefined || ran.isError || agentId !== undefined) return ran
  try {
    const memos = await claim($, path)
    await settle($, 'notice')
    if (memos.length === 0) return ran
    await logEvent($, 'mod.notice', { tool, memos: memos.map(m => m.id).join(',') })
    return { ...ran, context: [...(ran.context ?? []), describe(path, memos)] }
  } catch (err) {
    await logChange($, 'notice', 'mod.notice.failed', { reason: reason(err, 'park list') })
    return ran
  }
}

// claim は path に関係するメモのうち、まだ伝えていないものを notified に足して返す。一覧と compact の回数は update の
// 前に読み、選ぶのと足すのは update の中で行う。回数が notified の回数と違えば (compact した、記録が作り直された)
// 伝えたメモを空にしてから選ぶ。
async function claim($: EngineInterface, path: string): Promise<ParkingItem[]> {
  const self = await $.session.id()
  const relevant = (await openMemos($)).filter(
    memo => memo.sources.some(s => s.session_id !== self) && (memo.files ?? []).some(f => inRepo(f, memo.repo) === inRepo(path, memo.repo)),
  )
  if (relevant.length === 0) return []
  const now = await compactions($, self)
  let fresh: ParkingItem[] = []
  await update($, notified, prev => {
    const ids = prev.compactions === now ? prev.ids : []
    fresh = relevant.filter(memo => !ids.includes(memo.id))
    return fresh.length === 0 && ids === prev.ids ? prev : { compactions: now, ids: [...ids, ...fresh.map(memo => memo.id)] }
  })
  return fresh
}

// compactions はこのセッションの作業の記録の compact の回数。記録が無い (prompt の前) か読めなければ 0。
async function compactions($: EngineInterface, sessionID: string): Promise<number> {
  const { exitCode, stdout } = await runDaemon($, 'work get', { session_id: sessionID })
  if (exitCode !== 0) return 0
  return (JSON.parse(stdout) as Partial<Work>).compactions ?? 0
}

// openMemos はこのセッションの repo の open のメモを読む。読めなければ投げる。
async function openMemos($: EngineInterface): Promise<ParkingItemList> {
  const { exitCode, stdout, stderr } = await runDaemon($, 'park list', { status: 'open', here: true, cwd: await $.session.cwd() })
  if (exitCode !== 0) throw new Error(stderr.trim() || `park list: exit ${exitCode}`)
  return JSON.parse(stdout) as ParkingItemList
}

// inRepo はパスを repo からの相対パスにする。repo の下の worktree の中なら worktree からの相対にする。
// repo の外の絶対パスはそのまま返す。
function inRepo(path: string, repo: string): string {
  if (path.startsWith(repo + WORKTREES)) {
    const rest = path.slice(repo.length + WORKTREES.length)
    const slash = rest.indexOf('/')
    return slash < 0 ? '' : rest.slice(slash + 1)
  }
  if (path.startsWith(repo + '/')) return path.slice(repo.length + 1)
  return path.replace(/^(\.\/)+/, '')
}

function describe(path: string, memos: ParkingItem[]): string {
  const lines = [`${path} に関係するパーキングのメモ (ほかのセッションが置いた脇のこと)。今の作業の範囲は変えず、関わるときだけ考慮する。`]
  for (const memo of memos) {
    lines.push(`- [${kindLabel(memo)}] ${memo.title} (${memo.id})`)
    if (memo.detail) lines.push(`  ${memo.detail}`)
    if (memo.default_taken) lines.push(`  置いた側の既定: ${memo.default_taken}`)
  }
  return lines.join('\n')
}
