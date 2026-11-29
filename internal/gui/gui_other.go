//go:build !linux && !windows

package gui

import "context"

func RunMainWindow(ctx context.Context, ctrl *AppController) {
	<-ctx.Done()
}

func ShowMainWindow() {}
