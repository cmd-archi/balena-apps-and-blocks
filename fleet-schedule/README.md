<img src="logo.svg" width="96" alt="">

# fleet-schedule

**Updates, reboots and restarts happen only at the times you choose.** Your devices stay
untouched while people are using them, and do their maintenance at night.

You set the times in the balena dashboard, for the whole fleet or for one device:

| Variable | Value |
|---|---|
| `TIMEZONE` | `Europe/London` |
| `UPDATE_WINDOW` | `Mon-Fri 02:00-05:00` |
| `REBOOT_AT` | `Sun 03:00` |

A tag on each device shows what will happen next:

| Tag | Value |
|---|---|
| `schedule` | `updates wait until Tue 5 Jan 02:00, next reboot Sun 10 Jan 03:00 (Europe/London)` |

It runs on the device, so it needs **no API key**, uses local time, and keeps to the schedule
when the internet is down.

## Add it to your app

Add this to your `docker-compose.yml`:

```yaml
services:
  fleet-schedule:
    image: bh.cr/cmd_archi_dev/fleet-schedule-aarch64
    restart: always
    cap_drop:
      - ALL
    volumes:
      - fleet-schedule-data:/data
    labels:
      io.balena.features.supervisor-api: "1"

volumes:
  fleet-schedule-data: {}
```

That is for the Raspberry Pi 4 and 5 and other 64-bit ARM devices. For PCs and Intel NUCs, write
`fleet-schedule-amd64`. To build it yourself instead, copy the `fleet-schedule` folder next to
your `docker-compose.yml` and write `build: ./fleet-schedule`.

Run `balena push`. Nothing is held back until you set a variable. Set them for the service
`fleet-schedule`.

## Settings

All are optional. Put `;` between several times.

| Variable | Example | |
|---|---|---|
| `TIMEZONE` | `America/New_York` | [Names of all time zones](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones). Without it, times are UTC |
| `UPDATE_WINDOW` | `Mon-Fri 02:00-05:00; Sun 00:00-12:00` | Updates start only in these periods. Without it, at any time. Make each at least 30 minutes long |
| `HOLD_UPDATES_UNTIL` | `2027-01-05 02:00` | No updates before this moment. Good for releasing to a whole fleet at once |
| `REBOOT_AT` | `Sun 03:00` | Reboot the device |
| `RESTART_AT` | `my-app 04:00; camera Mon,Thu 05:00` | Restart one service |
| `SPREAD` | `30m` | Each device waits a different time, up to this long, before its reboots and restarts, so that they do not all go offline at once. At most `6h` |

A day can be `Mon`, `Mon-Fri` or `Mon,Thu`. Without one, it means every day. A period such as
`Fri 22:00-04:00` starts on Friday and ends on Saturday.

**An urgent fix that cannot wait?** Set `UPDATE_WINDOW` to `always` for as long as you need.

## How it works

**Updates.** Outside the window it holds balena's own
[update lock](https://docs.balena.io/learn/deploy/release-strategy/update-locking).
New releases are still downloaded, so they start quickly when the window opens: within half a
minute in our tests. Older supervisors can take up to 15 minutes to notice. A changed
variable for another service is an update too, so it also waits. Changes to the schedule
itself do not wait.

**Reboots and restarts.** Each happens once. It is written down first, so that a reboot can
never lead to another one. This is what happens in special cases:

| If | Then |
|---|---|
| The device was off at that time | That one is skipped, not done later in the day |
| One of your services holds an update lock, because it is busy | It tries again for up to an hour |
| You asked for a restart while an update is waiting | It also waits, for up to an hour. balena would start the *new* version of that service, next to the old versions of the others |
| The clock is not set yet, after a start without internet | Updates are held if you have a schedule, and there are no reboots |
| A time zone or an update time has a typing mistake | Updates are held, and the tag says what is wrong |
| The clocks change for summer or winter | Everything still happens once |

| File | What is in it |
|---|---|
| `main.go` | Start here |
| `times.go` | Understands `Mon-Fri 02:00-05:00` |
| `settings.go` | Reads and checks your variables |
| `lock.go` | Holds updates back |
| `jobs.go` | Does the reboots and restarts |
| `supervisor.go` | Talks to balena's own program on the device |

## What it does not do

- **balenaOS updates** ignore update locks. Start those from the dashboard when it suits you.
- **It cannot stop someone** with access to your balena account, who can override the lock.
- **The first seconds after a start** are not covered: an update that is ready could begin
  before this block has started. In our tests the block was always first.
- Balena [has said](https://forums.balena.io/t/add-support-for-scheduled-releases-maintenance-window/375256)
  that maintenance windows are on its own list. If they arrive and do all you need, use those.

## Is it safe?

It can ask balena's supervisor to reboot the device and restart services, which is its job.
It runs as `root` inside its container, because the folder for update locks belongs to
`root`, but with every special permission dropped. It opens no ports and talks only to the
supervisor on the same device.

This is tested on balenaOS 5.4 and 9.4 in virtual machines, with power cuts while an update was
waiting. Try your schedule on one device before you use it for the whole fleet.

## If it does not work

| What you see | What to do |
|---|---|
| The tag starts with `NOT RIGHT` | A setting has a mistake. The rest of the tag says which |
| Updates never arrive | Read the tag: it says until when they wait. To let one through at once, set `UPDATE_WINDOW` to `always` |
| Updates are held, and this block is broken or gone | Set the device or fleet **configuration** variable `BALENA_SUPERVISOR_OVERRIDE_LOCK` to `1`, wait for the update, then set it back to `0` |
| Everything happens at the wrong hour | Set `TIMEZONE` |
| `a service on this device is busy` | Another service holds an update lock. The job runs when it lets go |
| `cannot see the newest settings` | The label `io.balena.features.supervisor-api` is missing, or the supervisor is still starting |
| There is no `schedule` tag | The supervisor is older than 17.8. Everything else works, and the log says the same as the tag |

Still stuck? [Open an issue](https://github.com/cmd-archi/balena-apps-and-blocks/issues/new/choose) with the log and your balenaOS version.

## Credit and licence

Made by [cmd-archi](https://github.com/cmd-archi) and free to use, also in products you sell,
under [Apache-2.0](https://github.com/cmd-archi/balena-apps-and-blocks/blob/main/LICENSE). If you share it, keep the `NOTICE` file.
It builds on the Go standard library (BSD-3-Clause) and Google's distroless image (Apache-2.0).
