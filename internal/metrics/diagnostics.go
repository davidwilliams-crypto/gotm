//go:build windows

package metrics

import (
	"encoding/xml"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/tailscale/win"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Enumerate only visible top-level windows on this desktop. Never send a
// synchronous message to an application that might have stopped pumping.
var (
	userWindows    = windows.NewLazySystemDLL("user32.dll")
	enumAppWindows = userWindows.NewProc("EnumWindows")
	hungAppWindow  = userWindows.NewProc("IsHungAppWindow")
	hungMu         sync.Mutex
	hungPIDs       map[uint32]bool
	checkWindow    = windows.NewCallback(func(hwnd win.HWND, _ uintptr) uintptr {
		if win.IsWindowVisible(hwnd) {
			if hung, _, _ := hungAppWindow.Call(uintptr(hwnd)); hung != 0 {
				var pid uint32
				if win.GetWindowThreadProcessId(hwnd, &pid) != 0 {
					hungPIDs[pid] = true
				}
			}
		}
		return 1
	})
)

func markHung(procs []Proc) {
	hungMu.Lock()
	defer hungMu.Unlock()
	if hungAppWindow.Find() != nil {
		return
	}
	hungPIDs = make(map[uint32]bool)
	_, _, _ = enumAppWindows.Call(checkWindow, 0)
	for i := range procs {
		procs[i].Hung = hungPIDs[procs[i].PID]
	}
	hungPIDs = nil
}

var (
	eventLogDLL = windows.NewLazySystemDLL("wevtapi.dll")
	evtQuery    = eventLogDLL.NewProc("EvtQuery")
	evtNext     = eventLogDLL.NewProc("EvtNext")
	evtRender   = eventLogDLL.NewProc("EvtRender")
	evtClose    = eventLogDLL.NewProc("EvtClose")
)

type appEvent struct {
	ID       int `xml:"System>EventID"`
	Provider struct {
		Name string `xml:"Name,attr"`
	} `xml:"System>Provider"`
	Created struct {
		Time string `xml:"SystemTime,attr"`
	} `xml:"System>TimeCreated"`
	Fields []struct {
		Key   string `xml:"Name,attr"`
		Value string `xml:",chardata"`
	} `xml:"EventData>Data"`
}

func (e *appEvent) field(name string, fallback int) string {
	for _, v := range e.Fields {
		if v.Key == name {
			return strings.TrimSpace(v.Value)
		}
	}
	if fallback >= 0 && fallback < len(e.Fields) && e.Fields[fallback].Key == "" {
		return strings.TrimSpace(e.Fields[fallback].Value)
	}
	return ""
}

// Bound query size, time spent waiting for the log service and XML size.
// EvtQuery requires EvtNext on the same thread.
func readEvents(channel, query string, limit int) ([]appEvent, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	path, _ := windows.UTF16PtrFromString(channel)
	filter, _ := windows.UTF16PtrFromString(query)
	h, _, err := evtQuery.Call(0, uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(filter)), 0x201)
	if h == 0 {
		return nil, err
	}
	defer func() { _, _, _ = evtClose.Call(h) }()
	var events []appEvent
	buf := make([]uint16, 4096)
	for range limit {
		var entry uintptr
		var n, used, props uint32
		ok, _, err := evtNext.Call(h, 1, uintptr(unsafe.Pointer(&entry)), 500, 0, uintptr(unsafe.Pointer(&n)))
		if ok == 0 {
			if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
				break
			}
			return events, err
		}
		for {
			ok, _, err = evtRender.Call(0, entry, 1, uintptr(len(buf)*2), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&used)), uintptr(unsafe.Pointer(&props)))
			if ok != 0 || !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || used > 512*1024 || used <= uint32(len(buf)*2) {
				break
			}
			buf = make([]uint16, (used+1)/2)
		}
		_, _, _ = evtClose.Call(entry)
		if ok == 0 {
			return events, err
		}
		var ev appEvent
		if err := xml.Unmarshal([]byte(windows.UTF16ToString(buf[:used/2])), &ev); err != nil {
			return events, err
		}
		events = append(events, ev)
	}
	return events, nil
}

type AppFailure struct{ When, Kind, Name, Module, Code, Path string }

func parseFailure(e appEvent) (AppFailure, bool) {
	when, err := time.Parse(time.RFC3339Nano, e.Created.Time)
	if err != nil {
		return AppFailure{}, false
	}
	f := AppFailure{When: when.Local().Format("2006-01-02 15:04:05"), Name: e.field("AppName", 0)}
	switch {
	case e.ID == 1000 && e.Provider.Name == "Application Error":
		f.Kind, f.Module, f.Code, f.Path = "Crash", e.field("ModuleName", 3), e.field("ExceptionCode", 6), e.field("AppPath", 10)
	case e.ID == 1002 && e.Provider.Name == "Application Hang":
		f.Kind, f.Path = "Hang", e.field("ExeFileName", 5)
		if f.Name == "" {
			f.Name = e.field("ExeFileName", 0)
		}
		if path := e.field("ExeFilePath", -1); path != "" {
			f.Path = path
		}
	default:
		return AppFailure{}, false
	}
	return f, f.Name != ""
}

func ReadFailures() ([]AppFailure, error) {
	events, err := readEvents("Application", "*[System[(EventID=1000 and Provider[@Name='Application Error']) or (EventID=1002 and Provider[@Name='Application Hang'])]]", 100)
	var out []AppFailure
	for _, e := range events {
		if f, ok := parseFailure(e); ok {
			out = append(out, f)
		}
	}
	return out, err
}

// Windows event 101 reports a measured startup slowdown. It cannot establish
// that an unlisted app had low impact. Only match the exact executable path.
func StartupDelays() (map[string]string, error) {
	events, err := readEvents("Microsoft-Windows-Diagnostics-Performance/Operational", "*[System[EventID=101 and TimeCreated[timediff(`SystemTime)<=2592000000]]]", 128)
	out := make(map[string]string)
	for _, e := range events {
		path := strings.ToLower(e.field("Path", -1))
		delay, parseErr := strconv.ParseUint(e.field("DegradationTime", -1), 10, 32)
		if parseErr != nil || delay == 0 || !filepath.IsAbs(path) || out[path] != "" {
			continue
		}
		out[path] = fmt.Sprintf("Slow · +%d ms", delay)
	}
	return out, err
}

func StartupImpact(item StartupItem, delays map[string]string, observed map[string]uint64) string {
	if !item.Enabled {
		return "Disabled"
	}
	file := strings.TrimSpace(item.Command)
	if !strings.HasSuffix(strings.ToLower(file), ".exe") || strings.HasPrefix(file, "\"") {
		parts, err := windows.DecomposeCommandLine(file)
		if err != nil || len(parts) == 0 {
			return "Not measured"
		}
		file = parts[0]
	}
	if path, err := registry.ExpandString(file); err == nil {
		file = path
	}
	key := strings.ToLower(file)
	if v := delays[key]; v != "" {
		return v
	}
	if ticks, ok := observed[key]; ok {
		ms := ticks / 10000
		level := "Low"
		if ms > 1000 {
			level = "High"
		} else if ms >= 300 {
			level = "Medium"
		}
		return fmt.Sprintf("%s CPU · %d ms", level, ms)
	}
	return "Not measured"
}
