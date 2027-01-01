package main

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const mb = 1_000_000

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 12, 0, 0, 0, time.UTC) }

func newUsage() *Usage {
	u := &Usage{}
	u.StartMonth(day(12, 22), 1)
	u.AddTotals(map[string]int64{"wwan0": 500 * mb}, "boot-1", "wwan0") // used before we were installed
	return u
}

func want[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestTotals(t *testing.T) {
	u := newUsage()
	want(t, u.Total, 0)
	add := func(boot, card string, n int64) { u.AddTotals(map[string]int64{"wwan0": n, "eth0": 9 * n}, boot, card) }
	add("boot-1", "wwan0", 510*mb)
	want(t, u.Total, 10*mb)
	add("boot-2", "wwan0", 600*mb) // restarted: all of it is new, although it is more than before
	want(t, u.Total, 610*mb)
	add("boot-2", "wwan0", 5*mb) // the modem reconnected
	want(t, u.Total, 615*mb)
	add("boot-2", "eth0", 5*mb) // on a cable now, and nothing was sent since
	want(t, u.Total, 615*mb)
	add("boot-2", "", 9*mb) // no network at all
	want(t, u.Total, 615*mb)
}

func TestMonths(t *testing.T) {
	u := newUsage()
	u.Total, u.Warned = 7*mb, 80
	u.StartMonth(day(12, 31), 1)
	u.StartMonth(time.Unix(0, 0), 1) // no clock battery: it is 1970
	want(t, u.Total, 7*mb)
	u.StartMonth(day(1, 1).AddDate(1, 0, 0), 1)
	want(t, u.Total, 0)
	want(t, u.Warned, 0)

	u = &Usage{}
	u.StartMonth(day(12, 14), 15)
	want(t, u.Month.Format("2 Jan"), "15 Nov")
}

func TestWarnings(t *testing.T) {
	u := newUsage()
	for _, step := range []struct {
		total int64
		warns bool
	}{{79, false}, {80, true}, {85, false}, {100, true}, {150, false}} {
		u.Total = step.total * mb
		want(t, u.Warning(100*mb, 80) != "", step.warns)
		want(t, u.Warning(100*mb, 80) != "", step.warns) // not sent yet, so it is still there
		u.Warned = max(u.Warned, u.Level(100*mb, 80))    // sent
		want(t, u.Warning(100*mb, 80), "")
	}
	u = newUsage()
	u.Total = 200 * mb // straight past both: one message, not two
	u.Warned = u.Level(100*mb, 80)
	want(t, u.Warned, 100)
	want(t, u.Warning(0, 80), "")
}

func TestFailedWarningIsNoticed(t *testing.T) {
	status := http.StatusBadGateway
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer server.Close()
	want(t, warn(server.URL, "test"), false)
	status = http.StatusOK
	want(t, warn(server.URL, "test"), true)
	want(t, warn("", "test"), true) // only the log
}

func TestText(t *testing.T) {
	u := newUsage()
	u.Total = 1200 * mb
	want(t, u.Text(0), "1.2 GB")
	u.AddServices(map[string]int64{"172.18.0.2": 300 * mb, "172.18.0.3": 600 * mb, "172.18.0.9": mb},
		map[string]string{"172.18.0.2": "db", "172.18.0.3": "my-app"})
	want(t, u.Text(5000*mb), "1.2 GB of 5.0 GB (my-app 600 MB, db 300 MB, everything else 300 MB)")
}

func TestParseSize(t *testing.T) {
	for text, bytes := range map[string]int64{"500MB": 500 * mb, "1.5 gb": 1500 * mb} {
		got, err := parseSize(text)
		if err != nil || got != bytes {
			t.Errorf("%s: got %d, %v", text, got, err)
		}
	}
	for _, text := range []string{"", "5", "GB", "-1GB", "NaNGB", "fiveMB"} {
		if _, err := parseSize(text); err == nil {
			t.Errorf("%q was accepted", text)
		}
	}
}

const routeTable = `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
wwan0	00000000	0100000A	0003	0	0	700	00000000	0	0	0
eth0	00000000	0101A8C0	0003	0	0	100	00000000	0	0	0
eth0	0001A8C0	00000000	0001	0	0	100	00FFFFFF	0	0	0
br-1	000012AC	00000000	0001	0	0	0	0000FFFF	0	0	0
`

func TestOnlyInternetTrafficIsCounted(t *testing.T) {
	r := parseRoutes(routeTable)
	want(t, internetCard(r), "eth0")
	want(t, cardFor(r, netip.MustParseAddr("172.18.0.5")), "br-1")
	want(t, internetCard(nil), "")

	w := &Watcher{bytes: map[string]int64{}, bridges: map[int]bool{4: true}, routes: r, card: "eth0"}
	packet := func(from, to string) []byte {
		p := make([]byte, 20)
		a, b := netip.MustParseAddr(from).As4(), netip.MustParseAddr(to).As4()
		copy(p[12:], a[:])
		copy(p[16:], b[:])
		return p
	}
	w.count(4, false, packet("172.18.0.3", "1.1.1.1"), 100)
	w.count(4, true, packet("1.1.1.1", "172.18.0.3"), 1000)
	w.count(4, false, packet("172.18.0.3", "172.18.0.5"), 5) // to another container
	w.count(2, false, packet("172.18.0.3", "1.1.1.1"), 7)    // the same packet, seen again on its way out
	got := w.Take()
	want(t, len(got), 1)
	want(t, got["172.18.0.3"], 1100)
	want(t, len(w.Take()), 0)
}

func TestReadingLinux(t *testing.T) {
	c := parseCounters("Inter-| Receive | Transmit\n face |bytes packets\n  eth0: 100 1 0 0 0 0 0 0 20 1 0 0 0 0 0 0\n")
	want(t, c["eth0"], 120)
	got := parseLocal("Main:\n  |-- 127.0.0.1\n     /32 host LOCAL\n  |-- 172.18.0.0\n     /16 link UNICAST\n  |-- 172.18.0.3\n     /32 host LOCAL\nLocal:\n  |-- 172.18.0.3\n     /32 host LOCAL\n")
	want(t, slices.Equal(got, []string{"172.18.0.3"}), true)
}

func TestSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	u := newUsage()
	u.Total = 42
	save(path, u)
	want(t, load(path).Total, 42)
	want(t, writeAndSync(path, []byte("{half")), nil)
	want(t, load(path).Total, 0)
}
