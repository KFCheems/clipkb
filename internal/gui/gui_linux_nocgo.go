//go:build linux && !cgo

package gui

import (
	"context"
	"log"
)

func RunMainWindow(ctx context.Context, ctrl *AppController) {
	log.Printf("[gui/linux] 当前二进制为无 CGO 构建，以无头模式运行（编译时开启 CGO_ENABLED=1 即可启用原生 GTK3 窗口）")
	<-ctx.Done()
}

func ShowMainWindow() {}
