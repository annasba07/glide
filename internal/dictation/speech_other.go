//go:build !darwin && !windows

package dictation

import (
	"context"
	"errors"
)

func Recognize(ctx context.Context, _ []byte) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return "", errors.New("system speech requires Windows or macOS")
}
