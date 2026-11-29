//go:build !linux && !windows

package capture

import (
	"context"
	"fmt"
)

func CaptureOnce() (string, string, error) {
	return "", "", fmt.Errorf("desktop capture is only implemented for Linux and Windows")
}

func StartWatcher(ctx context.Context, opts Options, onSave SaveFunc) error {
	<-ctx.Done()
	return nil
}
