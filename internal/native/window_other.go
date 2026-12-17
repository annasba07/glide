//go:build !windows && !darwin

package native

import (
	"context"
	"errors"

	"glide/internal/agent"
)

type platformState struct{}

func (*platformState) close() {}

var unsupported = errors.New("desktop control requires Windows or macOS")

func Windows(context.Context) ([]Window, error)                         { return nil, unsupported }
func (*Window) Capture(context.Context, int) (*agent.Frame, error)      { return nil, unsupported }
func (*Window) Apply(context.Context, *agent.Frame, agent.Action) error { return unsupported }
func inputReady() error                                                 { return unsupported }
func escapeDown() bool                                                  { return false }
