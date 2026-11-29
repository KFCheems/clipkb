//go:build !linux && !windows

package notify

func Send(title, body string) {}
