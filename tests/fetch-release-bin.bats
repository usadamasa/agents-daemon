#!/usr/bin/env bats
# hooks/fetch-release-bin.sh と、それを呼ぶ build-daemon.sh の分岐を検証する。
#
# Release から取ったバイナリは、plugin と一緒に配る release-binaries.sha256 と合うときだけ使う。
# 合わない物を置かないことと、使えないときに今までどおり go build へ進むことを見る。

bats_require_minimum_version 1.5.0

setup() {
  load lib/hook-test-helpers
  load lib/daemon-fixtures
  setup_daemon_fixture
  install_fake_go

  # plugin の最小の写し。hook は自分の位置から plugin root を決めるので、sha256 の一覧と version を差し替えられる
  PLUGIN="$TEST_TMPDIR/plugin"
  mkdir -p "$PLUGIN/.claude-plugin"
  cp -R "$REPO_ROOT/hooks" "$PLUGIN/hooks"
  printf '{\n  "name": "agents-daemon",\n  "version": "2026.0102.3"\n}\n' >"$PLUGIN/.claude-plugin/plugin.json"
  FETCH="$PLUGIN/hooks/fetch-release-bin.sh"
  BUILD="$PLUGIN/hooks/build-daemon.sh"

  export CURL_CALLS="$TEST_TMPDIR/curl.calls"
  export RELEASE_BODY="$TEST_TMPDIR/release-body"
  # Release の物の代役: 呼ばれた引数を released.calls へ記録する daemon
  make_fake_daemon "$TEST_TMPDIR/released.calls" "$RELEASE_BODY"

  local tool
  for tool in sha256sum cat; do
    ln -s "$(command -v "$tool")" "$FIXTURE_PATH/$tool"
  done
  # curl の代役: URL を記録し、CURL_FAIL が無ければ RELEASE_BODY を --output の先へ写す
  cat >"$FIXTURE_PATH/curl" <<'EOF'
#!/bin/bash
dest=""; url=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --output) dest="$2"; shift 2 ;;
    --proto | --proto-redir | --connect-timeout | --max-time) shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
echo "$url" >>"$CURL_CALLS"
if [ -n "${CURL_FAIL:-}" ]; then
  echo "curl: (22) The requested URL returned error: 404" >&2
  exit 22
fi
cat "$RELEASE_BODY" >"$dest"
EOF
  chmod +x "$FIXTURE_PATH/curl"
}

teardown() {
  teardown_daemon_fixture
}

# list_release は RELEASE_BODY の sha256 を、全 platform の名前で release-binaries.sha256 に並べる。
list_release() {
  local sum platform
  sum=$(sha256sum "$RELEASE_BODY")
  for platform in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
    printf '%s  agents-daemon-%s\n' "${sum%% *}" "$platform"
  done >"$PLUGIN/release-binaries.sha256"
}

@test "fetch: sha256 が合えば DEST に置き、タグは plugin の版で引く" {
  list_release
  PATH="$FIXTURE_PATH" run_hook --separate-stderr "$FETCH" agents-daemon "$TEST_TMPDIR/out"
  [ "$status" -eq 0 ]
  [ -x "$TEST_TMPDIR/out" ]
  cmp "$TEST_TMPDIR/out" "$RELEASE_BODY"
  [[ "$(<"$CURL_CALLS")" == "https://github.com/usadamasa/agents-daemon/releases/download/2026.0102.3/agents-daemon-"* ]]
}

@test "fetch: Release の物が入れ替わっていて sha256 が合わなければ、DEST に残さず 1 で終わる" {
  list_release
  make_fake_daemon "$TEST_TMPDIR/tampered.calls" "$RELEASE_BODY"
  PATH="$FIXTURE_PATH" run_hook --separate-stderr "$FETCH" agents-daemon "$TEST_TMPDIR/out"
  [ "$status" -eq 1 ]
  [[ "$stderr" == *"does not match release-binaries.sha256"* ]]
  [ ! -e "$TEST_TMPDIR/out" ]
}

@test "fetch: 取れなければ DEST に残さず 1 で終わる" {
  list_release
  CURL_FAIL=1 PATH="$FIXTURE_PATH" run_hook --separate-stderr "$FETCH" agents-daemon "$TEST_TMPDIR/out"
  [ "$status" -eq 1 ]
  [[ "$stderr" == *"cannot download"* ]]
  [ ! -e "$TEST_TMPDIR/out" ]
}

@test "fetch: release-binaries.sha256 が無ければ、取りに行かずに 1 で終わる" {
  PATH="$FIXTURE_PATH" run_hook --separate-stderr "$FETCH" agents-daemon "$TEST_TMPDIR/out"
  [ "$status" -eq 1 ]
  [ ! -e "$CURL_CALLS" ]
}

@test "build-daemon: Release の物が合えば、go を呼ばずに置いて stamp を書き、起動する" {
  list_release
  PATH="$FIXTURE_PATH" run_hook "$BUILD" --artifact-only
  [ "$status" -eq 0 ]
  cmp "$BIN" "$RELEASE_BODY"
  [ "$(<"$STAMP")" = "2026.0102.3" ]
  [ ! -e "$TEST_TMPDIR/go.calls" ]
  grep -qx -- "daemon --ensure" "$TEST_TMPDIR/released.calls"
  [ ! -d "$LOCK" ]
  [ -z "$(find "$BIN_DIR" -name '.agents-daemon.*')" ]
}

@test "build-daemon: Release の物が合わなければ使わず、go で建てた物を置く" {
  list_release
  make_fake_daemon "$TEST_TMPDIR/tampered.calls" "$RELEASE_BODY"
  PATH="$FIXTURE_PATH" run_hook "$BUILD" --artifact-only
  [ "$status" -eq 0 ]
  [[ "$output" == *"does not match release-binaries.sha256"* ]]
  grep -q -- " ./cmd/agents-daemon" "$TEST_TMPDIR/go.calls"
  # 起動されたのは go の代役が作った daemon で、Release から来た物ではない
  grep -qx -- "daemon --ensure" "$TEST_TMPDIR/daemon.calls"
  [ ! -e "$TEST_TMPDIR/tampered.calls" ]
  [ "$(<"$STAMP")" = "2026.0102.3" ]
  [ -z "$(find "$BIN_DIR" -name '.agents-daemon.*')" ]
}

@test "build-daemon: Release の物を使えず go も無ければ、何も置かずに失敗する" {
  list_release
  rm "$FIXTURE_PATH/go"
  CURL_FAIL=1 PATH="$FIXTURE_PATH" run_hook "$BUILD" --artifact-only
  [ "$status" -ne 0 ]
  [[ "$output" == *"go not found"* ]]
  [ ! -e "$BIN" ]
  [ ! -e "$STAMP" ]
  [ -z "$(find "$BIN_DIR" -name '.agents-daemon.*')" ]
}

@test "build-daemon: AGENTS_DAEMON_BUILD_FROM_SOURCE があれば、Release を見ずに go で建てる" {
  list_release
  AGENTS_DAEMON_BUILD_FROM_SOURCE=1 PATH="$FIXTURE_PATH" run_hook "$BUILD" --artifact-only
  [ "$status" -eq 0 ]
  [ ! -e "$CURL_CALLS" ]
  grep -q -- " ./cmd/agents-daemon" "$TEST_TMPDIR/go.calls"
  [ ! -e "$TEST_TMPDIR/released.calls" ]
}
