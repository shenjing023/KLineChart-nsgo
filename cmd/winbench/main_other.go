//go:build !windows

// Command winbench is the non-Windows build placeholder.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "cmd/winbench is a Windows 11 native end-to-end benchmark and must be run on Windows.")
	os.Exit(1)
}
