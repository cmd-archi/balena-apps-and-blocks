package main

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// Watcher looks at the size and addresses of the packets that go in and out of the
// containers. It never looks at what is inside them, and it changes nothing.
type Watcher struct {
	mu      sync.Mutex
	bytes   map[string]int64 // container address -> bytes since the last Take
	bridges map[int]bool     // the network cards that containers are connected to
	routes  []Route
	card    string // only count traffic that uses this network card
}

const (
	allPackets = 0x0300 // ETH_P_ALL, in network byte order
	ipv4       = 0x0008 // ETH_P_IP, in network byte order
)

func newWatcher() (*Watcher, error) {
	w := &Watcher{bytes: map[string]int64{}}
	socket, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_DGRAM, allPackets)
	if err != nil {
		return w, fmt.Errorf("cannot watch the network, is cap_add NET_RAW set? %w", err)
	}
	_ = syscall.SetsockoptInt(socket, syscall.SOL_SOCKET, syscall.SO_RCVBUF, 4<<20)
	go w.run(socket)
	return w, nil
}

func (w *Watcher) run(socket int) {
	header := make([]byte, 20) // just the addresses
	for {
		// MSG_TRUNC: tell us the packet's real size, although we read only the start.
		size, from, err := syscall.Recvfrom(socket, header, syscall.MSG_TRUNC)
		if err != nil {
			continue
		}
		link, ok := from.(*syscall.SockaddrLinklayer)
		if ok && link.Protocol == ipv4 && size >= len(header) {
			w.count(link.Ifindex, link.Pkttype == syscall.PACKET_OUTGOING, header, size)
		}
	}
}

// count adds one packet to its container, if it is on its way to or from the internet.
func (w *Watcher) count(card int, toContainer bool, header []byte, size int) {
	container := netip.AddrFrom4([4]byte(header[12:16]))
	other := netip.AddrFrom4([4]byte(header[16:20]))
	if toContainer {
		container, other = other, container
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.card != "" && w.bridges[card] && cardFor(w.routes, other) == w.card {
		w.bytes[container.String()] += int64(size)
	}
}

// Watch says which network card to count traffic for from now on.
func (w *Watcher) Watch(card string) {
	bridges := map[int]bool{}
	entries, _ := os.ReadDir("/sys/class/net")
	for _, e := range entries {
		path := "/sys/class/net/" + e.Name()
		if _, err := os.Stat(path + "/bridge"); err == nil {
			index, _ := os.ReadFile(path + "/ifindex")
			n, _ := strconv.Atoi(strings.TrimSpace(string(index)))
			bridges[n] = true
		}
	}
	routes := routes()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.bridges, w.routes, w.card = bridges, routes, card
}

// Take returns what was counted since the last time.
func (w *Watcher) Take() map[string]int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	taken := w.bytes
	w.bytes = map[string]int64{}
	return taken
}

// Route is one line of the device's routing table: where traffic to some addresses goes.
type Route struct {
	Card   string
	To     netip.Prefix
	Metric int // the lowest one wins
}

func routes() []Route {
	data, _ := os.ReadFile("/proc/net/route")
	return parseRoutes(string(data))
}

func parseRoutes(text string) []Route {
	var found []Route
	for line := range strings.Lines(text) {
		// Columns: card, destination, gateway, flags, refcnt, use, metric, mask, ...
		f := strings.Fields(line)
		if len(f) < 8 {
			continue
		}
		to, err1 := hexAddress(f[1])
		mask, err2 := hexAddress(f[7])
		if err1 != nil || err2 != nil {
			continue // the heading
		}
		bits := 0
		for m := binary.BigEndian.Uint32(mask[:]); m != 0; m <<= 1 {
			bits++
		}
		metric, _ := strconv.Atoi(f[6])
		found = append(found, Route{f[0], netip.PrefixFrom(netip.AddrFrom4(to), bits), metric})
	}
	return found
}

// hexAddress reads an address as Linux writes it: 0101A8C0 is 192.168.1.1.
func hexAddress(text string) (address [4]byte, err error) {
	n, err := strconv.ParseUint(text, 16, 32)
	binary.LittleEndian.PutUint32(address[:], uint32(n))
	return address, err
}

// cardFor picks the most exact route, like Linux does.
func cardFor(routes []Route, address netip.Addr) string {
	var best *Route
	for i, r := range routes {
		if r.To.Contains(address) && (best == nil || r.To.Bits() > best.To.Bits() ||
			r.To.Bits() == best.To.Bits() && r.Metric < best.Metric) {
			best = &routes[i]
		}
	}
	if best == nil {
		return ""
	}
	return best.Card
}

// internetCard is the network card that leads to the internet, or "" if there is none.
func internetCard(routes []Route) string {
	return cardFor(routes, netip.MustParseAddr("1.1.1.1"))
}

// readCounters returns how many bytes each network card has sent and received since the
// device started. Linux counts these itself.
func readCounters() map[string]int64 {
	data, _ := os.ReadFile("/proc/net/dev")
	return parseCounters(string(data))
}

func parseCounters(text string) map[string]int64 {
	found := map[string]int64{}
	for line := range strings.Lines(text) {
		card, numbers, ok := strings.Cut(line, ":")
		f := strings.Fields(numbers)
		if !ok || len(f) < 9 {
			continue
		}
		received, _ := strconv.ParseInt(f[0], 10, 64)
		sent, _ := strconv.ParseInt(f[8], 10, 64)
		found[strings.TrimSpace(card)] = received + sent
	}
	return found
}

// bootID changes every time the device starts.
func bootID() string {
	data, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(data))
}
