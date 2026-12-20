// 依存図とメモの一覧の境界の計算。DOM に触れず、app.js が境界のドラッグから呼んで #park の高さ (--park-share) へ当てる。
// 高さは左の列 (.main) に対する割合で持ち、窓の大きさを変えても比を保つ。

// 2 つの領域に残す高さ (px)。style.css の .graph と .park の min-height と同じ数。
export const MIN_PANE = 160;
// style.css の --park-share の既定と同じ割合。
export const DEFAULT_SHARE = 0.25;

// parkShare はメモの一覧を height px にする割合。main は左の列、legend は間にある凡例の高さ。
export function parkShare(height, main, legend) {
  return Math.max(MIN_PANE, Math.min(height, main - legend - MIN_PANE)) / main;
}

// savedShare は切り替えの前から渡された割合を読む。割合でない値は既定にする。
export function savedShare(v) {
  return typeof v === "number" && v > 0 && v < 1 ? v : DEFAULT_SHARE;
}
