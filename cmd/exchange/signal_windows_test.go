package main

import (
	"os"
	"os/exec"
	"syscall"
)

// Windows tidak bisa mengirim sinyal ke proses lain selain CTRL_BREAK ke sebuah
// grup proses; Go menerimanya sebagai os.Interrupt.
func newGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

func interrupt(process *os.Process) error {
	proc, err := syscall.MustLoadDLL("kernel32.dll").FindProc("GenerateConsoleCtrlEvent")
	if err != nil {
		return err
	}
	if ok, _, err := proc.Call(syscall.CTRL_BREAK_EVENT, uintptr(process.Pid)); ok == 0 {
		return err
	}
	return nil
}
