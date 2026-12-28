#!/bin/sh
# Fetches stars-host, that makes the games and turns without wine nor stars.exe, in the given directory.
# It is a static program for Linux x64. Change its version and its checksum together.
set -eu

version=v2.6k-x64
sha256=ab429d732405f9f1ab03861201b23787a5fea3f8530396c92cfe1afe469e9b69

directory=${1:?give the directory where to put stars-host}
# the version is in the name, to download it again when it changes
archive="$directory/stars-host-$version.tar.gz"

mkdir -p "$directory"
if ! echo "$sha256  $archive" | sha256sum --check --status 2>/dev/null; then
	curl --fail --silent --show-error --location --retry 3 --output "$archive" \
		"https://github.com/sirgwain/stars/releases/download/$version/stars-host-linux-x64.tar.gz"
	echo "$sha256  $archive" | sha256sum --check --quiet
fi
tar --no-same-owner -xzf "$archive" -C "$directory" stars-host
"$directory/stars-host" --version
