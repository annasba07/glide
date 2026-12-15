package dictation

import (
	"encoding/binary"
	"errors"
)

const (
	maxPCM = 20 * 16000 * 2
	// Leave room for optional chunks from desktop audio encoders.
	MaxFile = maxPCM + (64 << 10)
)

var errWave = errors.New("record a 0.1 to 20 second, 16 kHz mono PCM16 WAV clip")

// Wave checks the format and returns a canonical WAV. Optional metadata
// chunks (artist, software, location, etc.) never go to a transcription API.
func Wave(b []byte) ([]byte, error) {
	le := binary.LittleEndian
	if len(b) < 44+3200 || len(b) > MaxFile || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" || le.Uint32(b[4:]) != uint32(len(b)-8) {
		return nil, errWave
	}
	var format, pcm []byte
	for pos := 12; pos < len(b); {
		if len(b)-pos < 8 {
			return nil, errWave
		}
		size := le.Uint32(b[pos+4:])
		if size > uint32(len(b)-pos-8) {
			return nil, errWave
		}
		chunk := b[pos+8 : pos+8+int(size)]
		switch string(b[pos : pos+4]) {
		case "fmt ":
			if format != nil || (size != 16 && size != 18) || (size == 18 && le.Uint16(chunk[16:]) != 0) || le.Uint16(chunk) != 1 ||
				le.Uint16(chunk[2:]) != 1 || le.Uint32(chunk[4:]) != 16000 || le.Uint32(chunk[8:]) != 32000 || le.Uint16(chunk[12:]) != 2 || le.Uint16(chunk[14:]) != 16 {
				return nil, errWave
			}
			format = chunk[:16]
		case "data":
			if pcm != nil || format == nil || size%2 != 0 || size < 3200 || size > maxPCM {
				return nil, errWave
			}
			pcm = chunk
		}
		pos += 8 + int(size) + int(size&1)
		if pos > len(b) {
			return nil, errWave
		}
	}
	if pcm == nil {
		return nil, errWave
	}
	if len(b) == 44+len(pcm) {
		return b, nil
	}
	clean := make([]byte, 44+len(pcm))
	copy(clean, "RIFF")
	le.PutUint32(clean[4:], uint32(len(clean)-8))
	copy(clean[8:], "WAVEfmt ")
	le.PutUint32(clean[16:], 16)
	copy(clean[20:], format)
	copy(clean[36:], "data")
	le.PutUint32(clean[40:], uint32(len(pcm)))
	copy(clean[44:], pcm)
	return clean, nil
}
