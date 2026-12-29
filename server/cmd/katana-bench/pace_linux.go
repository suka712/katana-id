package main

import (
	"runtime"
	"syscall"
	"time"
)

// steadyPace gives the calling goroutine a thread of its own and returns a
// sleep that is accurate to a few microseconds. time.Sleep isn't, on Linux:
// when nothing else is running, Go waits for its timers in whole
// milliseconds, and requests would go out up to 1 ms late.
func steadyPace() (sleep func(time.Duration), done func()) {
	runtime.LockOSThread()
	const prSetTimerslack = 29
	syscall.RawSyscall(syscall.SYS_PRCTL, prSetTimerslack, 1, 0) // 1 ns; the default is 50 µs
	return func(d time.Duration) {
			ts := syscall.NsecToTimespec(int64(d))
			syscall.Nanosleep(&ts, nil) // cut short by a signal: the caller looks at the clock anyway
		}, func() {
			syscall.RawSyscall(syscall.SYS_PRCTL, prSetTimerslack, 0, 0) // back to the default
			runtime.UnlockOSThread()
		}
}
