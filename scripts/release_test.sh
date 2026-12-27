#!/usr/bin/env bash
# Offline test harness for scripts/release.sh. Runs the real script in a
# throwaway repository whose `origin` is a local bare repository, so tags are
# really created and pushed but nothing leaves this machine.
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RELEASE="$SCRIPT_DIR/release.sh"

fail() {
  echo "release_test.sh: FAILED — $*" >&2
  exit 1
}

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

# Ignore the developer's git config (signing, hooks, URL rewrites).
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.invalid
export GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.invalid

git init -q --bare "$WORK_DIR/origin.git" || fail "git init --bare"
git init -q "$WORK_DIR/repo" || fail "git init"
cd "$WORK_DIR/repo" || fail "cd"
git commit -q --allow-empty -m init || fail "git commit"
git remote add origin "$WORK_DIR/origin.git"

echo "== test 1: anything but a real Date-Ver date is rejected and not tagged =="
for bad_version in "v0.11.0" "2026.12.27" "v2026.1.05" "v2026.02.29" "v2100.02.29" \
  "v2026.00.10" "v2026.13.01" "v2026.04.31" "v2026.12.00" "v2026.12.27.0" \
  "v2026.12.27.01" "v2026.12.27-rc1" "v20261227"; do
  if out="$("$RELEASE" "$bad_version" 2>&1)"; then
    fail "expected '$bad_version' to be rejected. Output:
$out"
  fi
done
[[ -z "$(git tag)" && -z "$(git ls-remote --tags origin)" ]] || fail "a rejected version was tagged"
echo "== test 1: PASS =="

echo "== test 2: Date-Ver versions, including same-day re-releases, are tagged and pushed =="
for good_version in "v2026.12.27" "v2026.12.27.1" "v2026.08.09" "v2028.02.29" "v2000.02.29"; do
  out="$("$RELEASE" "$good_version" 2>&1)" || fail "'$good_version' was rejected:
$out"
  git ls-remote --exit-code --tags origin "refs/tags/$good_version" >/dev/null ||
    fail "tag $good_version did not reach origin"
done
echo "== test 2: PASS =="

echo "== test 3: an existing tag is not released again =="
if out="$("$RELEASE" "v2026.12.27" 2>&1)"; then
  fail "expected a duplicate tag to be rejected. Output:
$out"
fi
echo "== test 3: PASS =="

echo "release_test.sh: PASSED"
