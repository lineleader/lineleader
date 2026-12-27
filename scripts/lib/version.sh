# shellcheck shell=bash
# version.sh — release version formats, sourced by the scripts in scripts/.
#
# Releases are Date-Ver (https://date-ver.com): vYYYY.MM.DD, zero-padded, a
# real calendar date, with .N (1, 2, ...) for a same-day re-release.
# Images published before the switch are tagged vX.Y.Z (semver); those stay
# deployable so a rollback to one of them still works.

# is_datever VERSION — true if VERSION is a Date-Ver release version.
is_datever() {
  [[ "$1" =~ ^v([0-9]{4})\.([0-9]{2})\.([0-9]{2})(\.[1-9][0-9]*)?$ ]] || return 1
  # 10# keeps 08 and 09 from being read as octal.
  local year=$((10#${BASH_REMATCH[1]}))
  local month=$((10#${BASH_REMATCH[2]}))
  local day=$((10#${BASH_REMATCH[3]}))
  local days=(31 28 31 30 31 30 31 31 30 31 30 31)
  if ((year % 4 == 0 && (year % 100 != 0 || year % 400 == 0))); then
    days[1]=29
  fi
  ((month >= 1 && month <= 12 && day >= 1 && day <= days[month - 1]))
}

# is_deployable_version VERSION — true if VERSION can name a published image:
# Date-Ver, or a legacy vX.Y.Z. A four-digit first component is always read
# as a year, so a mistyped date is not let through as semver.
is_deployable_version() {
  is_datever "$1" && return 0
  [[ "$1" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ && ! "$1" =~ ^v[0-9]{4}\. ]]
}
