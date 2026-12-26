//go:build windows

package metrics

import (
	"bytes"
	"flag"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

var networkCheck = flag.Bool("gotm-network-check", false, "require elevated loopback verification")

// Exercise the real provider and PID accounting using only local, generated
// traffic. No service, disk trace, traffic payload or endpoint log is needed.
func TestElevatedNetworkLoopback(t *testing.T) {
	if *networkCheck && !IsElevated() {
		t.Fatal("loopback verification requires elevation")
	}
	requireElevated(t)
	s := NewSampler(1000, 60)
	if err := s.StartNetwork(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.StopNetwork()
		select {
		case <-s.network.done:
		default:
			t.Error("network session did not finish")
		}
	})
	var created, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &created, &exit, &kernel, &user); err != nil {
		t.Fatal(err)
	}
	self := Proc{PID: uint32(os.Getpid()), Start: created.Nanoseconds() / 1e6, NetworkUnavailable: true}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	deadline := time.Now().Add(5 * time.Second)
	if err := listener.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	tx, err := net.DialTimeout("tcp4", listener.Addr().String(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Close() }()
	rx, err := listener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rx.Close() }()
	if rx.RemoteAddr().String() != tx.LocalAddr().String() {
		t.Fatal("unexpected client")
	}
	if err := rx.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	if err := tx.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	const payload = 2 << 20
	block := bytes.Repeat([]byte{0x55}, 16<<10)
	for n := 0; n < payload; n += len(block) {
		if _, err := tx.Write(block); err != nil {
			t.Fatal(err)
		}
		if _, err := io.CopyN(io.Discard, rx, int64(len(block))); err != nil {
			t.Fatal(err)
		}
	}
	// Both ends are this process. Wait for ETW buffers to flush before
	// sampling. Verify the same captured events cannot belong to a reused PID.
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		time.Sleep(100 * time.Millisecond)
		s.network.mu.Lock()
		seen := s.network.counts[self.PID].bytes
		s.network.mu.Unlock()
		if seen >= 2*payload && time.Since(s.network.last) >= time.Second {
			break
		}
	}
	other := self
	other.Start = time.Now().Add(time.Second).UnixMilli()
	rows := []Proc{self, other}
	s.network.apply(time.Now(), rows)
	t.Logf("sent=%d received=%d attributed=%d rate=%.0f", payload, payload, rows[0].NetworkBytes, rows[0].Network)
	if rows[0].NetworkUnavailable || rows[0].Network <= 0 || rows[0].NetworkBytes < 2*payload || rows[0].NetworkBytes > 2*payload+payload/10 || !rows[1].NetworkUnavailable {
		t.Fatal("loopback attribution or process identity check failed")
	}
}
