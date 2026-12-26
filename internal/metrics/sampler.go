//go:build windows

// Package metrics reads live system and per-process statistics from Windows
// using only documented or long-stable APIs (NtQuerySystemInformation, PDH,
// psapi, the Service Control Manager and the registry).
package metrics

import (
	"context"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"
)

// Proc is one row of the process table.
type Proc struct {
	cpuTotal           uint64
	readDelta          uint64
	bornDuringSample   bool
	CPUUnavailable     bool    `json:"cpuUnavailable,omitempty"`
	IOUnavailable      bool    `json:"ioUnavailable,omitempty"`
	NetworkUnavailable bool    `json:"networkUnavailable,omitempty"`
	Network            float64 `json:"network"` // bytes/sec, TCP and UDP
	NetworkBytes       uint64  `json:"-"`
	CPUTimeDelta       uint64  `json:"-"` // 100 ns units
	IOBytesDelta       uint64  `json:"-"`
	Hung               bool    `json:"hung,omitempty"`
	GPUEngine          string  `json:"gpuEngine,omitempty"`
	PID                uint32  `json:"pid"`
	PPID               uint32  `json:"ppid"`
	Name               string  `json:"name"`
	Path               string  `json:"path,omitempty"`
	User               string  `json:"user,omitempty"`
	CPU                float64 `json:"cpu"`     // percent of all logical CPUs
	Mem                uint64  `json:"mem"`     // working set, bytes
	Private            uint64  `json:"private"` // private bytes
	Threads            uint32  `json:"threads"`
	Handles            uint32  `json:"handles"`
	IO                 float64 `json:"io"`  // bytes/sec (read+write transfer)
	GPU                float64 `json:"gpu"` // percent, busiest individual engine
	GPUUnavailable     bool    `json:"gpuUnavailable,omitempty"`
	Prio               string  `json:"prio"`
	Session            uint32  `json:"session"`
	Start              int64   `json:"start"` // unix ms
}

// DiskInfo / NetInfo / GPUInfo are system-wide rates.
type DiskInfo struct {
	ReadBps  float64 `json:"readBps"`
	WriteBps float64 `json:"writeBps"`
	Percent  float64 `json:"percent"`
}

type NetInfo struct {
	RxBps float64 `json:"rxBps"`
	TxBps float64 `json:"txBps"`
}

type GPUInfo struct {
	Percent  float64 `json:"percent"`
	MemBytes uint64  `json:"memBytes"` // dedicated memory in use, all adapters
	OK       bool    `json:"ok"`
}

// Missing travels with samples through history, recordings and exports.
// A zero flag means valid, preserving previously recorded data.
type Missing struct {
	CPUUnavailable       bool `json:"cpuUnavailable,omitempty"`
	MemUnavailable       bool `json:"memUnavailable,omitempty"`
	DiskUnavailable      bool `json:"diskUnavailable,omitempty"`
	DiskRateUnavailable  bool `json:"diskRateUnavailable,omitempty"`
	NetUnavailable       bool `json:"netUnavailable,omitempty"`
	ProcessesUnavailable bool `json:"processesUnavailable,omitempty"`
}

// Snapshot is everything sampled in one tick.
type Snapshot struct {
	Missing
	Pending  bool         `json:"pending,omitempty"`
	Sequence uint64       `json:"-"`
	T        int64        `json:"t"` // unix ms
	CPU      float64      `json:"cpu"`
	Cores    []float64    `json:"cores"`
	Mem      MemInfo      `json:"mem"`
	Disk     DiskInfo     `json:"disk"`
	Net      NetInfo      `json:"net"`
	GPU      GPUInfo      `json:"gpu"`
	GPUs     []GPUAdapter `json:"gpus,omitempty"` // one entry per display adapter
	Uptime   uint64       `json:"uptime"`
	Procs    []Proc       `json:"procs"`

	CPUFreq    []float64    `json:"cpuFreq,omitempty"`    // MHz per logical processor
	CPUPerfPct float64      `json:"cpuPerfPct,omitempty"` // % Processor Performance
	Thermal    []NamedValue `json:"thermal,omitempty"`    // ACPI thermal zones, deg C
	PowerMeter []NamedValue `json:"power,omitempty"`      // ACPI power meters, W
	Energy     []NamedValue `json:"energy,omitempty"`     // Energy Meter (package + cores), W
	PerDisk    []DiskStat   `json:"perDisk,omitempty"`
	Version    int          `json:"v"`
}

// HistPoint is the compact per-tick record kept for the graphs.
type HistPoint struct {
	Missing
	T     int64     `json:"t"`
	CPU   float64   `json:"cpu"`
	Mem   float64   `json:"mem"`
	DiskR float64   `json:"dr"`
	DiskW float64   `json:"dw"`
	DiskP float64   `json:"dp"`
	NetRx float64   `json:"rx"`
	NetTx float64   `json:"tx"`
	GPU   float64   `json:"gpu"`
	GPUOK bool      `json:"gpuOK"`
	Cores []float64 `json:"cores"`
	GPUs  []GPUHist `json:"gpus,omitempty"`
}

// GPUHist is one adapter's point on the graphs.
type GPUHist struct {
	ID                                                string
	Pct                                               float64
	Ded                                               float64 // bytes in use
	Shr                                               float64
	Eng                                               map[string]float64
	HasUtilization, HasDedicatedUsage, HasSharedUsage bool
}

type procKey struct {
	pid    uint32
	create int64
}

type prevProc struct {
	create int64
	cpu    uint64
	io     uint64
	read   uint64
	name   string // decoded image name, reused while PID and creation time match
}

// Sampler owns the sampling loop, the history ring and the SSE fan-out.
type Sampler struct {
	network    *networkMeter
	refresh    chan struct{}
	seq        uint64
	intervalMs atomic.Int64
	histMax    atomic.Int64
	panics     atomic.Int64 // samples lost to a recovered panic

	mu     sync.RWMutex
	latest *Snapshot
	hist   []HistPoint
	subs   map[chan *Snapshot]struct{}

	ncpu      int
	procBuf   []byte
	prevCores []coreTimes
	prevProcs map[uint32]prevProc
	prevAt    time.Time
	meta      *metaCache
	perf      *perfCounters

	// Sampler-goroutine scratch, reused every tick. Nothing here is ever
	// referenced by a published Snapshot.
	spareProcs map[uint32]prevProc // double buffer for prevProcs
	rawBuf     []rawProc
	coreBuf    []byte
	coreSpare  []coreTimes   // double buffer for prevCores
	wake       chan struct{} // SetInterval: reschedule the next tick now
}

// NewSampler creates a sampler; Run starts it.
func NewSampler(intervalMs, histSeconds int) *Sampler {
	s := &Sampler{
		subs:       map[chan *Snapshot]struct{}{},
		prevProcs:  map[uint32]prevProc{},
		spareProcs: map[uint32]prevProc{},
		ncpu:       logicalCPUs(),
		meta:       newMetaCache(),
		refresh:    make(chan struct{}, 1),
		wake:       make(chan struct{}, 1),
	}
	s.SetInterval(intervalMs)
	s.SetHistorySeconds(histSeconds)
	return s
}

// SetInterval changes the sampling period. A running sampler applies it at
// once: going from 10 s to 0.25 s does not wait out the old 10 s.
func (s *Sampler) SetInterval(ms int) {
	if ms < 250 {
		ms = 250
	}
	if ms > 10000 {
		ms = 10000
	}
	if s.intervalMs.Swap(int64(ms)) != int64(ms) {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

func (s *Sampler) SetHistorySeconds(sec int) {
	if sec < 30 {
		sec = 30
	}
	if sec > 3600 {
		sec = 3600
	}
	s.histMax.Store(int64(sec))
}

func (s *Sampler) NumCPU() int { return s.ncpu }

// Run samples until ctx is cancelled.
func (s *Sampler) Run(ctx context.Context) {
	defer func() {
		if s.perf != nil {
			s.perf.close()
		}
	}()
	s.loop(ctx, func(publish bool) {
		s.safeTick(publish)
		if !publish {
			s.perf = newPerfCounters()
		}
	})
}

// Refresh coalesces F5 requests without overlapping driver calls.
func (s *Sampler) Refresh() {
	select {
	case s.refresh <- struct{}{}:
	default:
	}
}

// loop schedules ticks on a fixed grid: each deadline is the previous one plus
// the interval, so the tick's own duration does not stretch the period. A tick
// that overran skips the deadlines it missed instead of bursting to catch up.
// An interval change reschedules from the last tick at once.
func (s *Sampler) loop(ctx context.Context, tick func(publish bool)) {
	interval := func() time.Duration { return time.Duration(s.intervalMs.Load()) * time.Millisecond }
	// The first pass publishes identities only and primes delta counters.
	last := time.Now()
	tick(false)
	next := last.Add(interval())
	timer := time.NewTimer(time.Until(next))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			next = last.Add(interval())
			timer.Reset(max(0, time.Until(next)))
			continue
		case <-s.refresh:
			next = time.Now()
		case <-timer.C:
		}
		last = time.Now()
		tick(true)
		iv := interval()
		next = next.Add(iv)
		if now := time.Now(); !next.After(now) {
			// Late (a slow tick, a suspended machine): resume on the grid.
			missed := now.Sub(next)/iv + 1
			next = next.Add(missed * iv)
		}
		timer.Reset(time.Until(next))
	}
}

// safeTick runs one sample; a panic in a reader (a driver DLL, an odd counter)
// costs that sample, not the whole application.
func (s *Sampler) safeTick(publish bool) {
	defer func() {
		if r := recover(); r != nil {
			s.panics.Add(1)
		}
	}()
	s.tick(publish)
}

func (s *Sampler) tick(publish bool) {
	now := time.Now()
	s.seq++
	snap := &Snapshot{T: now.UnixMilli(), Version: 1, Sequence: s.seq, Pending: !publish}
	snap.DiskUnavailable, snap.DiskRateUnavailable, snap.NetUnavailable = true, true, true

	// --- CPU (per core + total) ---
	cores, err := readCoreTimesInto(s.ncpu, s.coreSpare, &s.coreBuf)
	var totalDelta uint64
	validCores := 0
	if err == nil {
		snap.Cores = make([]float64, len(cores))
		var busySum, allSum float64
		for i, c := range cores {
			if i < len(s.prevCores) {
				p := s.prevCores[i]
				if c.Kernel+c.User < p.Kernel+p.User || c.Idle < p.Idle {
					continue // counters went backwards (CPU set changed): no delta this tick
				}
				dTotal := (c.Kernel + c.User) - (p.Kernel + p.User)
				dIdle := c.Idle - p.Idle
				totalDelta += dTotal
				if dTotal > 0 {
					validCores++
					busy := float64(dTotal-min64(dIdle, dTotal)) * 100 / float64(dTotal)
					snap.Cores[i] = round1(busy)
					busySum += float64(dTotal - min64(dIdle, dTotal))
					allSum += float64(dTotal)
				}
			}
		}
		if allSum > 0 {
			snap.CPU = round1(busySum * 100 / allSum)
		}
		s.coreSpare, s.prevCores = s.prevCores, cores
	} else {
		s.prevCores = nil
	}
	snap.CPUUnavailable = totalDelta == 0 || validCores != len(cores)
	if snap.CPUUnavailable {
		snap.Cores = nil
	}

	// --- memory ---
	if m, ok := readMemory(); ok {
		snap.Mem = m
	} else {
		snap.MemUnavailable = true
	}
	snap.Uptime = uptimeSeconds()

	// --- PDH: disk / network / GPU ---
	var gpuByPID map[uint32]float64
	if s.perf != nil {
		ps := s.perf.read()
		snap.DiskUnavailable, snap.DiskRateUnavailable, snap.NetUnavailable = ps.DiskUnavailable, ps.DiskRateUnavailable, ps.NetUnavailable
		snap.Disk, snap.Net, snap.GPU = ps.Disk, ps.Net, ps.GPU
		snap.CPUFreq, snap.CPUPerfPct = ps.CPUFreq, ps.CPUPerfPct
		snap.Thermal, snap.PowerMeter, snap.PerDisk = ps.Thermal, ps.PowerMeter, ps.PerDisk
		snap.Energy = ps.Energy
		snap.GPUs = ps.GPUs
		gpuByPID = ps.GPUByPID
	}

	// --- processes ---
	raws, perr := readProcessesInto(&s.procBuf, s.rawBuf, s.prevProcs)
	s.rawBuf = raws
	if perr == nil {
		elapsed := now.Sub(s.prevAt).Seconds()
		if s.prevAt.IsZero() || elapsed <= 0 {
			elapsed = 0
		}
		if s.spareProcs == nil {
			s.spareProcs = make(map[uint32]prevProc, len(raws))
		}
		seen := s.spareProcs // last tick's map, recycled: prevProcs is only read here
		clear(seen)
		procs := make([]Proc, 0, len(raws))
		for _, r := range raws {
			pp := Proc{cpuTotal: r.CPUTime,
				CPUUnavailable: true, IOUnavailable: true, NetworkUnavailable: true, GPUUnavailable: !snap.GPU.OK,
				PID: r.PID, PPID: r.PPID, Name: r.Name,
				Mem: r.WorkingSet, Private: r.Private,
				Threads: r.Threads, Handles: r.Handles,
				Prio: prioName(r.BasePrio), Session: r.Session,
			}
			if r.CreateTime > 0 {
				pp.Start = (r.CreateTime - 116444736000000000) / 10000
			}
			if prev, ok := s.prevProcs[r.PID]; ok && prev.create == r.CreateTime {
				if r.CPUTime >= prev.cpu && !snap.CPUUnavailable {
					pp.CPUUnavailable = false
					pp.CPUTimeDelta = r.CPUTime - prev.cpu
					// Core and process totals come from separate OS queries. Their
					// sampling windows can differ, especially for the idle process.
					pp.CPU = round1(math.Min(100, float64(r.CPUTime-prev.cpu)*100/float64(totalDelta)))
				}
				if elapsed > 0 && r.ReadBytes >= prev.read && r.IOBytes-r.ReadBytes >= prev.io-prev.read {
					pp.IOUnavailable = false
					pp.IOBytesDelta = r.IOBytes - prev.io
					pp.readDelta = r.ReadBytes - prev.read
					pp.IO = math.Round(float64(r.IOBytes-prev.io) / elapsed)
				}
			} else if elapsed > 0 && pp.Start > s.prevAt.UnixMilli() && pp.Start <= now.UnixMilli() {
				// A short-lived app may appear only once. Its lifetime counters
				// belong to this interval. Live rates still need two readings.
				pp.bornDuringSample = true
				pp.CPUTimeDelta, pp.IOBytesDelta, pp.readDelta = r.CPUTime, r.IOBytes, r.ReadBytes
			}
			seen[r.PID] = prevProc{create: r.CreateTime, cpu: r.CPUTime, io: r.IOBytes, read: r.ReadBytes, name: r.Name}
			if g, ok := gpuByPID[r.PID]; ok {
				pp.GPU = round1(g)
				pp.GPUEngine = s.perf.gpuRead.scratch.pidEngine[r.PID]
			}
			k := procKey{r.PID, r.CreateTime}
			if r.PID > 4 {
				pp.Path, pp.User = s.meta.lookup(k)
			} else if r.PID == 4 {
				pp.User = systemAccountName() // localized, to match the other SYSTEM processes
			}
			procs = append(procs, pp)
		}
		// Metadata survives exactly as long as its PID instance is alive.
		s.meta.pruneWith(func(k procKey) bool {
			p, ok := seen[k.pid]
			return ok && p.create == k.create
		})
		s.spareProcs, s.prevProcs = s.prevProcs, seen
		if publish {
			markHung(procs)
			if s.network != nil {
				s.network.apply(now, procs)
			}
		}
		snap.Procs = procs
	} else {
		snap.ProcessesUnavailable = true
		clear(s.prevProcs)
	}
	s.prevAt = now

	// name the processes that use each adapter (prevProcs now holds this tick)
	for i := range snap.GPUs {
		for j := range snap.GPUs[i].Procs {
			pr := &snap.GPUs[i].Procs[j]
			if p, ok := s.prevProcs[pr.PID]; ok && p.name != "" {
				pr.Name = p.name
			} else {
				pr.Name = "PID " + itoa(pr.PID)
			}
		}
	}

	if !publish {
		s.mu.Lock()
		s.publishLocked(snap)
		s.mu.Unlock()
		return
	}
	hp := HistPoint{Missing: snap.Missing,
		T: snap.T, CPU: snap.CPU, Mem: round1(snap.Mem.Percent),
		DiskR: snap.Disk.ReadBps, DiskW: snap.Disk.WriteBps, DiskP: snap.Disk.Percent,
		NetRx: snap.Net.RxBps, NetTx: snap.Net.TxBps, GPU: snap.GPU.Percent, GPUOK: snap.GPU.OK,
		// A private copy: History() hands out shallow copies of the ring, and
		// a hist point sharing the snapshot's array would alias for every
		// consumer if anything ever rescaled a core value in place.
		Cores: append([]float64(nil), snap.Cores...),
	}
	for _, g := range snap.GPUs {
		gh := GPUHist{ID: g.ID, Pct: g.Pct, Ded: float64(g.DedicatedUsed), Shr: float64(g.SharedUsed),
			HasUtilization: g.UtilizationAvailable(), HasDedicatedUsage: g.HasDedicatedUsage, HasSharedUsage: g.HasSharedUsage,
			Eng: make(map[string]float64, len(g.Engines))}
		for _, e := range g.Engines {
			gh.Eng[e.Name] = e.Pct
		}
		hp.GPUs = append(hp.GPUs, gh)
	}

	s.mu.Lock()
	// If the clock stepped backwards (NTP, manual change), drop points that now
	// lie in the future, or they would stay in the graphs until time caught up.
	for len(s.hist) > 0 && s.hist[len(s.hist)-1].T > snap.T {
		s.hist[len(s.hist)-1] = HistPoint{}
		s.hist = s.hist[:len(s.hist)-1]
	}
	s.hist = append(s.hist, hp)
	// history length is measured in seconds of wall time, whatever the interval
	cut := snap.T - s.histMax.Load()*1000
	i := 0
	for i < len(s.hist) && s.hist[i].T < cut {
		i++
	}
	if i > 0 {
		n := copy(s.hist, s.hist[i:])
		clear(s.hist[n:])
		s.hist = s.hist[:n]
		// Release excess capacity after a large history-window reduction.
		if cap(s.hist) > 4*len(s.hist) {
			s.hist = append([]HistPoint(nil), s.hist...)
		}
	}
	s.publishLocked(snap)
	s.mu.Unlock()
}

func (s *Sampler) publishLocked(snap *Snapshot) {
	s.latest = snap
	for ch := range s.subs {
		select {
		case ch <- snap:
		default: // slow consumer: drop this frame
		}
	}
}

// Latest returns the most recent snapshot (nil before the first tick).
func (s *Sampler) Latest() *Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.latest
}

// History returns a copy of the history ring.
func (s *Sampler) History() []HistPoint {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]HistPoint(nil), s.hist...)
}

// Subscribe returns a channel of snapshots (one per tick) and a cancel
// function. Cancelling removes the subscription and closes the channel, so a
// consumer ranging over it terminates. Snapshots are shared and must be
// treated as read-only.
func (s *Sampler) Subscribe() (<-chan *Snapshot, func()) {
	ch := make(chan *Snapshot, 2)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	if s.latest != nil {
		ch <- s.latest
	}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		if _, ok := s.subs[ch]; ok {
			delete(s.subs, ch)
			close(ch) // no further sends: the sampler only sends under s.mu
		}
		s.mu.Unlock()
	}
}

// Subscribers reports the number of live stream consumers.
func (s *Sampler) Subscribers() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.subs)
}

// ---- helpers ---------------------------------------------------------------

func prioName(base int32) string {
	switch {
	case base <= 4:
		return "Idle"
	case base <= 6:
		return "BelowNormal"
	case base <= 8:
		return "Normal"
	case base <= 10:
		return "AboveNormal"
	case base <= 13:
		return "High"
	default:
		return "Realtime"
	}
}

func itoa(n uint32) string { return strconv.FormatUint(uint64(n), 10) }

func round1(f float64) float64 { return math.Round(f*10) / 10 }

func min64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}

var (
	sysNameOnce sync.Once
	sysName     = `NT AUTHORITY\SYSTEM`
)

// systemAccountName is the localized DOMAIN\name of LocalSystem (S-1-5-18),
// e.g. NT-AUTORITÄT\SYSTEM on German Windows.
func systemAccountName() string {
	sysNameOnce.Do(func() {
		sid, err := windows.StringToSid("S-1-5-18")
		if err != nil {
			return
		}
		if acct, dom, _, err := sid.LookupAccount(""); err == nil && acct != "" {
			sysName = dom + `\` + acct
		}
	})
	return sysName
}
