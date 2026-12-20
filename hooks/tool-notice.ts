import type { EngineInterface, Register, ToolCallResult } from 'claude-code'

import { memoNotice } from './notice'
import { peerNotice } from './peer-notice'

// tool の結果の context に添える知らせを 1 つに絞る。パーキングのメモ (hooks/notice.ts) と同じ repo のセッション
// (hooks/peer-notice.ts) の案内が 1 つの結果に重ならないよう、両方をこの 1 つの hook から選ぶ
// (models/handoff/NoticeOverlap.tla の OneGuide)。
// - メモを先に選ぶ。メモを運べるのはそのファイルを触った結果だけで、次に触るとは限らない (MemoNotMissed)
// - メモを添えたら、セッションの知らせは選ばずに次の結果へ回す。選んでから捨てると、伝えたことになって伝わらない (ToldIsShown)
// - 並列の tool の結果は別々の結果なので、同じターンに 1 つずつ届くことはある
export const registerToolNotice: Register = on => {
  on('tool.call', { tool: 'Read' }, async ($, e, next) => attach($, e.tool, e.file_path, e.agentId, await next(e)))
  on('tool.call', { tool: 'Edit' }, async ($, e, next) => attach($, e.tool, e.file_path, e.agentId, await next(e)))
  on('tool.call', { tool: 'Write' }, async ($, e, next) => attach($, e.tool, e.file_path, e.agentId, await next(e)))
  on('tool.call', { tool: 'Bash' }, async ($, e, next) => attach($, e.tool, undefined, e.agentId, await next(e)))
}

// attach は main の model の、成功した tool の結果に知らせを 1 つ添える。path はファイルを触る tool のときだけある。
// 知らせは補助なので、memoNotice と peerNotice は失敗しても投げずに undefined を返す。
async function attach<R extends ToolCallResult>($: EngineInterface, tool: string, path: string | undefined, agentId: string | undefined, ran: R): Promise<R> {
  if (ran.deny !== undefined || ran.isError || agentId !== undefined) return ran
  const text = (path === undefined ? undefined : await memoNotice($, tool, path)) ?? (await peerNotice($, tool))
  return text === undefined ? ran : { ...ran, context: [...(ran.context ?? []), text] }
}
