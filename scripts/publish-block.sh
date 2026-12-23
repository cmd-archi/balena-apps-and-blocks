#!/bin/sh
# Sends a block to balenaHub for both processor types, with its release notes.
# Usage: scripts/publish-block.sh fleet-schedule your_org
set -eu
cd "$(dirname "$0")/.."
name=$1 org=$2
notes=$(tail -n +3 "$name/CHANGELOG.md") # without the title
for processor in aarch64 amd64; do
  balena push "$org/$name-$processor" --source "$name" --note "$notes"
done
