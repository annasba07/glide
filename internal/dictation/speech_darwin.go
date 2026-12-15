//go:build darwin

package dictation

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var selector = objc.RegisterName

func appleClass(s string) objc.ID { return objc.ID(objc.GetClass(s)) }

var unavailable = errors.New("on-device speech is unavailable for this Mac or language. Try local Whisper")
var loadSpeech = sync.OnceValue(func() error {
	for _, name := range []string{"Foundation", "AVFoundation", "Speech"} {
		if _, err := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			return unavailable
		}
	}
	for _, name := range []string{"AVAudioPCMBuffer", "AVAudioFormat", "SFSpeechRecognizer", "SFSpeechAudioBufferRecognitionRequest"} {
		if appleClass(name) == 0 {
			return unavailable
		}
	}
	return nil
})

func permission(ctx context.Context) error {
	cls := appleClass("SFSpeechRecognizer")
	state := cls.Send(selector("authorizationStatus"))
	if state == 0 {
		// Never request access without the purpose string. This also
		// protects developers running a bare executable outside Glide.app.
		bundle := appleClass("NSBundle").Send(selector("mainBundle"))
		key := appleClass("NSString").Send(selector("stringWithUTF8String:"), "NSSpeechRecognitionUsageDescription")
		if bundle.Send(selector("objectForInfoDictionaryKey:"), key) == 0 {
			return errors.New("use the packaged Glide.app for system speech")
		}
		reply := make(chan int, 1)
		block := objc.NewBlock(func(_ objc.Block, status int) { reply <- status })
		defer block.Release()
		cls.Send(selector("requestAuthorization:"), block)
		select {
		case status := <-reply:
			state = objc.ID(status)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if state != 3 {
		return errors.New("allow Speech Recognition for Glide in System Settings or use local Whisper")
	}
	return nil
}

// The audio is copied into AVFoundation-owned memory before the asynchronous
// request. No temporary audio file or Go pointer is retained by Speech.
func samples(pcm []byte) (objc.ID, error) {
	format := appleClass("AVAudioFormat").Send(selector("alloc")).Send(selector("initStandardFormatWithSampleRate:channels:"), float64(16000), uint32(1))
	if format == 0 {
		return 0, unavailable
	}
	defer format.Send(selector("release"))
	frames := len(pcm) / 2
	buffer := appleClass("AVAudioPCMBuffer").Send(selector("alloc")).Send(selector("initWithPCMFormat:frameCapacity:"), format, uint32(frames))
	if buffer == 0 {
		return 0, unavailable
	}
	buffer.Send(selector("setFrameLength:"), uint32(frames))
	channels := objc.Send[**float32](buffer, selector("floatChannelData"))
	if channels == nil || *channels == nil {
		buffer.Send(selector("release"))
		return 0, unavailable
	}
	out := unsafe.Slice(*channels, frames)
	for i := range out {
		value := int16(uint16(pcm[2*i]) | uint16(pcm[2*i+1])<<8)
		out[i] = float32(value) / 32768
	}
	return buffer, nil
}

func Recognize(parent context.Context, pcm []byte) (string, error) {
	if err := parent.Err(); err != nil {
		return "", err
	}
	if len(pcm) < 3200 || len(pcm) > maxPCM || len(pcm)%2 != 0 {
		return "", errWave
	}
	if err := loadSpeech(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(parent, time.Minute)
	defer cancel()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := appleClass("NSAutoreleasePool").Send(selector("new"))
	defer pool.Send(selector("drain"))
	if err := permission(ctx); err != nil {
		return "", err
	}
	recognizer := appleClass("SFSpeechRecognizer").Send(selector("new"))
	if recognizer == 0 {
		return "", unavailable
	}
	defer recognizer.Send(selector("release"))
	if !objc.Send[bool](recognizer, selector("supportsOnDeviceRecognition")) {
		return "", unavailable
	}
	request := appleClass("SFSpeechAudioBufferRecognitionRequest").Send(selector("new"))
	if request == 0 {
		return "", unavailable
	}
	defer request.Send(selector("release"))
	request.Send(selector("setRequiresOnDeviceRecognition:"), true)
	request.Send(selector("setShouldReportPartialResults:"), false)
	if !objc.Send[bool](request, selector("requiresOnDeviceRecognition")) {
		return "", unavailable
	}
	buffer, err := samples(pcm)
	if err != nil {
		return "", err
	}
	defer buffer.Send(selector("release"))
	type answer struct {
		text string
		err  error
	}
	output := make(chan answer, 1)
	var once sync.Once
	block := objc.NewBlock(func(_ objc.Block, result, problem objc.ID) {
		if result != 0 && objc.Send[bool](result, selector("isFinal")) {
			once.Do(func() {
				str := result.Send(selector("bestTranscription")).Send(selector("formattedString"))
				output <- answer{text: objc.Send[string](str, selector("UTF8String"))}
			})
		} else if problem != 0 {
			once.Do(func() {
				output <- answer{err: errors.New("system speech could not transcribe the clip. Try again or choose local Whisper")}
			})
		}
	})
	defer block.Release()
	task := recognizer.Send(selector("recognitionTaskWithRequest:resultHandler:"), request, block)
	if task == 0 {
		return "", unavailable
	}
	request.Send(selector("appendAudioPCMBuffer:"), buffer)
	request.Send(selector("endAudio"))
	select {
	case a := <-output:
		return a.text, a.err
	case <-ctx.Done():
		task.Send(selector("cancel"))
		return "", ctx.Err()
	}
}
