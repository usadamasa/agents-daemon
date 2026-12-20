import type { EngineInterface } from 'claude-code'

import type { DepsRequest, EventLogRequest, ParkAddRequest, ParkListRequest, ParkSetRequest, ParkTakeRequest, ParkWithdrawRequest, PeersRequest, TabLabelRequest, WorkGetRequest, WorkSetRequest } from '../types'

// daemonBin は hooks/lib/daemon-bin.sh と同じ規則でバイナリの置き場を返す。決められなければ投げる。
// XDG_CACHE_HOME は絶対パスのときだけ使い、そうでなければ (未設定、空、空白だけ、相対) $HOME/.cache にする。
export async function daemonBin($: EngineInterface): Promise<string> {
  const xdg = await $.env.get('XDG_CACHE_HOME')
  const cache = xdg?.startsWith('/') ? xdg : `${await homeDir($)}/.cache`

  return `${cache}/agents-daemon/bin/agents-daemon`
}

// homeDir は $HOME を返す。絶対パスでなければ投げる。
export async function homeDir($: EngineInterface): Promise<string> {
  const home = await $.env.get('HOME')
  if (!home?.startsWith('/')) throw new Error(`置き場を決められない: $HOME が絶対パスでない (${JSON.stringify(home ?? '')})`)
  return home
}

// Requests は mod が呼ぶコマンドと、その stdin の型 (schema の def)。送達を伴う操作 (park discard / adopt / hand、
// edge、task dismiss、spawn、tell) はアプリ (gui/service.go) が呼び、mod は呼ばない。park set は、直したメモを片付けるのに呼ぶ。
export type Requests = {
  deps: DepsRequest
  'park add': ParkAddRequest
  'park list': ParkListRequest
  'park set': ParkSetRequest
  'park take': ParkTakeRequest
  'park release': ParkTakeRequest
  'park withdraw': ParkWithdrawRequest
  peers: PeersRequest
  'tab-label': TabLabelRequest
  'work get': WorkGetRequest
  'work set': WorkSetRequest
  'event-log': EventLogRequest
}

// runDaemon は command を走らせ、req を stdin の JSON で渡す。
export async function runDaemon<C extends keyof Requests>($: EngineInterface, command: C, req: Requests[C], timeoutMs = 10000) {
  return $.process.run([await daemonBin($), ...command.split(' ')], { stdin: JSON.stringify(req), timeoutMs })
}
