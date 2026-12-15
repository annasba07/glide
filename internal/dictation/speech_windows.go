//go:build windows

// Package dictation recognizes previously recorded mono PCM16 audio. It
// never opens a microphone or falls back to a network provider.
package dictation

import (
	"context"
	"errors"
	"strings"
	"time"
	"unsafe"

	"glide/internal/wincom"
	"golang.org/x/sys/windows"
)

// The SAPI in-process recognizer takes an ISpStream backed by an IStream
// in memory. No default audio input or shared recognizer is used. Slots
// below are the stable COM interfaces from the Windows SDK's sapi.h.
var newMemory = windows.NewLazySystemDLL("ole32.dll").NewProc("CreateStreamOnHGlobal")

func audioStream(pcm []byte) (*wincom.Object, error) {
	var mem *wincom.Object
	hr, _, _ := newMemory.Call(0, 1, uintptr(unsafe.Pointer(&mem)))
	if err := wincom.Error("CreateStreamOnHGlobal", hr); err != nil {
		return nil, err
	}
	defer mem.Release()
	var written uint32
	if err := mem.Call(4, "Write", uintptr(unsafe.Pointer(&pcm[0])), uintptr(len(pcm)), uintptr(unsafe.Pointer(&written))); err != nil {
		return nil, err
	}
	if int(written) != len(pcm) {
		return nil, errors.New("could not prepare the voice clip")
	}
	if err := mem.Call(5, "Seek", 0, 0, 0); err != nil {
		return nil, err
	}
	formatID, err := windows.GUIDFromString("{C31ADBAE-527F-4FF5-A230-F62BB61FF70C}") // SPDFID_WaveFormatEx
	if err != nil {
		return nil, err
	}
	format := struct {
		formatTag, channels        uint16
		samplesPerSec, bytesPerSec uint32
		blockAlign, bits, extra    uint16
	}{1, 1, 16000, 32000, 2, 16, 0}
	stream, err := wincom.Instance("{715D9C59-4442-11D2-9605-00C04F8EE628}", "{12E3CCA9-7518-44C5-A5E7-BA5A79CB929E}")
	if err != nil {
		return nil, err
	}
	if err := stream.Call(15, "SetBaseStream", uintptr(unsafe.Pointer(mem)), uintptr(unsafe.Pointer(&formatID)), uintptr(unsafe.Pointer(&format))); err != nil {
		stream.Release()
		return nil, err
	}
	return stream, nil
}

type speechEvent struct {
	id, kind uint16
	stream   uint32
	offset   uint64
	wparam   uintptr
	value    unsafe.Pointer
}

const (
	endStream   = 34
	recognition = 38
	interest    = 1<<30 | 1<<33 | 1<<endStream | 1<<recognition
)

func eventText(e speechEvent) (string, error) {
	if e.value == nil {
		return "", nil
	}
	switch e.kind {
	case 1, 2:
		result := (*wincom.Object)(e.value)
		defer result.Release()
		if e.id == recognition && e.kind == 2 {
			var value *uint16
			if err := result.Call(5, "GetText", 0, 0xffffffff, 1, uintptr(unsafe.Pointer(&value)), 0); err != nil {
				return "", err
			}
			if value == nil {
				return "", nil
			}
			defer windows.CoTaskMemFree(unsafe.Pointer(value))
			return windows.UTF16PtrToString(value), nil
		}
	case 3, 4:
		windows.CoTaskMemFree(e.value)
	}
	return "", nil
}

func collect(ctx context.Context, listener *wincom.Object) (string, error) {
	var phrases []string
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		// A bounded wait keeps Stop responsive, including a silent clip.
		if err := listener.Call(8, "WaitForNotifyEvent", 50); err != nil {
			return "", err
		}
		for {
			var event speechEvent
			var count uint32
			if err := listener.Call(11, "GetEvents", 1, uintptr(unsafe.Pointer(&event)), uintptr(unsafe.Pointer(&count))); err != nil {
				return "", err
			}
			if count == 0 {
				break
			}
			part, err := eventText(event)
			if err != nil {
				return "", err
			}
			if part != "" {
				phrases = append(phrases, part)
			}
			if event.id == endStream {
				return strings.Join(phrases, " "), nil
			}
		}
	}
}

// Recognize expects raw signed little-endian 16 kHz samples without a WAV header.
func Recognize(parent context.Context, pcm []byte) (string, error) {
	if err := parent.Err(); err != nil {
		return "", err
	}
	if len(pcm) < 3200 || len(pcm) > maxPCM || len(pcm)%2 != 0 || unsafe.Sizeof(uintptr(0)) != 8 {
		return "", errors.New("invalid PCM audio or unsupported system")
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	end, err := wincom.Begin()
	if err != nil {
		return "", err
	}
	defer end()
	stream, err := audioStream(pcm)
	if err != nil {
		return "", err
	}
	defer stream.Release()
	recognizer, err := wincom.Instance("{41B89B6B-9399-11D2-9623-00C04F8EE628}", "{C2B5F241-DAA0-4507-9E16-5A1EAA2B7A5C}")
	if err != nil {
		return "", err
	}
	defer recognizer.Release()
	if err := recognizer.Call(9, "SetInput", uintptr(unsafe.Pointer(stream)), 1); err != nil {
		return "", err
	}
	var listener *wincom.Object
	if err := recognizer.Call(12, "CreateRecoContext", uintptr(unsafe.Pointer(&listener))); err != nil {
		return "", err
	}
	defer listener.Release()
	if err := listener.Call(7, "SetNotifyWin32Event"); err != nil {
		return "", err
	}
	if err := listener.Call(10, "SetInterest", interest, interest); err != nil {
		return "", err
	}
	var grammar *wincom.Object
	if err := listener.Call(14, "CreateGrammar", 1, uintptr(unsafe.Pointer(&grammar))); err != nil {
		return "", err
	}
	defer grammar.Release()
	if err := grammar.Call(20, "LoadDictation", 0, 0); err != nil {
		return "", err
	}
	if err := grammar.Call(22, "SetDictationState", 1); err != nil {
		return "", err
	}
	defer recognizer.Call(17, "SetRecoState", 3) // inactive, discard unprocessed audio
	return collect(ctx, listener)
}
