#!/usr/bin/env bash
# Computes the Orbit build identity for CI (ADR 0028) and appends it to $GITHUB_OUTPUT:
#   channel, base_version, commit, short_sha, version
# Usage: ci-build-identity.sh release|nightly
#   release: RELEASE_TAG (vX.Y.Z or X.Y.Z) is the version being published.
#   nightly: base version is the latest published GitHub release (GH_TOKEN), else the VERSION file.
set -euo pipefail

semver='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
channel="${1:-}"
commit="${GITHUB_SHA:?GITHUB_SHA is required}"

case "$channel" in
  release)
    tag="${RELEASE_TAG:?RELEASE_TAG is required for release builds}"
    base="${tag#v}"
    if ! [[ $base =~ $semver ]]; then
      echo "::error::Release tag '$tag' must be vMAJOR.MINOR.PATCH (e.g. v0.4.0)"
      exit 1
    fi
    ;;
  nightly)
    tag="$(gh api "repos/${GITHUB_REPOSITORY:?}/releases/latest" --jq .tag_name 2>/dev/null || true)"
    base="${tag#v}"
    if ! [[ $base =~ $semver ]]; then
      base="$(tr -d '[:space:]' < VERSION)"
      echo "No published release found; using VERSION file ($base)."
    fi
    ;;
  *)
    echo "::error::usage: $0 release|nightly"
    exit 1
    ;;
esac

if ! [[ $base =~ $semver ]]; then
  echo "::error::Base version '$base' must be MAJOR.MINOR.PATCH"
  exit 1
fi
if ! [[ $commit =~ ^[0-9a-f]{40}$ ]]; then
  echo "::error::GITHUB_SHA must be a full lowercase commit SHA"
  exit 1
fi

short="${commit::7}"
if [ "$channel" = release ]; then
  version="$base-release"
else
  version="$base-nightly-$short"
fi

{
  echo "channel=$channel"
  echo "base_version=$base"
  echo "commit=$commit"
  echo "short_sha=$short"
  echo "version=$version"
} >> "${GITHUB_OUTPUT:?}"
echo "Orbit build identity: $version ($commit)"
