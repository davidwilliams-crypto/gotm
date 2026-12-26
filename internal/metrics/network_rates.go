//go:build windows

package metrics

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Microsoft-Windows-Kernel-Network, manifest v0. Only PID and byte count
// are consumed. No connection addresses or packets are logged.
var networkProvider = windows.GUID{Data1: 0x7dd42a49, Data2: 0x5329, Data3: 0x4832, Data4: [8]byte{0x8d, 0xfd, 0x43, 0xd9, 0x79, 0x15, 0x3a, 0x88}}
var (
	traceDLL        = windows.NewLazySystemDLL("advapi32.dll")
	startTrace      = traceDLL.NewProc("StartTraceW")
	enableTrace     = traceDLL.NewProc("EnableTraceEx2")
	controlTrace    = traceDLL.NewProc("ControlTraceW")
	openTrace       = traceDLL.NewProc("OpenTraceW")
	processTrace    = traceDLL.NewProc("ProcessTrace")
	closeTrace      = traceDLL.NewProc("CloseTrace")
	networkCallback = windows.NewCallback(receiveNetworkEvent)
	networkSessions sync.Map
)

// Windows x64 layouts from evntrace.h and evntcons.h. Reserved arrays
// cover unused embedded structs, including TRACE_LOGFILE_HEADER.
type traceProperties struct {
	Size                                                                          uint32
	_                                                                             [36]byte
	Clock, Flags, BufferKB, MinBuffers, MaxBuffers, MaxFileMB, Mode, FlushSeconds uint32
	_                                                                             [8]byte
	NumBuffers, FreeBuffers, EventsLost, BuffersWritten, LogLost, RealtimeLost    uint32
	LoggerThread                                                                  uintptr
	LogOffset, NameOffset                                                         uint32
	Name                                                                          [128]uint16
}

type traceLog struct {
	FileName, LoggerName              *uint16
	CurrentTime                       uint64
	BuffersRead, Mode                 uint32
	_                                 [368]byte
	BufferCallback                    uintptr
	BufferSize, Filled, Lost, Padding uint32
	Callback                          uintptr
	Kernel, Padding2                  uint32
	Context                           uintptr
}

type traceRecord struct {
	_         [16]byte
	Timestamp int64
	Provider  windows.GUID
	ID        uint16
	Version   uint8
	_         [43]byte
	Length    uint16
	_         [8]byte
	Data      *byte
	Context   uintptr
}

type networkBytes struct {
	first int64
	bytes uint64
}
type lastNetworkRate struct {
	start int64
	rate  float64
}

type networkMeter struct {
	mu                sync.Mutex
	lastRates         map[uint32]lastNetworkRate
	counts            map[uint32]networkBytes
	active, invalid   bool
	last              time.Time
	session, consumer uintptr
	props             traceProperties
	log               traceLog
	lost              uint32
	done              chan struct{}
}

func decodeTraffic(id uint16, version byte, b []byte) (pid, size uint32, ok bool) {
	if version != 0 || len(b) < 8 {
		return
	}
	switch id {
	case 10, 11, 26, 27, 42, 43, 58, 59:
		return binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:]), true
	}
	return
}

func receiveNetworkEvent(e *traceRecord) uintptr {
	if e == nil || e.Provider != networkProvider || e.Data == nil {
		return 0
	}
	pid, n, ok := decodeTraffic(e.ID, e.Version, unsafe.Slice(e.Data, int(e.Length)))
	if !ok || pid == 0 {
		return 0
	}
	value, ok := networkSessions.Load(e.Context)
	if !ok {
		return 0
	}
	m := value.(*networkMeter)
	m.mu.Lock()
	c := m.counts[pid]
	if c.first == 0 || e.Timestamp < c.first {
		c.first = e.Timestamp
	}
	c.bytes += uint64(n)
	m.counts[pid] = c
	m.mu.Unlock()
	return 0
}

// StartNetwork starts a private-to-GOTM, real-time consumer if Windows grants
// trace control. Failure leaves all per-process network cells unavailable.
func (s *Sampler) StartNetwork() error {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return windows.ERROR_NOT_SUPPORTED
	}
	if s.network != nil {
		return windows.ERROR_ALREADY_EXISTS
	}
	m := &networkMeter{counts: make(map[uint32]networkBytes), done: make(chan struct{})}
	p := &m.props
	p.Size = uint32(unsafe.Sizeof(*p))
	p.Clock, p.Flags, p.Mode, p.FlushSeconds = 1, 0x20000, 0x100, 1 // QPC, WNODE_FLAG_TRACED_GUID, real time
	p.BufferKB, p.MinBuffers, p.MaxBuffers = 32, 4, 32
	p.NameOffset = uint32(unsafe.Offsetof(p.Name))
	name, _ := windows.UTF16PtrFromString(fmt.Sprintf("GOTM.Network.%d", os.Getpid()))
	status, _, _ := startTrace.Call(uintptr(unsafe.Pointer(&m.session)), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(p)))
	if status != 0 {
		return windows.Errno(status)
	}
	m.log = traceLog{LoggerName: name, Mode: 0x10000100, Callback: networkCallback, Context: m.session}
	var err error
	m.consumer, _, err = openTrace.Call(uintptr(unsafe.Pointer(&m.log)))
	if m.consumer == ^uintptr(0) {
		m.stopSession()
		return err
	}
	status, _, _ = enableTrace.Call(m.session, uintptr(unsafe.Pointer(&networkProvider)), 1, 4, 0, 0, 1000, 0)
	if status != 0 {
		m.stopSession()
		_, _, _ = closeTrace.Call(m.consumer)
		return windows.Errno(status)
	}
	networkSessions.Store(m.session, m)
	m.active = true
	m.last = time.Now()
	s.network = m
	go func() {
		defer close(m.done)
		_, _, _ = processTrace.Call(uintptr(unsafe.Pointer(&m.consumer)), 1, 0, 0)
		m.mu.Lock()
		m.active = false
		m.mu.Unlock()
		networkSessions.Delete(m.session)
		runtime.KeepAlive(m)
	}()
	return nil
}

func (m *networkMeter) stopSession() {
	_, _, _ = controlTrace.Call(m.session, 0, uintptr(unsafe.Pointer(&m.props)), 1)
}

// StopNetwork is called before the UI process exits, independently of slow
// sensors. Never close an existing session owned by another program.
func (s *Sampler) StopNetwork() {
	if m := s.network; m != nil {
		m.mu.Lock()
		m.active = false
		m.mu.Unlock()
		m.stopSession()
		_, _, _ = closeTrace.Call(m.consumer)
		select {
		case <-m.done:
		case <-time.After(2 * time.Second):
		}
	}
}

func (m *networkMeter) apply(now time.Time, procs []Proc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.active {
		return
	}
	// One-second ETW flush means faster refresh rates reuse the previous
	// completed window. Check for dropped buffers before claiming a zero.
	if now.Sub(m.last) < time.Second {
		for i := range procs {
			p := &procs[i]
			if prev, ok := m.lastRates[p.PID]; ok && prev.start == p.Start {
				p.Network, p.NetworkUnavailable = prev.rate, false
			}
		}
		return
	}
	if m.lastRates == nil {
		m.lastRates = make(map[uint32]lastNetworkRate, len(procs))
	}
	clear(m.lastRates)
	status, _, _ := controlTrace.Call(m.session, 0, uintptr(unsafe.Pointer(&m.props)), 0)
	lost := m.props.EventsLost + m.props.RealtimeLost
	if status == 0 && lost == m.lost && !m.invalid {
		applyNetworkCounts(procs, m.counts, now.Sub(m.last).Seconds())
		for _, p := range procs {
			if !p.NetworkUnavailable {
				m.lastRates[p.PID] = lastNetworkRate{p.Start, p.Network}
			}
		}
	}
	m.invalid = status != 0
	m.last, m.lost = now, lost
	clear(m.counts)
}

func applyNetworkCounts(procs []Proc, counts map[uint32]networkBytes, seconds float64) {
	for i := range procs {
		p := &procs[i]
		c, ok := counts[p.PID]
		if seconds <= 0 || p.Start == 0 || (ok && (c.first-116444736000000000)/10000 < p.Start) {
			continue
		}
		p.NetworkUnavailable = false
		p.NetworkBytes = c.bytes
		p.Network = math.Round(float64(c.bytes) / seconds)
	}
}
