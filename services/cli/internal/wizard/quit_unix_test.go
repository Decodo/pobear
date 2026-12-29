//go:build unix

package wizard

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/core"
)

func TestQuittingStopsTheJob(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	pidFile := filepath.Join(dir, "pid")
	manifest := fmt.Sprintf("name: slow\ncommand: [sh, -c, 'echo $$ > %s.tmp; mv %[1]s.tmp %[1]s; exec cat >/dev/null']\n", pidFile)
	if err := os.WriteFile(filepath.Join(dir, "slow.yaml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	keys, send := io.Pipe()
	press := func(s string) {
		t.Helper()
		if _, err := send.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	var stderr bytes.Buffer
	w := &Wizard{Paths: core.Paths{Providers: t.TempDir(), Browsers: dir}}
	exited := make(chan int, 1)
	go func() { exited <- w.Run(t.Context(), nil, keys, io.Discard, &stderr) }()
	time.Sleep(200 * time.Millisecond)

	press("\r")
	press("http://127.0.0.1:1/")
	for range 4 {
		press("\t")
	}
	press("\x1b[C")
	press("\x1b[C")
	for range 5 {
		press("\x1b[A")
	}
	press("\r")

	var pid int
	for deadline := time.Now().Add(20 * time.Second); pid == 0; time.Sleep(20 * time.Millisecond) {
		if data, err := os.ReadFile(pidFile); err == nil { //nolint:gosec // the test's own file
			if pid, err = strconv.Atoi(strings.TrimSpace(string(data))); err != nil {
				t.Fatal(err)
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the browser adapter never started")
		}
	}

	press("\x03")

	select {
	case code := <-exited:
		if code != 0 {
			t.Errorf("exit code %d, want 0", code)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the wizard never quit")
	}
	if err := syscall.Kill(pid, 0); err == nil {
		t.Error("the browser adapter is still running")
	}
	if got := stderr.String(); got != command.StoppingMessage+"\n" {
		t.Errorf("stderr = %q, want the stopping message", got)
	}
}
