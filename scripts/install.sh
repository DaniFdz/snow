#!/bin/sh
set -eu

repo="DaniFdz/snow-cli"
dir="${SNOW_INSTALL_DIR:-$HOME/.local/bin}"

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  linux|darwin) ;;
  *) echo "unsupported os: $os" >&2; exit 1 ;;
esac

arch=$(uname -m)
case "$arch" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "unsupported arch: $arch" >&2; exit 1 ;;
esac

tag=$(curl -fsSL "https://api.github.com/repos/$repo/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
[ -n "$tag" ] || { echo "could not find the latest release" >&2; exit 1; }
version=${tag#v}
asset="snow_${version}_${os}_${arch}.tar.gz"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

curl -fsSL "https://github.com/$repo/releases/download/$tag/$asset" -o "$tmp/$asset"
curl -fsSL "https://github.com/$repo/releases/download/$tag/checksums.txt" -o "$tmp/checksums.txt"

if command -v sha256sum >/dev/null 2>&1; then
  checksum_cmd="sha256sum"
else
  checksum_cmd="shasum -a 256"
fi
(cd "$tmp" && grep " $asset\$" checksums.txt | $checksum_cmd -c - >/dev/null)

tar -xzf "$tmp/$asset" -C "$tmp" snow
mkdir -p "$dir"
install -m 0755 "$tmp/snow" "$dir/snow"

echo "installed snow $version to $dir/snow"
case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "add $dir to your PATH" ;;
esac
