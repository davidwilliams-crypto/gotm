//go:build windows

package metrics

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"gotm/internal/safepath"
)

// AppUsage aggregates observed intervals, including applications that exit.
// Unknown paths get a separate key and never merge into a known executable.
type AppUsage struct {
	Name, Path                  string
	CPU, IO, Network            uint64
	Read, Write, PeakWorkingSet uint64
	LastSeen                    int64
	HasCPU, HasIO, HasNetwork   bool
}
type usageDays map[int64]map[string]AppUsage

type AppHistory struct {
	erase                        bool
	mu                           sync.Mutex
	days                         usageDays
	path                         string
	save, loaded, dirty, limited bool
	err                          error
	wake, done                   chan struct{}
	close                        chan struct{}
	startup                      map[procKey]AppUsage
	memory                       map[string]uint64
	logon                        int64
	session                      uint32
}

func NewAppHistory(path string, save bool) *AppHistory {
	h := &AppHistory{path: path, save: save, days: make(usageDays), wake: make(chan struct{}, 1), close: make(chan struct{}), done: make(chan struct{}), startup: make(map[procKey]AppUsage)}
	go h.worker()
	return h
}

func (h *AppHistory) worker() {
	defer close(h.done)
	// WTSSessionInfo contains the logon and current FILETIMEs at its end.
	var info *byte
	var size, session uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) == nil {
		if ok, _, _ := procWTSQuerySession.Call(0, uintptr(session), 24, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&size))); ok != 0 && info != nil {
			if size >= 216 {
				buf := unsafe.Slice(info, int(size))
				h.mu.Lock()
				h.logon = (int64(binary.LittleEndian.Uint64(buf[len(buf)-16:])) - 116444736000000000) / 10000
				h.session = session
				h.mu.Unlock()
			}
			_, _, _ = procWTSFreeMemory.Call(uintptr(unsafe.Pointer(info)))
		}
	}
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for {
		h.syncDisk()
		select {
		case <-timer.C:
		case <-h.wake:
		case <-h.close:
			h.syncDisk()
			return
		}
	}
}

func (h *AppHistory) Close() {
	close(h.close)
	select {
	case <-h.done:
	case <-time.After(1500 * time.Millisecond):
	}
}

func (h *AppHistory) Persist(enabled bool) {
	h.mu.Lock()
	h.save = enabled
	h.dirty = true
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func (h *AppHistory) Reset() {
	h.mu.Lock()
	clear(h.days)
	clear(h.memory)
	h.erase = true
	h.limited, h.loaded, h.dirty = false, true, true
	h.err = nil
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func mergeUsage(a, b AppUsage) AppUsage {
	a.Name, a.Path = b.Name, b.Path
	a.CPU += b.CPU
	a.IO += b.IO
	a.Network += b.Network
	a.Read += b.Read
	a.Write += b.Write
	a.PeakWorkingSet = max(a.PeakWorkingSet, b.PeakWorkingSet)
	a.LastSeen = max(a.LastSeen, b.LastSeen)
	a.HasCPU = a.HasCPU || b.HasCPU
	a.HasIO = a.HasIO || b.HasIO
	a.HasNetwork = a.HasNetwork || b.HasNetwork
	return a
}

func (h *AppHistory) trim(day int64) {
	for d := range h.days {
		if d < day-29 || d > day {
			delete(h.days, d)
			h.dirty = true
		}
	}
}

func (h *AppHistory) Add(s *Snapshot) {
	if s.Pending || s.ProcessesUnavailable {
		return
	}
	day := s.T / 86400000
	h.mu.Lock()
	defer h.mu.Unlock()
	h.trim(day)
	apps := h.days[day]
	if apps == nil {
		apps = make(map[string]AppUsage)
		h.days[day] = apps
	}
	if h.memory == nil {
		h.memory = make(map[string]uint64)
	}
	memory := h.memory
	clear(memory)
	for i := range s.Procs {
		p := &s.Procs[i]
		if p.PID == 0 {
			continue
		}
		key := strings.ToLower(p.Path)
		if key == "" {
			key = "?" + strings.ToLower(p.Name)
		}
		if _, ok := apps[key]; !ok && len(apps) >= 4096 {
			h.limited = true
			continue
		}
		memory[key] += p.Mem
		delta := AppUsage{Name: p.Name, Path: p.Path, LastSeen: s.T, PeakWorkingSet: memory[key]}
		if !p.CPUUnavailable || p.bornDuringSample {
			delta.CPU, delta.HasCPU = p.CPUTimeDelta, true
		}
		if !p.IOUnavailable || p.bornDuringSample {
			delta.IO, delta.HasIO = p.IOBytesDelta, true
			delta.Read, delta.Write = p.readDelta, p.IOBytesDelta-p.readDelta
		}
		if !p.NetworkUnavailable {
			delta.Network, delta.HasNetwork = p.NetworkBytes, true
		}
		apps[key] = mergeUsage(apps[key], delta)
		if s.T >= h.logon && s.T-h.logon <= 60000 && p.Session == h.session && p.Start >= h.logon && p.Path != "" {
			h.startup[procKey{p.PID, p.Start}] = AppUsage{Path: key, CPU: p.cpuTotal}
		}
	}
	h.dirty = true
}

func (h *AppHistory) StartupCPU() map[string]uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]uint64{}
	for _, u := range h.startup {
		out[u.Path] += u.CPU
	}
	return out
}

// Totals combines all retained observations.
func (h *AppHistory) Totals() ([]AppUsage, error) {
	return h.TotalsSince(time.Time{})
}

// TotalsSince returns daily totals from the UTC day containing start.
// Using the stored buckets keeps range changes independent of persistence.
func (h *AppHistory) TotalsSince(start time.Time) ([]AppUsage, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	sums := make(map[string]AppUsage)
	for d, day := range h.days {
		if d < start.UnixMilli()/86400000 {
			continue
		}
		for key, v := range day {
			sums[key] = mergeUsage(sums[key], v)
		}
	}
	out := make([]AppUsage, 0, len(sums))
	for _, v := range sums {
		out = append(out, v)
	}
	if h.limited {
		return out, fmt.Errorf("partial history, daily application limit reached")
	}
	return out, h.err
}

// Disk work runs on one writer. Snapshot readers never wait for disk I/O.
func (h *AppHistory) syncDisk() {
	h.mu.Lock()
	save, load, erase := h.save, !h.loaded, h.erase
	h.mu.Unlock()
	if !save && !erase {
		return
	}
	if !safepath.WritableFile(h.path) {
		h.mu.Lock()
		h.err = errRedirectedPath
		h.mu.Unlock()
		return
	}
	if erase {
		err := os.Remove(h.path)
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		h.mu.Lock()
		h.err = err
		h.erase = err != nil
		h.mu.Unlock()
		if err != nil || !save {
			return
		}
	}
	if load {
		var days usageDays
		f, err := os.Open(h.path)
		if err == nil {
			const limit = 32 << 20
			var data []byte
			data, err = io.ReadAll(io.LimitReader(f, limit+1))
			_ = f.Close()
			if err == nil && len(data) > limit {
				err = errors.New("history exceeds size limit")
			}
			if err == nil {
				err = json.Unmarshal(data, &days)
			}
		}
		h.mu.Lock()
		if !h.loaded {
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				h.err = err
				h.mu.Unlock()
				return
			}
			for day, apps := range days {
				if h.days[day] == nil {
					h.days[day] = apps
					continue
				}
				for key, v := range apps {
					h.days[day][key] = mergeUsage(h.days[day][key], v)
				}
			}
			h.trim(time.Now().UnixMilli() / 86400000)
			h.loaded = true
		}
		h.mu.Unlock()
	}
	h.mu.Lock()
	if !h.save || !h.dirty {
		h.mu.Unlock()
		return
	}
	days := make(usageDays, len(h.days))
	for k, v := range h.days {
		days[k] = maps.Clone(v)
	}
	h.dirty = false
	h.mu.Unlock()
	data, err := json.Marshal(days)
	if err == nil {
		err = writeUsage(h.path, data)
	}
	h.mu.Lock()
	h.err = err
	if err != nil {
		h.dirty = true
	}
	h.mu.Unlock()
}

func writeUsage(path string, data []byte) error {
	if len(data) > 32<<20 {
		return errors.New("history exceeds size limit")
	}
	f, err := os.CreateTemp(filepath.Dir(path), "usage-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
