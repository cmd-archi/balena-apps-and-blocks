<img src="logo.svg" width="96" alt="">

# data-meter

**Find out what is eating your SIM card's data.** This block counts how much internet data
each service on the device uses, and warns you before the limit is reached.

It shows up as a tag on the device in your balena dashboard:

| Tag | Value |
|---|---|
| `data_this_month` | `1.2 GB of 5.0 GB (camera 900 MB, my-app 180 MB, everything else 120 MB)` |

"Everything else" is balenaCloud itself: updates, logs and the connection to the dashboard. It
also includes services that use `network_mode: host`.

## Add it to your app

Add this to your `docker-compose.yml`:

```yaml
services:
  data-meter:
    image: bh.cr/cmd_archi_dev/data-meter-aarch64
    restart: always
    network_mode: host
    pid: host
    cap_drop:
      - ALL
    cap_add:
      - NET_RAW
    volumes:
      - data-meter-data:/data
    labels:
      io.balena.features.supervisor-api: "1"

volumes:
  data-meter-data: {}
```

That is for the Raspberry Pi 4 and 5 and other 64-bit ARM devices. For PCs and Intel NUCs, write
`data-meter-amd64`. To build it yourself instead, copy the `data-meter` folder next to your
`docker-compose.yml` and write `build: ./data-meter`.

Run `balena push`. There is nothing you must set, but a limit is useful.

## Settings

All optional.

| Variable | Default | |
|---|---|---|
| `MONTHLY_LIMIT` | none | For example `500MB` or `5GB` |
| `WARN_AT` | `80` | Send a warning at this percent of the limit, and again at 100 |
| `MONTH_STARTS_ON` | `1` | The day your SIM contract starts again, from 1 to 28 |
| `WEBHOOK_URL` | none | Where to send warnings. A Slack address, or a Discord one with `/slack` at the end |
| `INTERFACE` | automatic | Count only this network card, for example `wwan0` |
| `REPORT_EVERY` | `1h` | How often to update the tag. Each update uses a little data too |

On a device with both a cable and a SIM, set `INTERFACE` to the SIM's network card. Otherwise
it counts whichever one is in use.

## How it works

Linux counts every byte that a network card sends and receives. That gives an exact total. To
divide it between services, the block looks at the size and address of each packet that a
container sends to or gets from the internet. Traffic between your own containers, or to other
devices on the local network, is not counted for a service.

It looks at sizes and addresses only, never at the content, and changes nothing. Totals are
saved every 20 seconds, so a power cut loses very little. If a warning cannot be sent because the
device is offline, it is tried again every 10 minutes until it arrives.

**It only counts and warns.** It does not stop anything. Your SIM provider's own count is the
one that you pay for, and may differ by a few percent.

| File | What is in it |
|---|---|
| `main.go` | Settings and the loop. Start here |
| `watch.go` | Looks at the traffic |
| `services.go` | Finds out which address belongs to which service |
| `usage.go` | Adds it all up |
| `report.go` | Sets the tag and sends warnings |

## Is it safe?

To see traffic it has to run as `root` with one permission, `NET_RAW`, and share the device's
network and list of programs. That also means it could look at unencrypted traffic. It does
not, and `watch.go` is short enough to check: it reads the first 20 bytes of each packet.

## If it does not work

| What you see | What to do |
|---|---|
| The log says `counting only the total` | Add `cap_add: NET_RAW`, as shown above |
| No services are listed | Add `pid: host` and the `io.balena.features.supervisor-api` label. A service with `network_mode: host` is always part of everything else |
| The number is much too high | It may be counting a cable or Wi-Fi as well. Set `INTERFACE` to the SIM's network card |
| The log says `the warning was not sent` | The device is offline, or `WEBHOOK_URL` is wrong. It tries again every 10 minutes |
| The tag is old | It is updated once an hour. See `REPORT_EVERY`. Tags also need supervisor 17.8 or newer |

Still stuck? [Open an issue](https://github.com/cmd-archi/balena-apps-and-blocks/issues/new/choose) with the log and your balenaOS version.

## Credit and licence

Made by [cmd-archi](https://github.com/cmd-archi) and free to use, also in products you sell,
under [Apache-2.0](https://github.com/cmd-archi/balena-apps-and-blocks/blob/main/LICENSE). If you share it, keep the `NOTICE` file.
It builds on the Go standard library (BSD-3-Clause) and Google's distroless image (Apache-2.0).
