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

# The no-argument tests run in a timezone where it is currently about noon, so
# "today" cannot roll over while they run. (POSIX TZ offsets are west of UTC.)
export TZ="TST$((10#$(date -u +%H) - 12))"
today="$(date +v%Y.%m.%d)"

# release_default EXPECTED — run without a version; EXPECTED must be announced
# and reach origin.
release_default() {
  out="$("$RELEASE" 2>&1)" || fail "no-argument release failed:
$out"
  grep -qw -- "releasing $1" <<<"$out" || fail "expected $1 to be chosen. Output:
$out"
  git ls-remote --exit-code --tags origin "refs/tags/$1" >/dev/null ||
    fail "tag $1 did not reach origin"
}

# fresh_repo NAME — cd into a new repository with its own empty origin, so tags
# from earlier tests (which may include today's date) don't count.
fresh_repo() {
  git init -q --bare "$WORK_DIR/$1.git" || fail "git init --bare"
  git init -q "$WORK_DIR/$1" || fail "git init"
  cd "$WORK_DIR/$1" || fail "cd"
  git commit -q --allow-empty -m init || fail "git commit"
  git remote add origin "$WORK_DIR/$1.git"
}

fresh_repo sameday
echo "== test 4: with no version, today's date is released, then .1, .2 =="
release_default "$today"
release_default "$today.1"
release_default "$today.2"
# fresh_repo NAME — cd into a new repository with its own empty origin, so tags
# from earlier tests (which may include today's date) don't count.
fresh_repo() {
  git init -q --bare "$WORK_DIR/$1.git" || fail "git init --bare"
  git init -q "$WORK_DIR/$1" || fail "git init"
  cd "$WORK_DIR/$1" || fail "cd"
  git commit -q --allow-empty -m init || fail "git commit"
  git remote add origin "$WORK_DIR/$1.git"
}

fresh_repo sameday
echo "== test 4: PASS =="

echo "== test 5: tags that are only on origin count, and gaps are not reused =="
git push -q origin "HEAD:refs/tags/$today.9" || fail "push"
[[ -z "$(git tag --list "$today.9")" ]] || fail "setup: $today.9 should not be local"
release_default "$today.10"
echo "== test 5: PASS =="

echo "== test 6: tags that are only local count =="
git tag "$today.20" || fail "git tag"
release_default "$today.21"
echo "== test 6: PASS =="

echo "== test 7: a later suffix alone still counts as today being released =="
fresh_repo suffixonly
git push -q origin "HEAD:refs/tags/$today.3" || fail "push"
release_default "$today.4"
echo "== test 7: PASS =="

echo "== test 8: today is the local date, not UTC =="
# These zones are 26 hours apart, so their dates always differ.
for zone in "TST-14" "TST12"; do
  # Separate origins: a tag from the zone that is ahead would otherwise win.
  fresh_repo "zone$zone"
  before="$(TZ="$zone" date +v%Y.%m.%d)"
  out="$(TZ="$zone" "$RELEASE" 2>&1)" || fail "release in $zone failed:
$out"
  after="$(TZ="$zone" date +v%Y.%m.%d)"
  grep -Eq "releasing ($before|$after)(\.[0-9]+)?$" <<<"$out" ||
    fail "expected the date in $zone ($before). Output:
$out"
done
echo "== test 8: PASS =="

echo "== test 8b: a release dated after today keeps later releases after it =="
fresh_repo future
git push -q origin "HEAD:refs/tags/v2999.01.02" || fail "push"
release_default "v2999.01.02.1"
echo "== test 8b: PASS =="

echo "== test 9: a dirty tree is not released =="
tags_before="$(git ls-remote --tags origin)"
touch dirty
if out="$("$RELEASE" 2>&1)"; then
  fail "expected a dirty tree to be rejected. Output:
$out"
fi
rm dirty
[[ "$(git ls-remote --tags origin)" == "$tags_before" ]] || fail "a dirty tree was tagged"
echo "== test 9: PASS =="

echo "== test 10: nothing is tagged when origin cannot be queried =="
git remote set-url origin "$WORK_DIR/missing.git"
tags_before="$(git tag)"
if out="$("$RELEASE" 2>&1)"; then
  fail "expected an unreachable origin to fail. Output:
$out"
fi
grep -q "cannot query tags on origin" <<<"$out" || fail "unclear failure:
$out"
[[ "$(git tag)" == "$tags_before" ]] || fail "a tag was created"
echo "== test 10: PASS =="

echo "release_test.sh: PASSED"
