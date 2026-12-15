package model

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"glide/internal/agent"
)

type chunk struct {
	Type       string
	Error      json.RawMessage
	Done       bool
	DoneReason string `json:"done_reason"`
	Message    json.RawMessage
	Delta      struct {
		Text string
		Stop string `json:"stop_reason"`
	}
	Choices []struct {
		Delta   struct{ Content string }
		Message struct{ Content string }
		Finish  string `json:"finish_reason"`
	}
}

var errStream = errors.New("invalid or incomplete model stream. Try a vision model that supports the selected protocol")

// readCommand accepts a complete newline-delimited action as soon as it
// arrives, or one final line on an explicit stop. Transport EOF alone is
// never sufficient to authorise a truncated command.
func readCommand(src io.Reader, kind string) (agent.Action, error) {
	scan := bufio.NewScanner(io.LimitReader(src, 2<<20))
	scan.Buffer(make([]byte, 4096), 128<<10)
	var line strings.Builder
	for scan.Scan() {
		b := bytes.TrimSpace(scan.Bytes())
		if len(b) == 0 || b[0] == ':' || bytes.HasPrefix(b, []byte("event:")) || bytes.HasPrefix(b, []byte("id:")) {
			continue
		}
		b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("data:")))
		if bytes.Equal(b, []byte("[DONE]")) && kind != "ollama" && kind != "anthropic" {
			return agent.Parse(line.String())
		}
		var ch chunk
		if json.Unmarshal(b, &ch) != nil || (len(ch.Error) > 0 && string(ch.Error) != "null") || ch.Type == "error" {
			return agent.Action{}, errStream
		}
		var part string
		var done bool
		switch kind {
		case "ollama":
			var msg struct{ Content string }
			if len(ch.Message) > 0 && json.Unmarshal(ch.Message, &msg) != nil {
				return agent.Action{}, errStream
			}
			part = msg.Content
			done = ch.Done
			if done && ch.DoneReason != "" && ch.DoneReason != "stop" {
				return agent.Action{}, errStream
			}
		case "anthropic":
			if ch.Type == "content_block_delta" {
				part = ch.Delta.Text
			}
			if ch.Delta.Stop != "" && ch.Delta.Stop != "end_turn" && ch.Delta.Stop != "stop_sequence" {
				return agent.Action{}, errStream
			}
			done = ch.Type == "message_stop"
		default:
			if len(ch.Choices) == 0 {
				continue
			}
			c := ch.Choices[0]
			part = c.Delta.Content
			if part == "" {
				part = c.Message.Content
			}
			if c.Finish != "" && c.Finish != "stop" {
				return agent.Action{}, errStream
			}
			done = c.Finish == "stop"
		}
		if line.Len() == 0 {
			part = strings.TrimLeft(part, "\r\n ")
		}
		head, _, newline := strings.Cut(part, "\n")
		if len(head)+line.Len() > agent.MaxLine {
			return agent.Action{}, agent.ErrInvalid
		}
		line.WriteString(head)
		if newline || done {
			return agent.Parse(strings.TrimSuffix(line.String(), "\r"))
		}
	}
	return agent.Action{}, errStream
}
