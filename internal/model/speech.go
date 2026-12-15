package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"

	"glide/internal/agent"
	"glide/internal/dictation"
)

// A canonical WAV is smaller and more portable across WebKit/WebView2 than
// relying on the same browser codec being installed on both platforms.
const MaxAudio = dictation.MaxFile

type Voice struct {
	Kind string `json:"kind"`
	Base string `json:"base"`
	Key  string `json:"key"`
}

func Transcribe(ctx context.Context, c Voice, wav []byte) (string, error) {
	wav, err := dictation.Wave(wav)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if c.Kind == "system" {
		text, err := dictation.Recognize(ctx, wav[44:])
		if err != nil {
			return "", err
		}
		return transcript(text)
	}
	model := "whisper-1"
	switch c.Kind {
	case "local":
		if c.Base == "" {
			c.Base = WhisperBase
		}
		c.Base, err = endpoint(c.Base, true)
		c.Key = ""
		if err != nil {
			return "", err
		}
	case "openai":
		c.Base = presets["openai"].base
		if c.Key == "" {
			c.Key = os.Getenv("OPENAI_API_KEY")
		}
		if c.Key == "" {
			return "", errors.New("OpenAI transcription requires an OpenAI API key")
		}
		if len(c.Key) > 4096 || strings.ContainsAny(c.Key, "\r\n") {
			return "", errors.New("invalid transcription API key")
		}
		model = "gpt-4o-mini-transcribe"
	default:
		return "", errors.New("choose system speech, local Whisper or OpenAI transcription")
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	file, err := w.CreateFormFile("file", "request.wav")
	if err != nil {
		return "", err
	}
	if _, err = file.Write(wav); err != nil {
		return "", err
	}
	if err = w.WriteField("model", model); err != nil {
		return "", err
	}
	if err = w.WriteField("response_format", "json"); err != nil {
		return "", err
	}
	if err = w.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.Base+"/audio/transcriptions", &buf)
	if err != nil {
		return "", errors.New("invalid transcription endpoint")
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	resp, err := send(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var result struct{ Text string }
	if err = json.NewDecoder(io.LimitReader(resp.Body, 32<<10)).Decode(&result); err != nil {
		return "", errors.New("unexpected transcription response")
	}
	return transcript(result.Text)
}

func transcript(text string) (string, error) {
	s := strings.Join(strings.Fields(text), " ")
	if !agent.CleanText(s, agent.MaxTask) {
		return "", errors.New("no usable speech detected. Try a shorter, clearer recording")
	}
	return s, nil
}
