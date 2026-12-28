package platform

import (
	"bufio"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestStartEndsWithParent runs this test again as a second process, kills it, and checks that the
// program it had started is gone too.
func TestStartEndsWithParent(t *testing.T) {
	if os.Getenv("RESTIBACK_TEST_PARENT") != "" {
		child := exec.Command("ping", "-n", "60", "127.0.0.1")
		if err := Start(child); err != nil {
			t.Fatal(err)
		}
		os.Stdout.WriteString("child " + strconv.Itoa(child.Process.Pid) + "\n")
		child.Wait()
		return
	}
	parent := exec.Command(os.Args[0], "-test.run", "TestStartEndsWithParent")
	parent.Env = append(os.Environ(), "RESTIBACK_TEST_PARENT=1")
	out, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	pid, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "child ")))
	if err != nil || !ProcessRunning(pid, "ping.exe") {
		t.Fatalf("the child did not start: %q", line)
	}
	parent.Process.Kill()
	parent.Wait()
	for start := time.Now(); ProcessRunning(pid, "ping.exe"); time.Sleep(50 * time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatal("the child outlived its parent")
		}
	}
}
