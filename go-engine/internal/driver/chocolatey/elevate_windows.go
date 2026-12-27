// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package chocolatey

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

type windowsRights struct{}

func (windowsRights) have() bool { return driver.HasAdministratorRights() }

// shellExecuteInfo is SHELLEXECUTEINFOW of shellapi.h.
type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	window     windows.Handle
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instance   windows.Handle
	idList     uintptr
	class      *uint16
	classKey   windows.Handle
	hotKey     uint32
	icon       windows.Handle
	process    windows.Handle
}

const (
	maskNoCloseProcess = 0x00000040 // SEE_MASK_NOCLOSEPROCESS
	maskNoAsync        = 0x00000100 // SEE_MASK_NOASYNC
	maskNoErrorWindow  = 0x00000400 // SEE_MASK_FLAG_NO_UI, which the permission window does not count as
)

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// run opens the permission window of Windows, starts the program without a window of
// its own, and waits for its end.
func (windowsRights) run(watch driver.UpdateWatch, program string, args []string) (int, error) {
	process, err := startAsAdministrator(program, windows.ComposeCommandLine(args))
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(process)
	// Without an ID the caller cannot name the process to other runs, and still waits for it here.
	if id, err := windows.GetProcessId(process); err == nil {
		watch.Start(int(id))
	}
	defer watch.End()
	if _, err := windows.WaitForSingleObject(process, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(process, &code); err != nil {
		return 0, err
	}
	return int(int32(code)), nil
}

// startAsAdministrator returns after the answer in the permission window. The shell can use COM, which
// belongs to a thread, and a thread with COM must not wait without handling its messages. So COM ends
// here, before the wait for the program.
// https://learn.microsoft.com/windows/win32/api/synchapi/nf-synchapi-waitforsingleobject
func startAsAdministrator(program, commandLine string) (windows.Handle, error) {
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(program)
	if err != nil {
		return 0, err
	}
	parameters, err := windows.UTF16PtrFromString(commandLine)
	if err != nil {
		return 0, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE) == nil {
		defer windows.CoUninitialize()
	}
	info := shellExecuteInfo{
		mask: maskNoCloseProcess | maskNoAsync | maskNoErrorWindow, // the second one: it starts nothing after it returned
		verb: verb, file: file, parameters: parameters, show: windows.SW_HIDE,
	}
	info.size = uint32(unsafe.Sizeof(info))
	if started, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); started == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return 0, errRefused
		}
		if errors.Is(err, windows.ERROR_ACCESS_DISABLED_BY_POLICY) {
			return 0, errBlocked
		}
		return 0, fmt.Errorf("the program cannot start as administrator: %w", err)
	}
	if info.process == 0 {
		//lint:ignore ST1005 the sentence begins with a name
		return 0, errors.New("Windows gave no process to wait for")
	}
	return info.process, nil
}
