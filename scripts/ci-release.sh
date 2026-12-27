#!/usr/bin/env bash
# ci-release.sh — the decisions behind continuous deployment
# (.github/workflows/release.yml). Run inside GitHub Actions, in a full (not
# shallow) checkout of this repository.
#
# Usage:
#   scripts/ci-release.sh tag
#       Pick the version this run should build, tagging HEAD with
#       scripts/release.sh if needed, and append `version=<version>` to
#       $GITHUB_OUTPUT. The version is empty when there is nothing to release.
#   scripts/ci-release.sh deploy <version>
#       Commit <version> to deploy/percival/lineleader.env on main and push,
#       unless that would replace a newer release or override a rollback.
#
# Reads GITHUB_EVENT_NAME and GITHUB_REF. A push to main is an automatic
# release; a tag ref or a workflow_dispatch is a person asking for one.
#
# Nothing here trusts what an earlier run did or did not do. "Released" means
# the version has been committed to the env file on main, so code from a run
# that failed or never ran is picked up by the next one.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source-path=SCRIPTDIR source=lib/version.sh
source "$SCRIPT_DIR/lib/version.sh"

ENV_FILE=deploy/percival/lineleader.env

# Paths that cannot change the deployed app. When in doubt, leave a path out:
# an unnecessary release is harmless, a missed one is not.
NOT_APP=(
  ':(exclude,glob)**/*.md'
  ':(exclude,glob)docs/**'
  ':(exclude,glob)**/*_test.go'
  ':(exclude,glob)scripts/**'
  ':(exclude,glob).beads/**'
  ':(exclude,glob).claude/**'
  ':(exclude,glob).agents/**'
  ':(exclude,glob).clicker/**'
  ':(exclude).beads.gate.lock'
  ':(exclude).gitignore'
  ':(exclude).envrc.example'
  ":(exclude)$ENV_FILE"
)

warn() {
  echo "::warning::$1"
}

fetch_main() {
  git fetch --quiet --force --tags origin '+refs/heads/main:refs/remotes/origin/main'
}

tag_commit() {
  git rev-parse --quiet --verify "refs/tags/$1^{commit}"
}

is_ancestor() {
  git merge-base --is-ancestor "$1" "$2"
}

# version_gt A B — true if version A sorts after version B.
version_gt() {
  [[ "$1" != "$2" && "$(printf '%s\n%s\n' "$1" "$2" | sort -V | tail -n1)" == "$1" ]]
}

# deployed_versions — every version the env file on main has ever held, oldest
# first in version order.
deployed_versions() {
  git log --format= -p --diff-merges=first-parent --first-parent origin/main -- "$ENV_FILE" |
    sed -n 's/^+LINELEADER_VERSION=//p' | sort -uV
}

newest_deployed() {
  deployed_versions | tail -n1
}

# app_changed FROM TO — true if the app differs between the two commits.
app_changed() {
  ! git diff --quiet "$1" "$2" -- . "${NOT_APP[@]}"
}

# held_by_rollback COMMIT — true if main is rolled back (the env file names
# something older than the newest version deployed) and COMMIT brings no app
# change made after the rollback. Releasing it would undo the rollback.
held_by_rollback() {
  local current newest rollback
  current="$(git show "origin/main:$ENV_FILE" | sed -n 's/^LINELEADER_VERSION=//p')"
  newest="$(newest_deployed)"
  [[ -n "$newest" ]] && version_gt "$newest" "$current" || return 1
  rollback="$(git log -1 --format=%H --first-parent --diff-merges=first-parent --no-patch \
    -G'^LINELEADER_VERSION=' origin/main -- "$ENV_FILE")"
  ! { is_ancestor "$rollback" "$1" && app_changed "$rollback" "$1"; }
}

is_automatic() {
  [[ "${GITHUB_EVENT_NAME:-}" == push && "${GITHUB_REF:-}" == refs/heads/main ]]
}

output_version() {
  echo "version=$1" >>"$GITHUB_OUTPUT"
}

skip() {
  echo "ci-release: nothing to release: $1"
  output_version ""
}

# tag_for_main — choose (and if needed create) the version for HEAD, a commit
# on main.
tag_for_main() {
  local head newest tag commit base="" reuse=""
  fetch_main
  head="$(git rev-parse HEAD)"

  # A later commit already has a release tag: its run covers this one.
  while read -r tag; do
    if is_deployable_version "$tag" && [[ "$(tag_commit "$tag")" != "$head" ]]; then
      skip "superseded by $tag"
      return
    fi
  done < <(git tag --contains "$head" --merged origin/main)

  # Compare with the last release that was deployed, not with the previous
  # push: earlier runs may have failed.
  while read -r tag; do
    commit="$(tag_commit "$tag")" || continue
    if is_ancestor "$commit" "$head"; then
      base="$tag"
    fi
  done < <(deployed_versions)
  if [[ -n "$base" ]] && ! app_changed "$base" "$head"; then
    skip "the app is unchanged since $base"
    return
  fi

  if is_automatic && held_by_rollback "$head"; then
    warn "main is rolled back and no app change has been merged since; not releasing"
    skip "rolled back"
    return
  fi

  # A re-run, or a tag someone pushed by hand: reuse it rather than cut another.
  newest="$(newest_deployed)"
  while read -r tag; do
    if is_datever "$tag" && { [[ -z "$newest" ]] || version_gt "$tag" "$newest"; }; then
      reuse="$tag"
    fi
  done < <(git tag --points-at "$head" | sort -V)

  if [[ -z "$reuse" ]]; then
    "$SCRIPT_DIR/release.sh"
    reuse="$(git tag --points-at "$head" | sort -V | tail -n1)"
  fi
  output_version "$reuse"
}

tag_step() {
  case "${GITHUB_REF:-}" in
    refs/tags/*)
      local version="${GITHUB_REF#refs/tags/}"
      if ! is_deployable_version "$version"; then
        echo "ci-release: '$version' is not a release version" >&2
        exit 1
      fi
      output_version "$version"
      ;;
    refs/heads/main) tag_for_main ;;
    *) skip "releases are only made from main or a version tag" ;;
  esac
}

# deploy_once VERSION — apply the bump to the latest main and push it. Returns
# non-zero only if the push lost a race, so that the caller can try again.
# `set -e` is off in here (the caller tests the result), hence the `|| exit`s.
deploy_once() {
  local version="$1" commit newest newest_commit
  fetch_main || exit 1
  git checkout --quiet --detach origin/main || exit 1
  commit="$(tag_commit "$version")" || {
    echo "ci-release: no tag $version" >&2
    exit 1
  }
  newest="$(newest_deployed)"

  if [[ -n "$newest" ]]; then
    if ! version_gt "$version" "$newest"; then
      warn "not deploying $version: $newest has already been deployed"
      return 0
    fi
    # A newer name on older code, e.g. release.sh run from a stale checkout.
    if newest_commit="$(tag_commit "$newest")" &&
      [[ "$commit" != "$newest_commit" ]] && is_ancestor "$commit" "$newest_commit"; then
      warn "not deploying $version: its code is older than $newest"
      return 0
    fi
  fi
  if is_automatic && held_by_rollback "$commit"; then
    warn "not deploying $version: main was rolled back and it has no app change made since"
    return 0
  fi

  "$SCRIPT_DIR/bump-deployed-version.sh" "$version" || exit 1
  git commit --quiet -m "chore(deploy): release $version" -- "$ENV_FILE" || exit 1
  git push --quiet origin HEAD:main
}

deploy_step() {
  local attempt
  for attempt in 1 2 3 4 5; do
    if deploy_once "$1"; then
      return 0
    fi
    echo "ci-release: push failed (attempt $attempt); retrying on the latest main" >&2
    sleep "$attempt"
  done
  echo "ci-release: could not push the version bump for $1" >&2
  return 1
}

if [[ "$(git rev-parse --is-shallow-repository)" != false ]]; then
  echo "ci-release: needs full history (actions/checkout with fetch-depth: 0)" >&2
  exit 1
fi

case "${1:-}" in
  tag) tag_step ;;
  deploy) deploy_step "${2:?usage: ci-release.sh deploy <version>}" ;;
  *)
    echo "usage: ci-release.sh tag | deploy <version>" >&2
    exit 1
    ;;
esac
