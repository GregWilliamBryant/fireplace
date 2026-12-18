package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// runAsFP makes the test binary behave as fp, so that a test can give it a
// terminal of its own.
const runAsFP = "FP_TEST_RUN_AS_FP"

func TestMain(m *testing.M) {
	if os.Getenv(runAsFP) != "" {
		if err := run(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// waitingClaude takes up a task and then says nothing more until it is ended.
const waitingClaude = `#!/bin/sh
case "$1" in
--help) echo '--permission-prompts <target>'; exit ;;
--version) echo '2.2.0 (Claude Code)'; exit ;;
esac
case "$*" in *--no-session-persistence*) exit ;; esac
read line
echo '{"type":"control_response","response":{"subtype":"success","request_id":"fp-initialize","response":{}}}'
read line
printf '**State:** In progress\n\n## Tasks\n\n- [P] T1 - a\n' > .local/specs/demo/spec.md
exec sleep 60
`

// sequence matches the control sequences that colour and place text.
var sequence = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// screen collects what is written to a terminal.
type screen struct {
	mu   sync.Mutex
	text strings.Builder
}

func (s *screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

func (s *screen) await(t *testing.T, want string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(sequence.ReplaceAllString(s.String(), ""), want); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %q in %q", want, s.String())
		}
	}
}

// openTerminal returns both ends of a new pseudo-terminal.
func openTerminal(t *testing.T) (controller, terminal *os.File) {
	t.Helper()
	controller, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		t.Skip("no pseudo-terminals here:", err)
	} else if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	fd := int(controller.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	terminal, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = terminal.Close() })
	return controller, terminal
}

func resize(t *testing.T, controller *os.File, rows, columns uint16) {
	t.Helper()
	size := &unix.Winsize{Row: rows, Col: columns}
	if err := unix.IoctlSetWinsize(int(controller.Fd()), unix.TIOCSWINSZ, size); err != nil {
		t.Fatal(err)
	}
}

func echoes(t *testing.T, terminal *os.File) bool {
	t.Helper()
	modes, err := unix.IoctlGetTermios(int(terminal.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	return modes.Lflag&unix.ECHO != 0
}

// startLoop runs fp -spec demo on a new terminal, with script as claude. ended
// receives how fp exited.
func startLoop(t *testing.T, script string) (fp *exec.Cmd, root string, controller, terminal *os.File, out *screen, ended chan error) {
	t.Helper()
	home, root := t.TempDir(), t.TempDir()
	claudePath := filepath.Join(home, "claude")
	cfg, err := json.Marshal(map[string]string{"path": claudePath})
	if err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		claudePath: script,
		filepath.Join(root, ".local", "tools", "fireplace", "config-local.json"): string(cfg),
		filepath.Join(root, ".local", "specs", "demo", "spec.md"):                "**State:** In progress\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	controller, terminal = openTerminal(t)
	resize(t, controller, 10, 100)
	out = &screen{}
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, err := controller.Read(buffer)
			out.mu.Lock()
			out.text.Write(buffer[:n])
			out.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()

	fp = exec.Command(os.Args[0], "-spec", "demo")
	fp.Dir = root
	fp.Env = append(os.Environ(), runAsFP+"=1", "TERM=xterm", "HOME="+home, "XDG_CONFIG_HOME="+home, "CLAUDE_CONFIG_DIR="+home)
	fp.Stdin, fp.Stdout, fp.Stderr = terminal, terminal, terminal
	fp.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := fp.Start(); err != nil {
		t.Fatal(err)
	}
	ended = make(chan error, 1)
	go func() { ended <- fp.Wait() }()
	t.Cleanup(func() { _ = fp.Process.Kill() })
	return fp, root, controller, terminal, out, ended
}

// recordingClaude takes up a task, then keeps everything else it is sent until
// it is ended.
const recordingClaude = `#!/bin/sh
case "$1" in
--help) echo '--permission-prompts <target>'; exit ;;
--version) echo '2.2.0 (Claude Code)'; exit ;;
esac
case "$*" in *--no-session-persistence*) exit ;; esac
read line
echo '{"type":"control_response","response":{"subtype":"success","request_id":"fp-initialize","response":{}}}'
read line
echo $$ > .local/pid
printf '**State:** In progress\n\n## Tasks\n\n- [P] T1 - a\n' > .local/specs/demo/spec.md
exec cat > .local/received
`

func TestKeysAreReadWhileALoopCanStillBeInterrupted(t *testing.T) {
	for name, interrupt := range map[string]func(*testing.T, *exec.Cmd, *os.File){
		"ctrl+c": func(t *testing.T, _ *exec.Cmd, controller *os.File) {
			if _, err := controller.WriteString("\x03"); err != nil {
				t.Fatal(err)
			}
		},
		"SIGTERM": func(t *testing.T, fp *exec.Cmd, _ *os.File) {
			if err := fp.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			fp, root, controller, terminal, out, ended := startLoop(t, recordingClaude)
			before, err := unix.IoctlGetTermios(int(terminal.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}
			out.await(t, "◆ demo · T1 · iteration 1/50")

			modes, err := unix.IoctlGetTermios(int(terminal.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}
			if modes.Lflag&(unix.ICANON|unix.ECHO) != 0 || modes.Lflag&unix.ISIG == 0 {
				t.Errorf("want keys unbuffered and unechoed, with signals: lflag %#x", modes.Lflag)
			}

			// Without a newline, these can leave the queue only by fp reading them
			// a key at a time.
			if _, err := controller.WriteString("\x1b[A\x1b[B\x04q"); err != nil {
				t.Fatal(err)
			}
			time.Sleep(200 * time.Millisecond)
			for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				waiting, err := unix.IoctlGetInt(int(terminal.Fd()), unix.TIOCINQ)
				if err != nil {
					t.Fatal(err)
				}
				if waiting == 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("%d typed bytes were not read", waiting)
				}
			}

			interrupt(t, fp, controller)
			select {
			case err = <-ended:
			case <-time.After(30 * time.Second):
				t.Fatalf("the run did not end: %q", out.String())
			}
			out.await(t, "interrupted after 1 iteration")
			if err == nil {
				t.Error("an interrupted run exited 0")
			}

			recorded, err := os.ReadFile(filepath.Join(root, ".local", "pid"))
			if err != nil {
				t.Fatal(err)
			}
			pid, err := strconv.Atoi(strings.TrimSpace(string(recorded)))
			if err != nil {
				t.Fatal(err)
			}
			if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
				t.Errorf("claude (%d) outlived fp: %v", pid, err)
			}
			received, err := os.ReadFile(filepath.Join(root, ".local", "received"))
			if err != nil || len(received) != 0 {
				t.Errorf("claude was sent %q (%v)", received, err)
			}
			after, err := unix.IoctlGetTermios(int(terminal.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}
			if *after != *before {
				t.Errorf("terminal left as %+v, was %+v", *after, *before)
			}
		})
	}
}

// workingClaude runs one tool, whose first line of output is seen only once its
// rollup is opened raw, and then waits to be ended.
const workingClaude = `#!/bin/sh
case "$1" in
--help) echo '--permission-prompts <target>'; exit ;;
--version) echo '2.2.0 (Claude Code)'; exit ;;
esac
case "$*" in *--no-session-persistence*) exit ;; esac
read line
echo '{"type":"control_response","response":{"subtype":"success","request_id":"fp-initialize","response":{}}}'
read line
printf '**State:** In progress\n\n## Tasks\n\n- [P] T1 - a\n' > .local/specs/demo/spec.md
echo '{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"make"}}]}}'
printf '%s\n' '{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"buried-line\nsecond\nthird\nfourth"}]}}'
exec sleep 60
`

func TestARollupIsOpenedDuringALoopOnATerminal(t *testing.T) {
	_, _, controller, _, out, ended := startLoop(t, workingClaude)
	out.await(t, "◆ demo · T1 · iteration 1/50")
	out.await(t, "fourth")
	if strings.Contains(out.String(), "buried-line") {
		t.Fatalf("the whole output was shown before it was asked for: %q", out.String())
	}
	press := func(key, want string) {
		t.Helper()
		if _, err := controller.WriteString(key); err != nil {
			t.Fatal(err)
		}
		out.await(t, want)
	}
	press("\x1b[A", "enter expand")
	press("\x04", "buried-line")

	if _, err := controller.WriteString("\x03"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err == nil {
			t.Error("an interrupted run exited 0")
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("Ctrl-C did not end the run with a rollup open: %q", out.String())
	}
	out.await(t, "interrupted after 1 iteration")
}

func TestPinnedHeaderOnATerminal(t *testing.T) {
	_, _, controller, terminal, out, ended := startLoop(t, waitingClaude)
	var err error

	out.await(t, "◆ demo · T1 · iteration 1/50 · attempt 1 · task ")

	// What the engineer types must not be drawn over the display.
	if echoes(t, terminal) {
		t.Error("the terminal echoes while the header is pinned")
	}
	if _, err := controller.WriteString("typed\r"); err != nil {
		t.Fatal(err)
	}
	resize(t, controller, 10, 20)
	out.await(t, "◆ demo · T1 · itera…")

	if _, err := controller.WriteString("\x03"); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-ended:
	case <-time.After(30 * time.Second):
		t.Fatalf("Ctrl-C did not end the run: %q", out.String())
	}
	// The output is printed once the display is gone.
	out.await(t, "interrupted after 1 iteration")
	_, after, left := strings.Cut(out.String(), "\x1b[?1049l")
	if err == nil || !left || !strings.Contains(after, "interrupted · T1") {
		t.Errorf("%v: after the display: %q", err, after)
	}
	if strings.Contains(out.String(), "typed") {
		t.Errorf("typed keys were echoed: %q", out.String())
	}
	if !echoes(t, terminal) {
		t.Error("echo was not restored")
	}
}
