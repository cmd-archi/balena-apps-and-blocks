# Contributing

Each top-level folder is one app or block. It must work without the others, so nothing is
shared between folders. In each, `main.go` says which file to open next.

## Before you open a pull request

Run `make check` in the main folder, and `make test` in the folder you changed. You need
Docker, Go and Python.

- Lock every base image and GitHub action to its fingerprint. Every service drops all
  permissions (`cap_drop`) and sets `no-new-privileges`. `make check` enforces this.
- A `docker-compose.yml` must work with `balena push`, which supports a subset of Compose 2.4:
  no `${VAR}`, `env_file`, `container_name`, `profiles` or bind mounts.
- Settings come from environment variables, with defaults in the service itself. Do not use
  names starting with `BALENA_` or `RESIN_`; balena uses those.
- Never commit tokens, or real device names, UUIDs or addresses.

For a bigger change, open an issue first, so that we agree on it before you do the work.

## What happens to your pull request

1. Send it from your own copy of the repository. Nobody can push to `main`.
2. The owner allows the checks to run, and reviews the change. All checks must pass.
3. It is merged as one commit, with your name on it.

You keep the copyright to what you wrote, and share it under the same
[Apache-2.0](LICENSE) licence as everything else here. Only send work that is yours to
share. Leave the names in `NOTICE` files as they are.
