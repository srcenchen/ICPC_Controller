package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDatabaseLockRejectsSecondHandleUntilRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "icpc.db.lock")
	first, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := os.OpenFile(path, os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	if err := lockDatabase(first); err != nil {
		t.Fatalf("acquire first lock: %v", err)
	}
	if err := lockDatabase(second); err == nil {
		unlockDatabase(second)
		t.Fatal("second handle acquired the held database lock")
	}
	unlockDatabase(first)
	if err := lockDatabase(second); err != nil {
		t.Fatalf("reacquire released lock: %v", err)
	}
	unlockDatabase(second)
}
