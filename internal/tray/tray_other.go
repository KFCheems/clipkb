//go:build !windows

package tray

import "context"

// Start is a no-op on non-Windows platforms.
func Start(ctx context.Context, cb Callbacks) {
	<-ctx.Done()
}
