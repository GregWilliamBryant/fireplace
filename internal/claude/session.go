package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/event"
)

const (
	maxLine       = 16 << 20
	shutdownGrace = 3 * time.Second
)

type Session struct {
	mu      sync.Mutex // serialises writes to stdin
	stdin   io.WriteCloser
	events  chan event.Event
	done    chan struct{}
	cancel  context.CancelFunc
	gate    *gate // nil unless fp governs permissions
	cleanup func()
}

// Start starts a session under Claude's own permissions.
func Start(ctx context.Context, cfg config.Config, appended string) (*Session, error) {
	return start(ctx, cfg.Path, "", arguments(cfg, appended), nil)
}

func start(ctx context.Context, path, dir string, args []string, g *gate) (*Session, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	if g != nil {
		cmd.Env = append(os.Environ(), governedEnv+"=1")
	}
	// Ask first, so that claude can stop the commands it is running; WaitDelay
	// then kills it if it has not exited. Windows cannot ask, so kills at once.
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = shutdownGrace
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("start claude: %w", err)
	}
	// WaitDelay takes effect only in Wait, which is not reached while the output
	// is being read, and whatever claude left running can hold that open.
	context.AfterFunc(ctx, func() {
		time.AfterFunc(shutdownGrace, func() { _ = stdout.Close() })
	})
	s := &Session{stdin: stdin, events: make(chan event.Event, 64), done: make(chan struct{}), cancel: cancel, gate: g}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLine)
	if g != nil {
		timeout := time.AfterFunc(handshakeTimeout, cancel)
		err := register(stdin, scanner)
		if !timeout.Stop() && err == nil {
			err = errors.New("claude did not accept the permission hook in time")
		}
		if err != nil {
			cancel()
			_ = cmd.Wait()
			return nil, fmt.Errorf("refusing to start: %w", exitError(err, stderr.String()))
		}
	}
	go s.pump(ctx, cmd, scanner, &stderr)
	return s, nil
}

func (s *Session) Events() <-chan event.Event { return s.events }

func (s *Session) Send(prompt string) error {
	var turn wireUserTurn
	turn.Type = "user"
	turn.Message.Role = "user"
	turn.Message.Content = prompt
	line, err := json.Marshal(turn)
	if err != nil {
		return err
	}
	return s.write(line)
}

func (s *Session) write(line []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.stdin.Write(append(line, '\n'))
	return err
}

func (s *Session) Close() error {
	_ = s.stdin.Close()
	select {
	case <-s.done:
	case <-time.After(shutdownGrace):
		s.cancel()
		<-s.done
	}
	s.cancel()
	if s.cleanup != nil {
		s.cleanup()
	}
	return nil
}

func (s *Session) pump(ctx context.Context, cmd *exec.Cmd, scanner *bufio.Scanner, stderr *bytes.Buffer) {
	defer close(s.done)
	defer close(s.events)
	d := newDecoder()
	for scanner.Scan() {
		events := d.decode(scanner.Bytes())
		if s.gate != nil {
			for _, e := range events {
				if started, ok := e.(event.SessionStarted); ok {
					s.gate.session = started.ID
				}
			}
			if reply, denied, ok := s.gate.answer(scanner.Bytes()); ok {
				// A lost reply blocks the call, so a write error needs no handling.
				if reply != nil {
					_ = s.write(reply)
				}
				if denied != nil {
					d.refused(denied.ID)
					events = append(events, *denied)
				}
				if s.gate.warning != "" {
					events = append(events, event.Warning{Message: s.gate.warning})
					s.gate.warning = ""
				}
			}
		}
		// A cancelled session drops its events but is still read to the end, so
		// that it is over only when claude has exited.
		for _, e := range events {
			s.emit(ctx, e)
		}
	}
	if err := cmd.Wait(); err != nil && ctx.Err() == nil {
		s.emit(ctx, event.Failed{Err: exitError(err, stderr.String())})
	}
}

func (s *Session) emit(ctx context.Context, e event.Event) {
	select {
	case s.events <- e:
	case <-ctx.Done():
	}
}

func exitError(err error, stderr string) error {
	if msg := strings.TrimSpace(stderr); msg != "" {
		return errors.New(msg)
	}
	return err
}

func Replay(r io.Reader) ([]event.Event, error) {
	d := newDecoder()
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLine)
	var events []event.Event
	for scanner.Scan() {
		events = append(events, d.decode(scanner.Bytes())...)
	}
	return events, scanner.Err()
}
