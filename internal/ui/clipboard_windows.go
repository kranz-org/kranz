package ui

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	clipboardUnicodeText = 13
	globalMoveable       = 0x0002
	messageOnlyWindow    = ^uintptr(2) // HWND_MESSAGE
)

var (
	clipboardUser32        = windows.NewLazySystemDLL("user32.dll")
	clipboardKernel32      = windows.NewLazySystemDLL("kernel32.dll")
	createClipboardWindow  = clipboardUser32.NewProc("CreateWindowExW")
	destroyClipboardWindow = clipboardUser32.NewProc("DestroyWindow")
	openClipboard          = clipboardUser32.NewProc("OpenClipboard")
	closeClipboard         = clipboardUser32.NewProc("CloseClipboard")
	emptyClipboard         = clipboardUser32.NewProc("EmptyClipboard")
	setClipboardData       = clipboardUser32.NewProc("SetClipboardData")
	globalAlloc            = clipboardKernel32.NewProc("GlobalAlloc")
	globalLock             = clipboardKernel32.NewProc("GlobalLock")
	globalUnlock           = clipboardKernel32.NewProc("GlobalUnlock")
	globalFree             = clipboardKernel32.NewProc("GlobalFree")
	copyWideString         = clipboardKernel32.NewProc("lstrcpynW")
)

func writeClipboard(writer io.Writer, payload string) error {
	nativeErr := writeWindowsClipboard(payload)
	if nativeErr == nil {
		return nil
	}
	if err := writeOSCClipboard(writer, payload); err != nil {
		return errors.Join(nativeErr, err)
	}
	return nil
}

func writeWindowsClipboard(payload string) error {
	text := strings.ReplaceAll(payload, "\r\n", "\n")
	data, err := windows.UTF16FromString(strings.ReplaceAll(text, "\n", "\r\n"))
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Windows requires an owner window to publish clipboard data. This
	// message-only window works without changing or activating the terminal.
	class := windows.StringToUTF16Ptr("STATIC")
	owner, _, err := createClipboardWindow.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, messageOnlyWindow, 0, 0, 0)
	if owner == 0 {
		return fmt.Errorf("create clipboard owner: %w", err)
	}
	defer destroyClipboardWindow.Call(owner)

	for attempt := range 6 {
		ok, _, err := openClipboard.Call(owner)
		if ok != 0 {
			break
		}
		if attempt == 5 {
			return fmt.Errorf("open clipboard: %w", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer closeClipboard.Call()

	memory, _, err := globalAlloc.Call(globalMoveable, uintptr(len(data))*unsafe.Sizeof(data[0]))
	if memory == 0 {
		return fmt.Errorf("allocate clipboard text: %w", err)
	}
	defer func() {
		if memory != 0 {
			_, _, _ = globalFree.Call(memory)
		}
	}()
	pointer, _, err := globalLock.Call(memory)
	if pointer == 0 {
		return fmt.Errorf("lock clipboard text: %w", err)
	}
	ok, _, copyErr := copyWideString.Call(pointer, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	_, _, _ = globalUnlock.Call(memory)
	if ok == 0 {
		return fmt.Errorf("copy clipboard text: %w", copyErr)
	}

	if ok, _, err := emptyClipboard.Call(); ok == 0 {
		return fmt.Errorf("empty clipboard: %w", err)
	}
	if ok, _, err := setClipboardData.Call(clipboardUnicodeText, memory); ok == 0 {
		return fmt.Errorf("set clipboard text: %w", err)
	}
	memory = 0 // Windows now owns the memory.
	return nil
}
