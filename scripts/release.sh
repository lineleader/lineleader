#!/usr/bin/env bash
# release.sh — tag a version and hand off to CI, which builds and publishes
# the image (this script never builds or pushes Docker images itself; see
# .github/workflows/release.yml).
#
# Usage:
#   scripts/release.sh [<version>]
#
#   <version>   the Date-Ver (https://date-ver.com) tag to release:
#               vYYYY.MM.DD, e.g. v2026.12.27, with .N for a same-day
#               re-release, e.g. v2026.12.27.1
#
#   Without <version>, releases today's date (local time), or the next .N if
#   today already has a release tag here or on origin. If a release tag is
#   dated later than today (CI releases use the UTC date), that date is used,
#   so that a new release always sorts after every earlier one.
set -euo pipefail

# shellcheck source-path=SCRIPTDIR source=lib/version.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/version.sh"

usage() {
  cat <<'EOF'
Usage: scripts/release.sh [<version>]

  <version>   Date-Ver tag to release: vYYYY.MM.DD, e.g. v2026.12.27,
              or v2026.12.27.1 for a same-day re-release.
              Default: today's date (local time), or the next .N if today
              already has a release tag here or on origin; never earlier
              than the newest release tag's date
EOF
}

# next_version DATE_TAG — print DATE_TAG, or if it or a DATE_TAG.N exists
# locally or on origin, DATE_TAG.<highest + 1>. Gaps are never reused. A
# release tag dated after DATE_TAG replaces it: CD only deploys versions that
# sort after those already deployed.
next_version() {
  local base="$1" local_tags remote_tags ref highest=-1 n
  local_tags="$(git tag --list)" || return 1
  if ! remote_tags="$(git ls-remote --tags origin)"; then
    echo "release: cannot query tags on origin, so today's next version is unknown" >&2
    return 1
  fi
  while read -r ref; do
    ref="${ref##*refs/tags/}"
    ref="${ref%'^{}'}"
    # Both are zero-padded vYYYY.MM.DD, so string order is date order.
    if is_datever "$ref" && [[ "${ref:0:11}" > "$base" ]]; then
      base="${ref:0:11}"
    fi
  done <<<"$local_tags"$'\n'"$remote_tags"
  while read -r ref; do
    ref="${ref##*refs/tags/}"
    ref="${ref%'^{}'}"
    if [[ "$ref" == "$base" ]]; then
      n=0
    elif [[ "$ref" == "$base".* && "${ref#"$base".}" =~ ^[1-9][0-9]*$ ]]; then
      n="${ref#"$base".}"
    else
      continue
    fi
    ((n > highest)) && highest=$n
  done <<<"$local_tags"$'\n'"$remote_tags"
  if ((highest < 0)); then
    echo "$base"
  else
    echo "$base.$((highest + 1))"
  fi
}

if [[ $# -gt 1 ]]; then
  echo "release: too many arguments" >&2
  usage >&2
  exit 1
fi

if [[ $# -eq 1 ]] && ! is_datever "$1"; then
  echo "release: invalid version '$1' — expected vYYYY.MM.DD[.N] with a real date, e.g. v2026.12.27" >&2
  usage >&2
  exit 1
fi

if [[ -n "$(git status --porcelain)" ]]; then
  echo "release: working tree is dirty; commit or stash changes before releasing" >&2
  exit 1
fi

if [[ $# -eq 1 ]]; then
  version="$1"
else
  version="$(next_version "$(date +v%Y.%m.%d)")" || exit 1
  echo "release: no version given; releasing $version"
fi

if git rev-parse "$version" >/dev/null 2>&1; then
  echo "release: tag $version already exists" >&2
  exit 1
fi

git tag -a "$version" -m "Release $version"
git push origin "$version"

cat <<EOF

==> Tag $version pushed to origin.

GitHub Actions is now building and publishing:
    ghcr.io/lineleader/lineleader:$version

Watch the build with:
    gh run watch

That's the whole release. Once the build finishes, the same workflow
commits the LINELEADER_VERSION bump to deploy/percival/lineleader.env on
main itself (as github-actions[bot], via
scripts/bump-deployed-version.sh) — no manual edit needed. dockhand polls
the lineleader git stack on a cron and redeploys once it sees that
commit on main. See deploy/README.md for the full flow, including a
gotcha: if LINELEADER_VERSION is also set as a dockhand stack variable,
that value overrides the repo file and the bump will appear to do
nothing.

If you ever need to point dockhand at a version without cutting a new
tag (e.g. a rollback to an already-published image), bump it manually:

    ./scripts/bump-deployed-version.sh $version
    git commit -am "chore(deploy): release $version"
    git push

(deploy/percival/docker-compose.yml interpolates LINELEADER_VERSION into
the image tag, so the compose file itself never needs editing.)
EOF
