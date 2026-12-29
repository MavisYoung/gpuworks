//go:build !linux

package lxcfs

// Show does nothing: lxcfs is a Linux program.
func Show(int, func() error) error { return nil }
