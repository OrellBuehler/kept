#!/usr/bin/env bash
# Prints the version in package.json, the one the server reports. With a tag or
# version as argument, fails unless it names that same version: the Docker image
# and both apps are released from one tag and must carry one version.
set -euo pipefail

cd "$(dirname "$0")/.."
version="$(jq -r .version package.json)"

if [ "$#" -gt 0 ] && [ "${1#v}" != "$version" ]; then
  echo "::error::Release '$1' does not match the version in package.json ($version). Bump package.json and tag that commit as v<version>." >&2
  exit 1
fi

echo "$version"
