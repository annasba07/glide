//go:build windows

package native

import (
	"context"
	"image"
	"math"
	"runtime"
	"time"
	"unsafe"

	"glide/internal/agent"
	"glide/internal/wincom"
	"golang.org/x/sys/windows"
)

// Only in-process Windows Runtime interfaces are used. No scripts, temporary
// images, language downloads or external OCR services.
var (
	combase    = windows.NewLazySystemDLL("combase.dll")
	roStart    = combase.NewProc("RoInitialize")
	roStop     = combase.NewProc("RoUninitialize")
	activate   = combase.NewProc("RoGetActivationFactory")
	newString  = combase.NewProc("WindowsCreateString")
	dropString = combase.NewProc("WindowsDeleteString")
	rawString  = combase.NewProc("WindowsGetStringRawBuffer")
	copyString = windows.NewLazySystemDLL("kernel32.dll").NewProc("RtlMoveMemory")
)

func factory(name, iid string) (*wincom.Object, error) {
	buf, err := windows.UTF16FromString(name)
	if err != nil {
		return nil, err
	}
	id, err := windows.GUIDFromString(iid)
	if err != nil {
		return nil, err
	}
	var str uintptr
	hr, _, _ := newString.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)-1), uintptr(unsafe.Pointer(&str)))
	if err := wincom.Error("WindowsCreateString", hr); err != nil {
		return nil, err
	}
	defer dropString.Call(str)
	var obj *wincom.Object
	hr, _, _ = activate.Call(str, uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&obj)))
	if int32(hr) < 0 || obj == nil {
		return nil, agent.ErrTextUnavailable
	}
	return obj, nil
}

func softwareBitmap(f *agent.Frame) (*wincom.Object, error) {
	// OcrEngine expects BGRA8. Never mutate or retain the source pixels.
	src := f.Pixels().Pix
	pixels := make([]byte, len(src))
	for i := 0; i < len(src); i += 4 {
		pixels[i], pixels[i+1], pixels[i+2], pixels[i+3] = src[i+2], src[i+1], src[i], 255
	}
	crypto, err := factory("Windows.Security.Cryptography.CryptographicBuffer", "{320B7E22-3CB0-4CDF-8663-1D28910065EB}")
	if err != nil {
		return nil, err
	}
	defer crypto.Release()
	var buf *wincom.Object
	if err := crypto.Call(9, "CreateFromByteArray", uintptr(len(pixels)), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&buf))); err != nil {
		return nil, err
	}
	defer buf.Release()
	bitmap, err := factory("Windows.Graphics.Imaging.SoftwareBitmap", "{DF0385DB-672F-4A9D-806E-C2442F343E86}")
	if err != nil {
		return nil, err
	}
	defer bitmap.Release()
	const bgra8, ignoreAlpha = 87, 2
	var image *wincom.Object
	bounds := f.Pixels().Rect
	if err := bitmap.Call(10, "CreateCopyWithAlphaFromBuffer", uintptr(unsafe.Pointer(buf)), bgra8, uintptr(bounds.Dx()), uintptr(bounds.Dy()), ignoreAlpha, uintptr(unsafe.Pointer(&image))); err != nil {
		return nil, err
	}
	return image, nil
}

// IAsyncOperation<OcrResult> exposes status and cancellation through a
// separate IAsyncInfo interface. Keep all WinRT objects on this MTA worker.
func awaitOCR(ctx context.Context, op *wincom.Object) (*wincom.Object, error) {
	id, err := windows.GUIDFromString("{00000036-0000-0000-C000-000000000046}")
	if err != nil {
		return nil, err
	}
	var info *wincom.Object
	if err := op.Call(0, "QueryInterface(IAsyncInfo)", uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&info))); err != nil {
		return nil, err
	}
	defer info.Release()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		var status int32
		if err := info.Call(7, "AsyncStatus", uintptr(unsafe.Pointer(&status))); err != nil {
			return nil, err
		}
		if status != 0 {
			if status != 1 {
				return nil, agent.ErrTextUnavailable
			}
			var result *wincom.Object
			if err := op.Call(8, "GetResults", uintptr(unsafe.Pointer(&result))); err != nil {
				return nil, err
			}
			return result, nil
		}
		select {
		case <-ctx.Done():
			_ = info.Call(9, "Cancel")
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}

func lineText(line *wincom.Object) (string, error) {
	var str uintptr
	if err := line.Call(7, "OcrLine.Text", uintptr(unsafe.Pointer(&str))); err != nil {
		return "", err
	}
	if str == 0 {
		return "", nil
	}
	defer dropString.Call(str)
	var length uint32
	ptr, _, _ := rawString.Call(str, uintptr(unsafe.Pointer(&length)))
	if ptr == 0 || length == 0 || length > 4096 {
		return "", agent.ErrTextUnavailable
	}
	// Copy the bounded span before releasing the HSTRING.
	u := make([]uint16, length)
	copyString.Call(uintptr(unsafe.Pointer(&u[0])), ptr, uintptr(length)*2)
	for _, ch := range u {
		if ch == 0 {
			return "", agent.ErrTextUnavailable
		}
	}
	return windows.UTF16ToString(u), nil
}

// IVectorView<T>. Never truncate a list and risk hiding a duplicate.
func eachOCR(ctx context.Context, owner *wincom.Object, limit uint32, visit func(*wincom.Object) error) error {
	var list *wincom.Object
	if err := owner.Call(6, "OCR items", uintptr(unsafe.Pointer(&list))); err != nil {
		return err
	}
	defer list.Release()
	var n uint32
	if err := list.Call(7, "Size", uintptr(unsafe.Pointer(&n))); err != nil {
		return err
	}
	if n > limit {
		return agent.ErrTextUnavailable
	}
	for i := range n {
		if err := ctx.Err(); err != nil {
			return err
		}
		var item *wincom.Object
		if err := list.Call(6, "GetAt", uintptr(i), uintptr(unsafe.Pointer(&item))); err != nil {
			return err
		}
		err := visit(item)
		item.Release()
		if err != nil {
			return err
		}
	}
	return nil
}

func recognize(ctx context.Context, f *agent.Frame) ([]agent.TextLine, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := roStart.Call(1) // RO_INIT_MULTITHREADED
	if err := wincom.Error("RoInitialize", hr); err != nil {
		return nil, err
	}
	defer roStop.Call()
	statics, err := factory("Windows.Media.Ocr.OcrEngine", "{5BFFA85A-3384-3540-9940-699120D428A8}")
	if err != nil {
		return nil, err
	}
	defer statics.Release()
	var engine *wincom.Object
	if err := statics.Call(10, "TryCreateFromUserProfileLanguages", uintptr(unsafe.Pointer(&engine))); err != nil || engine == nil {
		return nil, agent.ErrTextUnavailable
	}
	defer engine.Release()
	bmp, err := softwareBitmap(f)
	if err != nil {
		return nil, err
	}
	defer bmp.Release()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var op *wincom.Object
	if err := engine.Call(6, "RecognizeAsync", uintptr(unsafe.Pointer(bmp)), uintptr(unsafe.Pointer(&op))); err != nil {
		return nil, err
	}
	defer op.Release()
	result, err := awaitOCR(ctx, op)
	if err != nil {
		return nil, err
	}
	defer result.Release()
	var lines []agent.TextLine
	err = eachOCR(ctx, result, 1024, func(line *wincom.Object) error {
		text, err := lineText(line)
		if err != nil {
			return err
		}
		// Bound the expensive word walk to lines eligible for exact lookup.
		if !agent.CleanText(text, 120) {
			return nil
		}
		var box image.Rectangle
		err = eachOCR(ctx, line, 256, func(word *wincom.Object) error {
			var r struct{ X, Y, W, H float32 }
			if err := word.Call(6, "OcrWord.BoundingRect", uintptr(unsafe.Pointer(&r))); err != nil {
				return err
			}
			if !(r.W > 0 && r.H > 0 && r.X >= 0 && r.Y >= 0 && r.X+r.W <= float32(f.Pixels().Rect.Dx()) && r.Y+r.H <= float32(f.Pixels().Rect.Dy())) {
				return agent.ErrTextUnavailable
			}
			box = box.Union(image.Rect(int(r.X), int(r.Y), int(math.Ceil(float64(r.X+r.W))), int(math.Ceil(float64(r.Y+r.H)))))
			return nil
		})
		if err != nil {
			return err
		}
		lines = append(lines, agent.TextLine{Text: text, Box: box})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return lines, ctx.Err()
}
