package main

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "teleweb-test-*")
	if err != nil {
		panic(err)
	}
	oldBase := getBaseDir()
	setBaseDir(tmpDir)

	code := m.Run()

	persistLearnedDCWG.Wait()
	logMu.Lock()
	if logFile != nil {
		_ = logFile.Close()
		logFile = nil
	}
	logSuppressStderr.Store(false)
	logMu.Unlock()
	setBaseDir(oldBase)
	_ = os.RemoveAll(tmpDir)
	os.Exit(code)
}
