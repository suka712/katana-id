//go:build !linux

package main

import "time"

// steadyPace returns the sleep used between sends. Elsewhere time.Sleep is
// accurate enough; see pace_linux.go.
func steadyPace() (sleep func(time.Duration), done func()) { return time.Sleep, func() {} }
