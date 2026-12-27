#!/usr/bin/env bash
# Offline test harness for scripts/ci-release.sh. Each "run" is a fresh clone of
# a local bare `origin` at the triggering commit, as actions/checkout gives the
# workflow, and uses the real release and bump scripts committed there.
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ENV_FILE=deploy/percival/lineleader.env

fail() {
  echo "ci-release_test.sh: FAILED — $*" >&2
  [[ -n "${OUT:-}" ]] && echo "last output:
$OUT" >&2
  exit 1
}

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.invalid
export GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.invalid
# A timezone where it is about noon, so "today" cannot roll over mid-test.
export TZ="TST$((10#$(date -u +%H) - 12))"
today="$(date +v%Y.%m.%d)"

ORIGIN="$WORK_DIR/origin.git"
DEV="$WORK_DIR/dev"
OUT=""

# new_world — an origin whose main has v0.10.0 deployed, as the real one does.
new_world() {
  rm -rf "$ORIGIN" "$DEV"
  git init -q --bare -b main "$ORIGIN" || fail "init origin"
  git init -q -b main "$DEV" || fail "init dev"
  cd "$DEV" || fail "cd"
  git remote add origin "$ORIGIN"
  mkdir -p scripts/lib deploy/percival
  cp "$SCRIPT_DIR"/{ci-release,release,bump-deployed-version}.sh scripts/
  cp "$SCRIPT_DIR/lib/version.sh" scripts/lib/
  echo "LINELEADER_VERSION=v0.10.0" >"$ENV_FILE"
  commit main.go one
  git tag -a v0.10.0 -m v0.10.0
  git push -q origin v0.10.0 main || fail "push"
}

# commit FILE CONTENT — commit in the developer's clone; prints nothing.
commit() {
  mkdir -p "$(dirname "$DEV/$1")"
  echo "$2" >"$DEV/$1"
  { git -C "$DEV" add -A && git -C "$DEV" commit -qm "change $1"; } || fail "commit $1"
}

# merge FILE CONTENT — commit on the latest main and push; sets SHA.
merge() {
  git -C "$DEV" pull -q --rebase origin main || fail "pull"
  commit "$1" "$2"
  git -C "$DEV" push -q origin main || fail "push main"
  SHA="$(git -C "$DEV" rev-parse HEAD)"
}

# rollback VERSION — what a person does to roll back; sets SHA.
rollback() {
  merge "$ENV_FILE" "LINELEADER_VERSION=$1"
}

# checkout REV — a new runner's checkout.
checkout() {
  rm -rf "$WORK_DIR/runner"
  git clone -q "$ORIGIN" "$WORK_DIR/runner" || fail "clone"
  git -C "$WORK_DIR/runner" checkout -q --detach "$1" || fail "checkout $1"
}

# run_tag REV [EVENT REF] — the tag job; sets VERSION.
run_tag() {
  checkout "$1"
  : >"$WORK_DIR/output"
  OUT="$(cd "$WORK_DIR/runner" && GITHUB_EVENT_NAME="${2:-push}" GITHUB_REF="${3:-refs/heads/main}" \
    GITHUB_OUTPUT="$WORK_DIR/output" scripts/ci-release.sh tag 2>&1)" || fail "tag job failed"
  VERSION="$(sed -n 's/^version=//p' "$WORK_DIR/output")"
}

# run_deploy REV VERSION [EVENT REF] — the deploy job.
run_deploy() {
  checkout "$1"
  OUT="$(cd "$WORK_DIR/runner" && GITHUB_EVENT_NAME="${3:-push}" GITHUB_REF="${4:-refs/heads/main}" \
    scripts/ci-release.sh deploy "$2" 2>&1)" || fail "deploy job failed"
}

# release_run REV — a whole automatic run.
release_run() {
  run_tag "$1"
  [[ -z "$VERSION" ]] || run_deploy "$1" "$VERSION"
}

deployed() {
  git -C "$ORIGIN" show "main:$ENV_FILE" | sed -n 's/^LINELEADER_VERSION=//p'
}

expect_version() {
  [[ "$VERSION" == "$1" ]] || fail "$2: expected version '$1', got '$VERSION'"
}

expect_deployed() {
  [[ "$(deployed)" == "$1" ]] || fail "$2: expected $1 deployed, got $(deployed)"
}

tag_count() {
  git -C "$ORIGIN" tag | wc -l
}

echo "== a code merge is tagged (annotated, on that commit) and deployed =="
new_world
merge main.go two
code="$SHA"
release_run "$code"
expect_version "$today" "first release"
expect_deployed "$today" "first release"
[[ "$(git -C "$ORIGIN" cat-file -t "$today")" == tag ]] || fail "tag is not annotated"
[[ "$(git -C "$ORIGIN" rev-parse "$today^{commit}")" == "$code" ]] || fail "tag is on the wrong commit"

echo "== re-running that run, or running on its bump commit, releases nothing =="
release_run "$code"
expect_version "" "re-run"
release_run "$(git -C "$ORIGIN" rev-parse main)"
expect_version "" "bump commit"

echo "== docs, tests and tooling release nothing =="
for path in README.md deploy/README.md docs/x/plan.html internal/a_test.go \
  scripts/testdata/y .beads/issues.jsonl .gitignore; do
  merge "$path" changed
  release_run "$SHA"
  expect_version "" "$path"
done

echo "== other paths, including ones that only might matter, do =="
n=0
for path in data/point-charts/a.json deploy/percival/docker-compose.yml Dockerfile; do
  merge "$path" changed
  release_run "$SHA"
  n=$((n + 1))
  expect_version "$today.$n" "$path"
  expect_deployed "$today.$n" "$path"
done

echo "== code whose run failed or never ran goes out with the next push, even docs =="
new_world
merge main.go untested
merge README.md docs
release_run "$SHA"
expect_deployed "$today" "catch-up"

echo "== a re-run after a failed build reuses the tag =="
new_world
merge main.go two
run_tag "$SHA"
expect_version "$today" "tag"
run_tag "$SHA"
expect_version "$today" "re-run"
[[ "$(tag_count)" -eq 2 ]] || fail "a second tag was cut"

echo "== an older run never replaces a newer release =="
new_world
merge main.go two
old="$SHA"
merge main.go three
new="$SHA"
release_run "$new"
release_run "$old"
expect_version "" "older run after newer"
expect_deployed "$today" "older run after newer"

new_world
merge main.go two
old="$SHA"
run_tag "$old"
old_version="$VERSION" # tagged, then its build failed
merge main.go three
release_run "$SHA"
new_version="$VERSION"
run_deploy "$old" "$old_version" # "re-run failed jobs" much later
expect_deployed "$new_version" "late deploy of an older run"

echo "== main moving during a run does not lose the bump or the merge =="
new_world
merge main.go two
run_tag "$SHA"
running="$SHA"
merge other.go meanwhile
run_deploy "$running" "$VERSION"
expect_deployed "$today" "merge during run"
git -C "$ORIGIN" cat-file -e main:other.go || fail "merge was lost"
release_run "$SHA"
expect_deployed "$today.1" "the merge made during the run"

echo "== a push that loses a race is retried =="
new_world
merge main.go two
run_tag "$SHA"
cat >"$ORIGIN/hooks/pre-receive" <<HOOK
#!/bin/sh
[ -e "$WORK_DIR/raced" ] && exit 0
touch "$WORK_DIR/raced"
exit 1
HOOK
chmod +x "$ORIGIN/hooks/pre-receive"
run_deploy "$SHA" "$VERSION"
[[ -e "$WORK_DIR/raced" ]] || fail "setup: the hook did not run"
expect_deployed "$today" "retried push"

echo "== a rollback stays until new app code is merged =="
new_world
merge main.go bad
bad="$SHA"
release_run "$bad"
rollback v0.10.0
rolled="$SHA"
release_run "$rolled"
expect_version "" "rollback commit"
merge README.md docs
release_run "$SHA"
expect_version "" "docs after rollback"
release_run "$bad"
expect_version "" "re-run of the rolled-back release"
run_deploy "$bad" "$today"
expect_deployed v0.10.0 "late deploy of the rolled-back release"
merge main.go fix
release_run "$SHA"
expect_deployed "$today.1" "fix after rollback"

echo "== a rollback holds against runs for code merged before it =="
new_world
merge main.go bad
release_run "$SHA"
merge main.go more
more="$SHA"
run_tag "$more" # in flight when someone rolls back
more_version="$VERSION"
rollback v0.10.0
rolled="$SHA"
run_deploy "$more" "$more_version"
expect_deployed v0.10.0 "in-flight deploy"
release_run "$more"
expect_version "" "queued run"
release_run "$rolled"
expect_version "" "rollback commit with unreleased code before it"
expect_deployed v0.10.0 "rollback"

echo "== a rollback merged through a pull request holds too =="
new_world
merge main.go bad
release_run "$SHA"
git -C "$DEV" pull -q --rebase origin main
git -C "$DEV" switch -qc rollback
commit "$ENV_FILE" LINELEADER_VERSION=v0.10.0
git -C "$DEV" switch -q main
merge main.go merged-while-the-pr-was-open
git -C "$DEV" merge -q --no-ff rollback -m "merge rollback" || fail "merge"
git -C "$DEV" push -q origin main || fail "push"
release_run "$(git -C "$DEV" rev-parse HEAD)"
expect_version "" "rollback PR"
expect_deployed v0.10.0 "rollback PR"

echo "== a tag pushed by hand is built and deployed, even during a rollback =="
new_world
merge main.go two
release_run "$SHA"
rollback v0.10.0
{ git -C "$DEV" tag -a "$today.1" -m hand && git -C "$DEV" push -q origin "$today.1"; } || fail "tag"
run_tag "$SHA" push "refs/tags/$today.1"
expect_version "$today.1" "hand tag"
run_deploy "$SHA" "$VERSION" push "refs/tags/$today.1"
expect_deployed "$today.1" "hand tag"

echo "== but not one naming an older version, or newer version on older code =="
run_deploy "$SHA" "$today" workflow_dispatch "refs/tags/$today"
expect_deployed "$today.1" "old tag dispatched"
git -C "$DEV" push -q origin "v0.10.0^{commit}:refs/tags/$today.2" || fail "tag"
run_deploy v0.10.0 "$today.2" push "refs/tags/$today.2"
expect_deployed "$today.1" "newer name on older code"

echo "== dispatch on main releases unreleased code; on other branches, nothing =="
new_world
merge main.go two
run_tag "$SHA" workflow_dispatch refs/heads/feature
expect_version "" "dispatch on a branch"
run_tag "$SHA" workflow_dispatch refs/heads/main
expect_version "$today" "dispatch on main"

echo "== a shallow checkout is refused rather than misjudged =="
git clone -q --depth 1 "file://$ORIGIN" "$WORK_DIR/shallow" || fail "shallow clone"
if OUT="$(cd "$WORK_DIR/shallow" && GITHUB_OUTPUT=/dev/null scripts/ci-release.sh tag 2>&1)"; then
  fail "expected a shallow checkout to fail"
fi

echo "ci-release_test.sh: PASSED"
