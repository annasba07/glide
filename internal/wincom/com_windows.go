//go:build windows

// Package wincom provides the small COM surface shared by Windows speech
// and accessibility lookups. Its callers use 64-bit Windows SDK layouts.
package wincom

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var create = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")

func Begin() (func(), error) {
	runtime.LockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil && !errors.Is(err, syscall.Errno(1)) {
		runtime.UnlockOSThread()
		return nil, err
	}
	return func() { windows.CoUninitialize(); runtime.UnlockOSThread() }, nil
}

type Object struct{ methods *[85]uintptr }

func Error(method string, hr uintptr) error {
	if int32(hr) >= 0 {
		return nil
	}
	return fmt.Errorf("Windows %s failed (0x%08x)", method, uint32(hr))
}

//go:uintptrescapes
func (o *Object) Call(slot int, name string, args ...uintptr) error {
	if o == nil {
		return fmt.Errorf("Windows %s interface unavailable", name)
	}
	argv := append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)
	hr, _, _ := syscall.SyscallN(o.methods[slot], argv...)
	return Error(name, hr)
}

func (o *Object) Release() {
	if o != nil {
		_ = o.Call(2, "Release")
	}
}

func Instance(clsid, iid string) (*Object, error) {
	class, err := windows.GUIDFromString(clsid)
	if err != nil {
		return nil, err
	}
	id, err := windows.GUIDFromString(iid)
	if err != nil {
		return nil, err
	}
	var obj *Object
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(&class)), 0, 1, uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&obj)))
	if err := Error("CoCreateInstance", hr); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, errors.New("Windows component unavailable")
	}
	return obj, nil
}
