#!/bin/sh
# Fails if a compose file uses features that balena does not support.
set -eu
file=${1:-docker-compose.yml}
bad=$(sed 's/[[:space:]]*#.*$//; s#- /dev/.*##' "$file" | grep -nE '\$\{?[A-Za-z_]|^[[:space:]]*(env_file|container_name|profiles|extends|secrets|configs)[[:space:]]*:|^[[:space:]]*-[[:space:]]*["'"'"']?[./~][^:]*:/|type:[[:space:]]*bind|io\.balena\.features\.balena-api|!override|^[[:space:]]*-[[:space:]]*/[^:]*:(mode|size|uid|gid|exec|noexec|rw|ro)(=|,|$)') || {
  echo "$file is balena compatible"
  exit 0
}
echo "$file uses features that balena does not support:" >&2
echo "$bad" >&2
exit 1
