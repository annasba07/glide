//go:build windows

package uitest

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Itinerary is a hosted-runner-only, process-owned Windows Forms window.
// The control handles come from our own child's pipe. Never search for a
// similar window by caption, or read a supplied third-party control.
type Itinerary struct {
	Handle uintptr
	Fields [3]uintptr
	child  *exec.Cmd
	cancel context.CancelFunc
}

func StartItinerary(parent context.Context, fixture string) (*Itinerary, error) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GLIDE_TEST_FORM") != "1" || runtime.GOARCH != "amd64" {
		return nil, errors.New("requires the hosted Windows x64 form test")
	}
	ctx, cancel := context.WithCancel(parent)
	child := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-File", fixture)
	child.Stderr = os.Stderr
	out, err := child.StdoutPipe()
	if err == nil {
		err = child.Start()
	}
	if err != nil {
		cancel()
		return nil, err
	}
	form := &Itinerary{child: child, cancel: cancel}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err == nil {
		_, err = fmt.Sscanf(line, "ready %d %d %d %d", &form.Handle, &form.Fields[0], &form.Fields[1], &form.Fields[2])
	}
	if err != nil {
		form.Close()
		return nil, fmt.Errorf("fixture handshake: %w", err)
	}
	for _, h := range []uintptr{form.Handle, form.Fields[0], form.Fields[1], form.Fields[2]} {
		if !form.Owns(h) {
			form.Close()
			return nil, errors.New("unrecognized fixture control")
		}
	}
	return form, nil
}

func (f *Itinerary) ID() string { return fmt.Sprintf("%x-%x", f.child.Process.Pid, f.Handle) }

func (f *Itinerary) Owns(h uintptr) bool {
	if h == 0 || f.Handle == 0 || h != f.Handle && h != f.Fields[0] && h != f.Fields[1] && h != f.Fields[2] {
		return false
	}
	var owner uint32
	_, err := windows.GetWindowThreadProcessId(windows.HWND(h), &owner)
	root, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("GetAncestor").Call(h, 2)
	return err == nil && int(owner) == f.child.Process.Pid && root == f.Handle
}

// Check the destination independently of the accessibility provider.
func (f *Itinerary) Read(h uintptr) (string, error) {
	if h == f.Handle || !f.Owns(h) {
		return "", errors.New("test control changed owners")
	}
	var text [128]uint16
	ok, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(h, 0xd, uintptr(len(text)), uintptr(unsafe.Pointer(&text[0])), 0x23, 500, 0)
	if ok == 0 {
		return "", errors.New("cannot read back the test control")
	}
	return windows.UTF16ToString(text[:]), nil
}

func (f *Itinerary) Close() {
	f.cancel()
	_ = f.child.Wait()
}
