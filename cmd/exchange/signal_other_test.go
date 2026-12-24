//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

func newGroup(*exec.Cmd) {}

func interrupt(process *os.Process) error { return process.Signal(syscall.SIGTERM) }
