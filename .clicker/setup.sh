#!/usr/bin/env bash
# Run by `clicker new` in a fresh task VM, before Claude starts. Idempotent.
set -euo pipefail

# The pinned bd must support the schema of the pushed database, so bump it
# together with `bd migrate schema`.
BD_VERSION=1.4.0

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

installed=""
if command -v bd >/dev/null 2>&1; then
  installed=$(bd version | awk 'NR==1 {print $3}')
fi

if [ "$installed" != "$BD_VERSION" ]; then
  case "$(uname -m)" in
    x86_64)
      arch=amd64
      sha=aa15ed0645ad56ccccfb152d636c88877a3b8715c5c0c4a517da72dab0b81c5d
      ;;
    aarch64)
      arch=arm64
      sha=aeeb3adf3bec5d6d85a682d6e45db42f674d0f874e4dd17b8cc75047dd233ad0
      ;;
    *)
      echo "unsupported architecture: $(uname -m)" >&2
      exit 1
      ;;
  esac
  tarball="beads_${BD_VERSION}_linux_${arch}.tar.gz"

  curl -fsSL -o "$tmp/$tarball" \
    "https://github.com/gastownhall/beads/releases/download/v${BD_VERSION}/${tarball}"
  echo "$sha  $tmp/$tarball" | sha256sum -c -
  tar -xzf "$tmp/$tarball" -C "$tmp" bd
  sudo install -m 0755 "$tmp/bd" /usr/local/bin/bd
fi

# bd warns on every command unless its directory is private.
chmod 700 .beads

# Bootstrap rewrites these tracked files, which would block `git pull --rebase`.
# Restore the ones that have no uncommitted changes now.
restore=()
for f in .beads/.gitignore .beads/config.yaml; do
  if git ls-files --error-unmatch "$f" >/dev/null 2>&1 && git diff --quiet HEAD -- "$f"; then
    restore+=("$f")
  fi
done

# Clones the issue database from origin's refs/dolt/data; a no-op if one exists.
status=0
bd bootstrap --yes >"$tmp/bootstrap.log" 2>&1 || status=$?

if [ "${#restore[@]}" -gt 0 ]; then
  git checkout -q -- "${restore[@]}"
fi

if [ "$status" -ne 0 ]; then
  tail -n 20 "$tmp/bootstrap.log" >&2
  exit "$status"
fi
echo "bd: issue database ready"
