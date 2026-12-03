//go:build windows

package tui

import (
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// IsTerminal: f is a console.
func IsTerminal(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}

// MakeRaw turns the console's input to raw VT input (keys as the escapes a terminal sends) and
// its output to VT processing; restore puts both back.
func MakeRaw(in, out *os.File) (restore func(), err error) {
	hin, hout := windows.Handle(in.Fd()), windows.Handle(out.Fd())
	var inMode, outMode uint32
	if err := windows.GetConsoleMode(hin, &inMode); err != nil {
		return nil, err
	}
	_ = windows.GetConsoleMode(hout, &outMode)
	raw := inMode &^ (windows.ENABLE_ECHO_INPUT | windows.ENABLE_LINE_INPUT | windows.ENABLE_PROCESSED_INPUT | windows.ENABLE_QUICK_EDIT_MODE)
	raw |= windows.ENABLE_VIRTUAL_TERMINAL_INPUT | windows.ENABLE_EXTENDED_FLAGS | windows.ENABLE_WINDOW_INPUT
	if err := windows.SetConsoleMode(hin, raw); err != nil {
		return nil, err
	}
	_ = windows.SetConsoleMode(hout, outMode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.DISABLE_NEWLINE_AUTO_RETURN)
	return func() {
		_ = windows.SetConsoleMode(hin, inMode)
		_ = windows.SetConsoleMode(hout, outMode)
	}, nil
}

// Size is the window's width and height in cells.
func Size(out *os.File) (w, h int) {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(out.Fd()), &info); err != nil {
		return 80, 24
	}
	return int(info.Window.Right-info.Window.Left) + 1, int(info.Window.Bottom-info.Window.Top) + 1
}

// WatchSize sends on ch each time the window's size changes (polled), till stop.
func WatchSize(out *os.File, ch chan<- struct{}) (stop func()) {
	done := make(chan struct{})
	go func() {
		w, h := Size(out)
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				if nw, nh := Size(out); nw != w || nh != h {
					w, h = nw, nh
					select {
					case ch <- struct{}{}:
					default:
					}
				}
			case <-done:
				return
			}
		}
	}()
	return func() { close(done) }
}

// Suspend: a console has no job control.
func Suspend() bool { return false }

// Prepare turns VT processing on for out (so escapes draw even before raw mode); the undo.
func Prepare(out *os.File) func() {
	h := windows.Handle(out.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return func() {}
	}
	_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	return func() { _ = windows.SetConsoleMode(h, mode) }
}
