import type { EngineInterface } from 'claude-code'

// #772: mod が作る題 (タブの名前、推定の題) の言語を、Claude Code の language 設定に合わせる。
// - 読むのは engine が会話の言語に使うのと同じ、全 source をマージした値
// - 値は自由記述の言語名 ("japanese"、"日本語" など)。空でない 1 行の文字列だけを使い、それ以外と未設定では
//   言語名を指定せず会話の言語に任せる (プロンプトへ改行を持ち込ませない)。プロンプトは英語で書くので、
//   任せる旨を書かないと英語に寄る
// cc-premise: 2.1.332 mods $.settings.read({ key }) と language 設定 (自由記述の言語名) で書いた

const CONVERSATION = 'Answer in the same language as this conversation.'

// languageDirective は題を答える言語を頼む 1 文を返す。
export async function languageDirective($: EngineInterface): Promise<string> {
  const value = await $.settings.read({ key: 'language' })
  if (typeof value !== 'string') return CONVERSATION
  const language = value.trim()
  if (language === '' || /[\u0000-\u001f\u007f]/.test(language)) return CONVERSATION
  return `Answer in the language ${JSON.stringify(language)}.`
}
