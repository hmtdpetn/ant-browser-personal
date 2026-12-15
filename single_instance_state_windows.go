//go:build windows

package main

import "path/filepath"

// Use the same writable location as other controller-only temporary files.
// Two independent portable copies must not activate each other's windows.
func singleInstanceStateRoot(appRoot string) string {
	return filepath.Join(appRoot, "temp", "controller")
}
