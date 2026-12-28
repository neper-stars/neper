#!/bin/sh
# Fetches the game client that Neper serves at /play/ (stars-modernclient) in webclient/dist.
# Its version is the one of go.mod: the Go code and the client must agree on the format of the turns.
# After changing this version, change also webclient/client.sha256.
set -eu

cd "$(dirname "$0")/.."

version=$(go list -m -f '{{.Version}}' github.com/neper-stars/stars-modernclient)
archive="stars-modernclient-neper-$version.tar.gz"
url="https://github.com/neper-stars/stars-modernclient/releases/download/$version/$archive"
sums="$PWD/webclient/client.sha256"

if ! grep -q "  $archive\$" "$sums"; then
	echo "webclient/client.sha256 has no checksum for $archive: change it with the version of go.mod" >&2
	exit 1
fi

mkdir -p build
if ! (cd build && sha256sum --check --status "$sums" 2>/dev/null); then
	curl --fail --silent --show-error --location --retry 3 --output "build/$archive" "$url"
	(cd build && sha256sum --check --quiet "$sums")
fi

find webclient/dist -mindepth 1 ! -name README.md -delete
tar -xzf "build/$archive" -C webclient/dist
echo "webclient/dist has the client $version"
