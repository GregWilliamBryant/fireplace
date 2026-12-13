package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"fireplace/internal/config"
	"fireplace/internal/event"
)

const (
	maxLine       = 16 << 20
	shutdownGrace = 3 * time.Second
)

type Session struct {
	stdin  io.WriteCloser
	events chan event.Event
	done   chan struct{}
	cancel context.CancelFunc
}

func Start(ctx context.Context, cfg config.Config, appended string) (*Session, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, cfg.Path, arguments(cfg, appended)...)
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
	s := &Session{stdin: stdin, events: make(chan event.Event, 64), done: make(chan struct{}), cancel: cancel}
	go s.pump(ctx, cmd, stdout, &stderr)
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
	_, err = s.stdin.Write(append(line, '\n'))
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
	return nil
}

func (s *Session) pump(ctx context.Context, cmd *exec.Cmd, stdout io.Reader, stderr *bytes.Buffer) {
	defer close(s.done)
	defer close(s.events)
	d := newDecoder()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLine)
	for scanner.Scan() {
		for _, e := range d.decode(scanner.Bytes()) {
			if !s.emit(ctx, e) {
				return
			}
		}
	}
	if err := cmd.Wait(); err != nil && ctx.Err() == nil {
		s.emit(ctx, event.Failed{Err: exitError(err, stderr.String())})
	}
}

func (s *Session) emit(ctx context.Context, e event.Event) bool {
	select {
	case s.events <- e:
		return true
	case <-ctx.Done():
		return false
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
