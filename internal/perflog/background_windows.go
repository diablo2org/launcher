package perflog

import (
	"log/slog"
	"runtime"

	"golang.org/x/sys/windows"
)

var setThreadPriority = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadPriority")

// threadModeBackgroundBegin is THREAD_MODE_BACKGROUND_BEGIN: the thread's
// processor, disk and memory use all give way to everything else.
const threadModeBackgroundBegin = 0x00010000

// Background keeps the calling goroutine on a thread of its own, which Windows
// runs only when nothing else wants the PC. The thread ends with the
// goroutine.
func Background() {
	runtime.LockOSThread()
	if ok, _, err := setThreadPriority.Call(uintptr(windows.CurrentThread()), threadModeBackgroundBegin); ok == 0 {
		slog.Warn("performance logs: can't lower the thread's priority", "err", err)
	}
}
