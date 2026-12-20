package httpexec

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// On Windows Go's monotonic clock advances with the system timer tick (~0.5 ms), so time.Since
// rounds a fast local call to 0 or 0.5 ms. QueryPerformanceCounter has sub-microsecond resolution.
var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	qpc      = kernel32.NewProc("QueryPerformanceCounter")
	qpf      = kernel32.NewProc("QueryPerformanceFrequency")
	qpcFreq  = func() int64 {
		var f int64
		if qpf.Find() != nil {
			return 0
		}
		_, _, _ = qpf.Call(uintptr(unsafe.Pointer(&f))) // nosemgrep: go.lang.security.audit.unsafe.use-of-unsafe-block -- Win32 out-parameter to a local int64, as syscall requires (never fails on XP and later)
		return f
	}()
)

type stopwatch struct {
	ticks int64
	start time.Time
}

func startStopwatch() stopwatch {
	s := stopwatch{start: time.Now()}
	if qpcFreq > 0 {
		_, _, _ = qpc.Call(uintptr(unsafe.Pointer(&s.ticks))) // nosemgrep: go.lang.security.audit.unsafe.use-of-unsafe-block -- Win32 out-parameter to a local int64, as syscall requires
	}
	return s
}

func (s stopwatch) elapsed() time.Duration {
	if qpcFreq <= 0 {
		return time.Since(s.start)
	}
	var now int64
	_, _, _ = qpc.Call(uintptr(unsafe.Pointer(&now))) // nosemgrep: go.lang.security.audit.unsafe.use-of-unsafe-block -- Win32 out-parameter to a local int64, as syscall requires
	d := now - s.ticks
	return time.Duration(d/qpcFreq)*time.Second + time.Duration(d%qpcFreq*int64(time.Second)/qpcFreq)
}
