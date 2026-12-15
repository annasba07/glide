//go:build darwin

package dictation

import (
	"runtime"
	"testing"

	"github.com/ebitengine/purego/objc"
)

func TestMacSpeechABI(t *testing.T) {
	if err := loadSpeech(); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := appleClass("NSAutoreleasePool").Send(selector("new"))
	defer pool.Send(selector("drain"))
	// No recognizer, microphone or permission prompt is created here.
	data := make([]byte, 3200)
	data[1] = 0x40
	buffer, err := samples(data)
	if err != nil {
		t.Fatal(err)
	}
	defer buffer.Send(selector("release"))
	floats := objc.Send[**float32](buffer, selector("floatChannelData"))
	if **floats != 0.5 || uint32(buffer.Send(selector("frameLength"))) != 1600 {
		t.Fatal("wrong native PCM buffer")
	}
	for class, method := range map[string]string{
		"SFSpeechRecognizer":                    "supportsOnDeviceRecognition",
		"SFSpeechAudioBufferRecognitionRequest": "appendAudioPCMBuffer:",
	} {
		if !objc.Send[bool](appleClass(class), selector("instancesRespondToSelector:"), selector(method)) {
			t.Fatal(class, method)
		}
	}
}
