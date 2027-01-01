# Security

## Report a problem

Please do not open a public issue. Use **Security → Report a vulnerability** on GitHub, and
only the owner will see it. Say what an attacker could do, and how to repeat it. You should
get an answer within a week.

Fixes are made on the newest version only.

## What is promised, and how it is checked

| Promise | Checked by |
|---|---|
| No passwords or tokens in the code | `make secrets`, on every change |
| Every base image and GitHub action is locked to a fingerprint | `make check` |
| Every container drops all extra Linux permissions and cannot gain new ones | `make check` |
| No known security holes in the Go code | `make vulnerabilities`, on every change and every Monday |

## What it can reach

**fleet-schedule** needs no API key and opens no port. It asks balena's supervisor on the same
device to reboot it, restart services and set a tag.

**data-meter** needs no API key and opens no port. It shares the device's network and sees the
size and address of each packet, because that is what it counts. It never reads what is inside.

## What this does not protect against

- **Someone holding the device.** They can take out the storage and read it. Balena offers
  secure boot and disk encryption on some device types.
- **Someone with access to your balena account.** They can change everything a block does.
