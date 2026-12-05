package main

import "syscall"

func reuseSocket(_, _ string, conn syscall.RawConn) error {
	var socketErr error
	if err := conn.Control(func(fd uintptr) {
		socketErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
	}); err != nil {
		return err
	}
	return socketErr
}
