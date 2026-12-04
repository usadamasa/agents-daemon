package statusline

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// 色は明るい背景でも読めるよう bold を付けた vivid 系。statusline.sh と同じ値。
const (
	pink   = "\033[1;38;5;198m"
	sky    = "\033[1;38;5;31m"
	green  = "\033[1;38;5;35m"
	purple = "\033[1;38;5;128m"
	orange = "\033[1;38;5;202m"
	red    = "\033[1;38;5;196m"
	gray   = "\033[38;5;244m"
	reset  = "\033[0m"

	separator = gray + " ･ﾟ " + reset
)

// spendView は cost の合算 (USD) と月額上限。rate_limits が届かない契約 (Enterprise の seat) で
// 利用上限の代わりに出す。上限が無ければ view.Spend は nil で、項目ごと出さない。
type spendView struct {
	Day   float64
	Month float64
	Cap   int
}

// view は描画に要るものを全て解決した形。stdin の値 (input) に、呼び出し側が git・
// state から引いた値を足す。render はここから先でファイルもコマンドも触らない。
type view struct {
	input
	Mode mode
	// Home はパス表示で ~ に畳む起点。
	Home string
	// Branch は CurrentDir の branch (gitBranch の値)。空なら項目を出さない。
	Branch string
	// ProjectBranch は起動元 ProjectDir の branch (projectBranch の値)。CurrentDir が起動元の外にあるときだけ使う。
	ProjectBranch string
	Spend         *spendView
	// Columns は端末の桁数 (COLUMNS)。0 なら Mode の最も狭い幅に収める。unknownColumns なら COLUMNS が取れない
	// 環境なので、幅に合わせて省かない。
	Columns int
	// TabName は block の居る rex のタブ (window) の名前 (tabName の値)。空なら項目を出さない。
	TabName string
}

// unknownColumns は COLUMNS が取れない (古い版、他ハーネス) ことを表す Columns の値。
const unknownColumns = -1

// cc-premise: 2.1.336 statusline 行の左右に Claude Code が余白を足し、COLUMNS - 4 桁を超える行は … で切られる
//
// claudeCodeMargin は Claude Code が statusline の行の左右に足す余白の桁数。右端に寄せる項目はこの内側に置く。
const claudeCodeMargin = 4

// minNameRoom は右端の名前に割ける桁の下限。これより狭ければ、絵文字と … しか残らないので名前ごと落とす。
const minNameRoom = 8

// segment は statusline の 1 項目。色と、絵文字を含む本文。
type segment struct {
	color string
	text  string
}

// dirMark はディレクトリの項目 (dirSegment、shortDirSegment) の本文の頭。後ろのパスは、行が幅に収まらないときに
// 先頭から省ける。
const dirMark = "📁 "

// isPath は s がディレクトリの項目か。
func (s segment) isPath() bool {
	return strings.HasPrefix(s.text, dirMark)
}

// segmentFunc は view から 1 項目を組む。出す条件を満たさなければ false。
type segmentFunc func(v view, now time.Time) (segment, bool)

// fullLines は full (3 行) の並び。課金まわり (利用上限 / cost) と context を 1 行へ固めると、
// 数字を横断で読むのに視線が飛ばず、どの行も折り返さない長さに収まる。
//
//	1 行目: 何で動いているか (model / effort / output style / version)。右端にセッション名とタブ名 (nameSegments)
//	2 行目: どれだけ使ったか (context / 利用上限 / cost)
//	3 行目: どこに居るか (dir / branch / worktree / 起動元)
var fullLines = [][]segmentFunc{
	{modelSegment, effortSegment, outputStyleSegment, versionSegment},
	{contextSegment, rateLimitSegment, costSegment, daySpendSegment, monthSpendSegment},
	{dirSegment, branchSegment, worktreeSegment, homeSegment},
}

// compactLine は幅が足りないときの 1 行。残すのは pane を跨いで見分けが要るもの
// (context / effort / ディレクトリ / branch / worktree) だけ。model・cost・version・output_style は落とす。
// 利用上限 (⏳) と月額 (🧾) はアカウント全体の値で pane ごとに変わらないので落とす。
var compactLine = []segmentFunc{contextSegment, effortSegment, shortDirSegment, plainBranchSegment, worktreeSegment}

// render は Mode に応じた行を返す。full は 3 行を改行で繋ぎ、末尾に改行を付けない。
// now は利用上限のリセットまでの残り時間に使う。
func (v view) render(now time.Time) string {
	switch v.Mode {
	case ModeHidden:
		return ""
	case ModeCompact:
		return renderLine(v, now, compactLine)
	default:
		lines := make([]string, 0, len(fullLines))
		lines = append(lines, renderFirstLine(v, now))
		for _, segments := range fullLines[1:] {
			lines = append(lines, renderLine(v, now, segments))
		}
		return strings.Join(lines, "\n")
	}
}

// renderLine は 1 行ぶんの項目を左から組み、区切りで繋ぐ。本文の制御文字 (stdin の欄の改行など) は落とし、
// 行の数をモードだけで決める。行が幅に収まらなければ、パスを先頭から省き、それでも収まらなければ行の末尾を切る。
func renderLine(v view, now time.Time, segments []segmentFunc) string {
	return joinSegments(fitLine(lineSegments(v, now, segments), v.width()))
}

// renderFirstLine は full の 1 行目。左の項目は renderLine と同じに組み、右端に名前を寄せる。名前は左の項目より
// 先に譲る: 左の残りの幅に収まらなければ名前を … で切り、minNameRoom より狭ければ名前ごと落とす。COLUMNS が
// 分からなければ寄せる先が無いので、区切りで末尾に繋ぐ。
func renderFirstLine(v view, now time.Time) string {
	left := fitLine(lineSegments(v, now, fullLines[0]), v.width())
	line := joinSegments(left)
	names := nameSegments(v)
	if len(names) == 0 {
		return line
	}
	limit := v.width()
	if limit == 0 {
		return joinSegments(append(left, names...))
	}
	// 左と名前のあいだに少なくとも 1 桁の空白を置く。
	room := limit - claudeCodeMargin - lineWidth(left) - 1
	if room < minNameRoom {
		return line
	}
	names = fitLine(names, room)
	// fitLine が末尾の項目を切って細く残したら (絵文字と … だけなど)、その項目ごと落とす。
	if last := len(names) - 1; strings.HasSuffix(names[last].text, ellipsis) && displayWidth(names[last].text) < minNameRoom {
		names = names[:last]
	}
	if len(names) == 0 {
		return line
	}
	pad := limit - claudeCodeMargin - lineWidth(left) - lineWidth(names)
	return line + strings.Repeat(" ", pad) + joinSegments(names)
}

// lineSegments は segments のうち出す条件を満たす項目を、本文の制御文字を落として左から並べる。
func lineSegments(v view, now time.Time, segments []segmentFunc) []segment {
	parts := make([]segment, 0, len(segments))
	for _, build := range segments {
		if s, ok := build(v, now); ok {
			s.text = stripControl(s.text)
			parts = append(parts, s)
		}
	}
	return parts
}

// joinSegments は項目に色を付け、区切りで繋ぐ。
func joinSegments(parts []segment) string {
	out := make([]string, len(parts))
	for i, s := range parts {
		out[i] = s.color + s.text + reset
	}
	return strings.Join(out, separator)
}

// sessionMark と tabMark はセッション名とタブ名の項目の頭。同じ名前を 1 つに畳むときは 2 つを並べる。
const (
	sessionMark = "💬"
	tabMark     = "🪟"
)

// nameSegments は 1 行目の右端に寄せるセッション名とタブ名。片方だけでも出し、同じ文字列なら 1 つに畳む
// (rex のタブの名前は agents-daemon がセッションの作業に合わせて付けるので、揃うことがある)。
func nameSegments(v view) []segment {
	session, tab := stripControl(v.SessionName), stripControl(v.TabName)
	if session != "" && session == tab {
		return []segment{{sky, sessionMark + tabMark + " " + session}}
	}
	var parts []segment
	if session != "" {
		parts = append(parts, segment{sky, sessionMark + " " + session})
	}
	if tab != "" {
		parts = append(parts, segment{purple, tabMark + " " + tab})
	}
	return parts
}

// width は 1 行に使える桁数。0 なら上限が無い。
func (v view) width() int {
	if v.Columns == unknownColumns {
		return 0
	}
	if v.Columns > 0 {
		return v.Columns
	}
	if v.Mode == ModeCompact {
		return hiddenColumns
	}
	return compactColumns
}

// stripControl は s から制御文字を落とす。
func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

const ellipsis = "…"

// separatorWidth は区切り (色を除く) の桁数。
var separatorWidth = displayWidth(" ･ﾟ ")

// lineWidth は parts を区切りで繋いだ行の桁数。
func lineWidth(parts []segment) int {
	w := 0
	for i, s := range parts {
		if i > 0 {
			w += separatorWidth
		}
		w += displayWidth(s.text)
	}
	return w
}

// fitLine は parts を limit 桁に収める (limit が 0 なら何もしない)。まずパスの項目の先頭を … に置き換えて省き、それでも収まらなければ、
// 収まらない項目を末尾で切って … を付け、その後ろの項目を落とす。
func fitLine(parts []segment, limit int) []segment {
	over := lineWidth(parts) - limit
	if limit <= 0 || over <= 0 {
		return parts
	}
	for i, s := range parts {
		if s.isPath() && over > 0 {
			before := displayWidth(s.text)
			parts[i].text = shortenPath(s.text, before-over)
			over -= before - displayWidth(parts[i].text)
		}
	}
	if over <= 0 {
		return parts
	}
	used := 0
	for i, s := range parts {
		if i > 0 {
			used += separatorWidth
		}
		w := displayWidth(s.text)
		if used+w <= limit {
			used += w
			continue
		}
		room := limit - used - displayWidth(ellipsis)
		if room <= 0 {
			return parts[:i]
		}
		parts[i].text = truncateWidth(s.text, room) + ellipsis
		return parts[:i+1]
	}
	return parts
}

// shortenPath は `<絵文字> <パス>` の本文のパスを、先頭を … に置き換えて target 桁以下にする。絵文字と
// … とパスの最後の 1 文字は残す (target がそれより狭ければ、その長さで止める)。
func shortenPath(text string, target int) string {
	head, path, ok := strings.Cut(text, " ")
	if !ok {
		return text
	}
	head += " "
	runes := []rune(path)
	for i := 1; i < len(runes); i++ {
		short := head + ellipsis + string(runes[i:])
		if displayWidth(short) <= target || i == len(runes)-1 {
			return short
		}
	}
	return text
}

// truncateWidth は s の先頭から limit 桁までを返す。
func truncateWidth(s string, limit int) string {
	w := 0
	for i, r := range s {
		w += runeWidth(r)
		if w > limit {
			return s[:i]
		}
	}
	return s
}

// displayWidth は s の端末での桁数の見積もり。全角と絵文字を 2 桁、ほかを 1 桁と数える (少なめに数えない)。
func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

func runeWidth(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115F, // ハングルの字母
		r >= 0x2300 && r <= 0x23FF, // ⏳ などの記号
		r >= 0x2600 && r <= 0x27BF, // ⚡ ✨ などの絵文字
		r >= 0x2E80 && r <= 0xA4CF, // CJK
		r >= 0xAC00 && r <= 0xD7A3, // ハングル
		r >= 0xF900 && r <= 0xFAFF,
		r >= 0xFE30 && r <= 0xFE4F,
		r >= 0xFF00 && r <= 0xFF60, // 全角の英数 (半角カナは 1 桁)
		r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x1F000: // 絵文字と CJK の拡張
		return 2
	default:
		return 1
	}
}

// levelColor は使用率 (0..100) を色にする。context・5 時間ウィンドウ・月額上限で共通の閾値。
// 月額上限はハードストップ (超えると次のリセットか admin の引き上げまで止まる) なので、
// 利用上限と同じ閾値で寄せる。
func levelColor(percent int) string {
	switch {
	case percent < 50:
		return green
	case percent < 80:
		return orange
	default:
		return red
	}
}

// --- 1 行目: 何で動いているか ---

func modelSegment(v view, _ time.Time) (segment, bool) {
	return segment{pink, "🌸 " + v.Model + " " + modelEmoji(v.Model)}, true
}

// modelEmoji はモデル名から絵文字を選ぶ。"Opus 4.7" / "claude-opus-4-8[1m]" など形式が揺れるため
// 大小文字を無視する。
func modelEmoji(model string) string {
	lower := strings.ToLower(model)
	switch {
	case strings.Contains(lower, "opus"):
		return "💎"
	case strings.Contains(lower, "sonnet"):
		return "🎵"
	case strings.Contains(lower, "haiku"):
		return "🍃"
	default:
		return "🤖"
	}
}

// effortColors は effort level の色。低いほど淡く、高いほど熱く。未知の値は灰色。
var effortColors = map[string]string{
	"low":    gray,
	"medium": sky,
	"high":   green,
	"xhigh":  orange,
	"max":    red,
}

func effortSegment(v view, _ time.Time) (segment, bool) {
	if v.Effort == "" {
		return segment{}, false
	}
	color, ok := effortColors[v.Effort]
	if !ok {
		color = gray
	}
	return segment{color, "⚡ " + v.Effort}, true
}

func outputStyleSegment(v view, _ time.Time) (segment, bool) {
	if v.OutputStyle == "" || v.OutputStyle == "default" {
		return segment{}, false
	}
	return segment{purple, "🎀 " + v.OutputStyle}, true
}

func versionSegment(v view, _ time.Time) (segment, bool) {
	if v.Version == "" {
		return segment{}, false
	}
	return segment{gray, "🐣 v" + v.Version}, true
}

// --- 2 行目: どれだけ使ったか ---

func contextSegment(v view, _ time.Time) (segment, bool) {
	return segment{levelColor(v.ContextPercent), fmt.Sprintf("🧠 %dk (%d%%)", v.ContextTokens/1000, v.ContextPercent)}, true
}

// cc-premise: 2.1.316 statusline rate_limits は five_hour と seven_day を個別に省く
//
// rateLimitSegment は 5 時間 / 7 日ウィンドウの使用率。どちらかが届いたセッションにだけ出す。
// 5 時間ウィンドウの無いプラン (認証済みの Ultra) では seven_day だけが届く。
// 色は 5 時間ウィンドウがあればその使用率 (先に詰まるのはこちら)、無ければ 7 日ウィンドウの使用率に従う。
func rateLimitSegment(v view, now time.Time) (segment, bool) {
	if v.FiveHourPercent == nil {
		if v.SevenDayPercent == nil {
			return segment{}, false
		}
		return segment{levelColor(*v.SevenDayPercent), fmt.Sprintf("⏳ 7d %d%%", *v.SevenDayPercent)}, true
	}
	text := fmt.Sprintf("⏳ 5h %d%%", *v.FiveHourPercent)
	if v.FiveHourResetsAt != nil {
		text += " (↻" + formatCountdown(v.FiveHourResetsAt.Sub(now)) + ")"
	}
	if v.SevenDayPercent != nil {
		text += fmt.Sprintf(" 7d %d%%", *v.SevenDayPercent)
	}
	return segment{levelColor(*v.FiveHourPercent), text}, true
}

// formatCountdown は残り時間を "1h52m" か "47m" にする。過ぎていれば "0m"。
func formatCountdown(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if h > 0 {
		return fmt.Sprintf("%dh%dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

func costSegment(v view, _ time.Time) (segment, bool) {
	return segment{gray, fmt.Sprintf("💰 $%.2f", v.Cost)}, true
}

func daySpendSegment(v view, _ time.Time) (segment, bool) {
	if v.Spend == nil {
		return segment{}, false
	}
	return segment{gray, fmt.Sprintf("📅 $%.2f", v.Spend.Day)}, true
}

// monthSpendSegment は当月の消費と月額上限。claude.ai と connectors の消費を含まない過小評価なので
// ~ を付けて概算だと示す。
func monthSpendSegment(v view, _ time.Time) (segment, bool) {
	if v.Spend == nil {
		return segment{}, false
	}
	percent := 0
	if v.Spend.Cap > 0 {
		percent = roundPercent(v.Spend.Month / float64(v.Spend.Cap) * 100)
	}
	return segment{levelColor(percent), fmt.Sprintf("🧾 ~$%.2f / $%s (%d%%)", v.Spend.Month, formatCap(v.Spend.Cap), percent)}, true
}

// formatCap は月額上限を "10k" / "1.5k" / "300" にする。
func formatCap(capUSD int) string {
	if capUSD >= 1000 {
		return fmt.Sprintf("%gk", float64(capUSD)/1000)
	}
	return fmt.Sprintf("%d", capUSD)
}

// --- 3 行目: どこに居るか ---

// dirColor は起動元の外に居るとき orange にして可視化する。
func dirColor(v view) string {
	if outsideProject(v.CurrentDir, v.ProjectDir) {
		return orange
	}
	return sky
}

func dirSegment(v view, _ time.Time) (segment, bool) {
	return segment{dirColor(v), dirMark + collapseHome(v.CurrentDir, v.Home)}, true
}

// shortDirSegment は compact 用。フルパスをやめて末尾 1 要素にする。
func shortDirSegment(v view, _ time.Time) (segment, bool) {
	dir := collapseHome(v.CurrentDir, v.Home)
	if base := filepath.Base(dir); base != "." && base != string(filepath.Separator) {
		dir = base
	}
	return segment{dirColor(v), dirMark + dir}, true
}

// collapseHome は home 配下のパスの先頭を ~ にする。
func collapseHome(dir, home string) string {
	if home == "" {
		return dir
	}
	if dir == home {
		return "~"
	}
	if strings.HasPrefix(dir, home+"/") {
		return "~" + dir[len(home):]
	}
	return dir
}

func branchSegment(v view, _ time.Time) (segment, bool) {
	if v.Branch == "" {
		return segment{}, false
	}
	return segment{green, "🌿 " + v.Branch + " ✨"}, true
}

// plainBranchSegment は compact 用。飾りを落とす。
func plainBranchSegment(v view, _ time.Time) (segment, bool) {
	if v.Branch == "" {
		return segment{}, false
	}
	return segment{green, "🌿 " + v.Branch}, true
}

// worktreeSegment は linked worktree 名。Claude Code が workspace.git_worktree で渡す。
func worktreeSegment(v view, _ time.Time) (segment, bool) {
	if v.Worktree == "" {
		return segment{}, false
	}
	return segment{purple, "🌲 " + v.Worktree}, true
}

// homeSegment は起動元プロジェクト (「ホーム」)。cwd が外に居るときだけ、名前と branch を添えて
// 2 つの世界を一目で見せる。
func homeSegment(v view, _ time.Time) (segment, bool) {
	if !outsideProject(v.CurrentDir, v.ProjectDir) {
		return segment{}, false
	}
	return segment{gray, "🏠 " + filepath.Base(v.ProjectDir) + " (" + v.ProjectBranch + ")"}, true
}
