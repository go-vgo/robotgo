// Copyright (c) 2016-2026 AtomAI, All rights reserved.
//
// See the COPYRIGHT file at the top-level directory of this distribution and at
// https://github.com/go-vgo/robotgo/blob/master/LICENSE
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0>
//
// This file may not be copied, modified, or distributed
// except according to those terms.

//go:build windows
// +build windows

package clipboard

import (
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/go-vgo/robotgo/internal/cliplock"
	"golang.org/x/sys/windows"
)

// A stale thread error left by an earlier Win32 call must not turn a
// successful GlobalUnlock into a failure (ReadAll returned
// "Thread does not have a clipboard open." on CI).
func TestUnlockIgnoresStaleLastError(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	h, _, err := globalAlloc.Call(gmemMoveable, 2)
	if h == 0 {
		t.Fatal(err)
	}
	defer globalFree.Call(h)

	if l, _, err := globalLock.Call(h); l == 0 {
		t.Fatal(err)
	}

	setLastError.Call(uintptr(windows.ERROR_CLIPBOARD_NOT_OPEN))
	if err := unlock(h); err != nil {
		t.Fatalf("unlock: %v", err)
	}
}

// A transient failure (ERROR_CLIPBOARD_NOT_OPEN right after a write or paste
// on CI) is retried until the call succeeds.
func TestRetryTransient(t *testing.T) {
	calls := 0
	err := retry(func() error {
		calls++
		if calls < 3 {
			return windows.ERROR_CLIPBOARD_NOT_OPEN
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("retry = %v after %d calls", err, calls)
	}
}

// writeAll must retry: the first EmptyClipboard fails with
// ERROR_CLIPBOARD_NOT_OPEN, as WriteAll did on CI.
func TestWriteAllRetries(t *testing.T) {
	cliplock.Lock(t)

	old := emptyClipboard
	defer func() { emptyClipboard = old }()
	calls := 0
	emptyClipboard = procFunc(func(a ...uintptr) (uintptr, uintptr, error) {
		calls++
		if calls == 1 {
			return 0, 0, windows.ERROR_CLIPBOARD_NOT_OPEN
		}
		return old.Call(a...)
	})

	if err := writeAll("retry"); err != nil {
		t.Fatal(err)
	}
	if calls < 2 {
		t.Fatalf("EmptyClipboard called %d times, want a retry", calls)
	}
	if text, err := readAll(); err != nil || text != "retry" {
		t.Fatalf("readAll = %q, %v", text, err)
	}
}

type procFunc func(a ...uintptr) (uintptr, uintptr, error)

func (f procFunc) Call(a ...uintptr) (uintptr, uintptr, error) { return f(a...) }

// Invalid text is a permanent error and must not be retried.
func TestWriteAllInvalidText(t *testing.T) {
	start := time.Now()
	if err := writeAll("a\x00b"); err == nil {
		t.Fatal("writeAll: want error for NUL in text")
	}
	if d := time.Since(start); d >= retryTimeout {
		t.Fatalf("writeAll took %v", d)
	}
}

// A persistent failure is reported once retryTimeout elapses.
func TestRetryTimeout(t *testing.T) {
	old := retryTimeout
	retryTimeout = 30 * time.Millisecond
	defer func() { retryTimeout = old }()

	start := time.Now()
	calls := 0
	err := retry(func() error {
		calls++
		return windows.ERROR_CLIPBOARD_NOT_OPEN
	})
	if !errors.Is(err, windows.ERROR_CLIPBOARD_NOT_OPEN) || calls < 2 {
		t.Fatalf("retry = %v after %d calls", err, calls)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("retry took %v", d)
	}
}
