#!/usr/bin/env bash
# Scans a built image for known vulnerabilities with Grype and fails on a
# high or critical one that has a fix. Grype is downloaded at a pinned version
# and checked against the sha256 sums below. Trivy is not used: its releases
# were compromised in March 2026 (CVE-2026-33634).
set -euo pipefail

image="${1:-mithrandir:dev}"
version=0.104.2

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
arch="$(uname -m)"
case "$arch" in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) echo "image-scan: no Grype build for $arch" >&2; exit 1 ;;
esac
case "$os-$arch" in
  linux-amd64) sum=8d5c86303693340a7e8c1131c683092dbd6ff1e1f138387c3c94a60f90e66882 ;;
  linux-arm64) sum=02fb5693ea1d611a3b4484b35f3f3a2c0459417410edd4636cbe69aaef52a4f4 ;;
  darwin-amd64) sum=c0bfb94d49ab29120f00179c258be0089d908bbc6042ed68cc3dca58596486ae ;;
  darwin-arm64) sum=ffbe3206adaa289623b27bdd9992b6b550667d2c7d8085550bd7638f02b96f91 ;;
  *) echo "image-scan: no Grype build for $os-$arch" >&2; exit 1 ;;
esac

dir="bin/grype-$version"
if [ ! -x "$dir/grype" ]; then
  mkdir -p "$dir"
  tarball="grype_${version}_${os}_${arch}.tar.gz"
  curl -fsSL -o "$dir/$tarball" "https://github.com/anchore/grype/releases/download/v$version/$tarball"
  if command -v sha256sum >/dev/null; then
    echo "$sum  $dir/$tarball" | sha256sum -c --quiet
  else
    echo "$sum  $dir/$tarball" | shasum -a 256 -c --quiet
  fi
  tar -xzf "$dir/$tarball" -C "$dir" grype
  rm "$dir/$tarball"
fi

# --only-fixed: a CVE with no fix yet cannot be acted on, so it is reported by
# Dependabot and govulncheck when one ships, not here.
"$dir/grype" "docker:$image" --only-fixed --fail-on high
