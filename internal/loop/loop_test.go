package loop_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/claude"
	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

const fakeClaude = "FP_TEST_FAKE_CLAUDE"

// TestMain lets this test binary stand in for claude.
func TestMain(m *testing.M) {
	if os.Getenv(lingerTest) != "" {
		time.Sleep(lingerFor)
		return
	}
	if script := os.Getenv(fakeClaude); script != "" {
		fake(strings.Split(script, ","), os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

// fake accepts the permission hook, then ends the iteration it is asked for in
// the way the script says. It records each request and the schema it was given.
func fake(script, args []string) {
	switch {
	case slices.Equal(args, []string{"--help"}):
		fmt.Println("--permission-prompts <target>")
		return
	case slices.Equal(args, []string{"--version"}):
		fmt.Println("2.2.0 (Claude Code)")
		return
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<20)
	read := func() string {
		if !in.Scan() {
			os.Exit(0)
		}
		return in.Text()
	}
	read() // initialize
	fmt.Println(`{"type":"control_response","response":{"subtype":"success","request_id":"fp-initialize","response":{}}}`)
	var turn struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	var request loop.Request
	if json.Unmarshal([]byte(read()), &turn) != nil || json.Unmarshal([]byte(turn.Message.Content), &request) != nil {
		os.Exit(3)
	}
	record("requests", turn.Message.Content)
	record("schemas", args[slices.Index(args, "--json-schema")+1])
	record("pids", strconv.Itoa(os.Getpid()))
	spec := filepath.FromSlash(request.Spec)

	report := func(body string) {
		out, _ := json.Marshal(map[string]any{"type": "result", "subtype": "success", "result": "", "structured_output": json.RawMessage(body)})
		fmt.Println(string(out))
	}
	progress := `{"schema_version":1,"outcome":"progress","task":"T1","markers":[{"task":"T1","marker":"[P]"}],"summary":"worked"}`
	switch step := script[min(request.Iteration, len(script))-1]; step {
	case "progress":
		report(progress)
	case "complete":
		_ = os.WriteFile(spec, []byte("# Spec\n\n**State:** Complete\n"), 0o600)
		report(`{"schema_version":1,"outcome":"complete","markers":[],"summary":"finished"}`)
	case "claims-complete":
		report(`{"schema_version":1,"outcome":"complete","markers":[],"summary":"finished"}`)
	case "blocked":
		report(`{"schema_version":1,"outcome":"needs-direction","markers":[],"summary":"stuck","reason":"which database?"}`)
	case "malformed":
		report(`{"outcome":"progress"}`)
	case "silent-output":
		fmt.Println(`{"type":"result","subtype":"success","result":"just prose"}`)
	case "future":
		report(`{"schema_version":2}`)
	case "crash":
		fmt.Fprintln(os.Stderr, "boom: credit balance too low")
		os.Exit(1)
	case "no-result":
		os.Exit(0)
	case "error-result":
		fmt.Println(`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"API Error: overloaded"}`)
	case "crash-after-result":
		report(progress)
		fmt.Fprintln(os.Stderr, "boom after result")
		os.Exit(1)
	case "denied":
		cwd, _ := os.Getwd()
		fmt.Printf(`{"type":"control_request","request_id":"r","request":{"subtype":"hook_callback","input":{"tool_name":"Bash","tool_input":{"command":"sudo true"},"tool_use_id":"t","cwd":%q}}}`+"\n", cwd)
		read()
		report(progress)
	case "slow-exit":
		asked := make(chan os.Signal, 1)
		signal.Notify(asked, syscall.SIGTERM)
		fmt.Println(`{"type":"system","subtype":"status","status":"hanging"}`)
		select {
		case <-asked:
			// Claude still has things to say while it stops its commands.
			for range 500 {
				fmt.Println(`{"type":"system","subtype":"status","status":"stopping"}`)
			}
			time.Sleep(500 * time.Millisecond)
			record("stopped", "done")
			os.Exit(143)
		case <-time.After(time.Minute):
		}
	case "leaves-child":
		asked := make(chan os.Signal, 1)
		signal.Notify(asked, syscall.SIGTERM)
		linger()
		fmt.Println(`{"type":"system","subtype":"status","status":"hanging"}`)
		select {
		case <-asked:
			os.Exit(143)
		case <-time.After(time.Minute):
		}
	case "hang":
		asked := make(chan os.Signal, 1)
		signal.Notify(asked, syscall.SIGTERM)
		fmt.Println(`{"type":"system","subtype":"status","status":"hanging"}`)
		select {
		case <-asked:
			record("terminated", "asked")
			os.Exit(143)
		case <-time.After(time.Minute):
		}
	}
	// Claude exits when its input closes.
	for in.Scan() {
	}
}

func record(name, line string) {
	f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(4)
	}
	_, _ = fmt.Fprintln(f, line)
	_ = f.Close()
}

type run struct {
	root    string
	engine  loop.Engine
	ended   []loop.Record
	denials []event.Denied
	observe func(event.Event)
}

// prepare makes a repository with one spec and an engine that drives the fake
// claude through the real adapter.
func prepare(t *testing.T, script string, limit int) *run {
	t.Helper()
	t.Setenv(fakeClaude, script)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	r := &run{root: t.TempDir()}
	path := filepath.Join(r.root, ".local", "specs", "demo", "spec.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Spec\n\n**State:** In progress\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec, err := loop.Find(r.root, "demo")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default(os.Args[0])
	cfg.Schema = loop.Schema()
	r.engine = loop.Engine{
		Spec: spec, Limit: limit,
		Agent: loop.AgentFunc(func(ctx context.Context, turn string) (json.RawMessage, error) {
			return claude.Iterate(ctx, cfg, "loop", r.root, turn, func(e event.Event) {
				if d, ok := e.(event.Denied); ok {
					r.denials = append(r.denials, d)
				}
				if r.observe != nil {
					r.observe(e)
				}
			}, nil)
		}),
		Ended: func(record loop.Record, _ loop.Status) { r.ended = append(r.ended, record) },
	}
	return r
}

func (r *run) lines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func (r *run) outcomes() []loop.Outcome {
	var out []loop.Outcome
	for _, record := range r.ended {
		out = append(out, record.Outcome)
	}
	return out
}

func TestEndings(t *testing.T) {
	type outcomes = []loop.Outcome
	tests := []struct {
		script   string
		limit    int
		ending   loop.Ending
		outcomes outcomes
		detail   string
	}{
		{"progress,complete", 5, loop.EndComplete, outcomes{loop.Progress, loop.Complete}, ""},
		{"progress", 3, loop.EndLimit, outcomes{loop.Progress, loop.Progress, loop.Progress}, ""},
		// spec.md decides, not the report.
		{"claims-complete", 2, loop.EndLimit, outcomes{loop.Complete, loop.Complete}, ""},
		{"progress,crash", 5, loop.EndFailed, outcomes{loop.Progress, loop.Failed}, "boom: credit balance too low"},
		{"no-result", 5, loop.EndFailed, outcomes{loop.Failed}, "without a result"},
		{"error-result", 5, loop.EndFailed, outcomes{loop.Failed}, "API Error: overloaded"},
		{"crash-after-result", 5, loop.EndFailed, outcomes{loop.Failed}, "boom after result"},
		{"blocked", 5, loop.EndDirection, outcomes{loop.NeedsDirection}, "which database?"},
		{"malformed,silent-output,complete", 5, loop.EndComplete, outcomes{loop.Unknown, loop.Unknown, loop.Complete}, ""},
		{"malformed", 2, loop.EndLimit, outcomes{loop.Unknown, loop.Unknown}, ""},
		{"future", 5, loop.EndVersion, outcomes{loop.Unknown}, "version 2; this fp supports version 1"},
	}
	for _, tt := range tests {
		t.Run(tt.script, func(t *testing.T) {
			r := prepare(t, tt.script, tt.limit)
			result, err := r.engine.Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if result.Ending != tt.ending || result.Iterations != len(tt.outcomes) || !strings.Contains(result.Detail, tt.detail) {
				t.Errorf("result %+v", result)
			}
			if !slices.Equal(r.outcomes(), tt.outcomes) {
				t.Errorf("outcomes %v, want %v: %+v", r.outcomes(), tt.outcomes, r.ended)
			}
			if logged := r.lines(t, loop.LogPath(r.root)); len(logged) != len(tt.outcomes) {
				t.Errorf("log has %d lines: %v", len(logged), logged)
			}
			// Each iteration is a process of its own.
			pids := r.lines(t, filepath.Join(r.root, "pids"))
			slices.Sort(pids)
			if len(slices.Compact(pids)) != len(tt.outcomes) {
				t.Errorf("sessions %v", pids)
			}
		})
	}
}

func TestRequestsCarryTheIterationAndThePreviousOutcome(t *testing.T) {
	r := prepare(t, "progress,malformed,complete", 7)
	if _, err := r.engine.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	requests := r.lines(t, filepath.Join(r.root, "requests"))
	want := []string{
		`{"schema_version":1,"spec":".local/specs/demo/spec.md","iteration":1,"limit":7}`,
		`{"schema_version":1,"spec":".local/specs/demo/spec.md","iteration":2,"limit":7,"previous":{"outcome":"progress","task":"T1","summary":"worked"}}`,
		`{"schema_version":1,"spec":".local/specs/demo/spec.md","iteration":3,"limit":7,"previous":{"outcome":"unknown","error":"report.schema_version is missing"}}`,
	}
	if !slices.Equal(requests, want) {
		t.Errorf("requests:\n%s", strings.Join(requests, "\n"))
	}
	for _, schema := range r.lines(t, filepath.Join(r.root, "schemas")) {
		if schema != string(loop.Schema()) {
			t.Errorf("schema %s", schema)
		}
	}
	first := r.ended[0]
	if first.State != "In progress" || first.Task != "T1" || len(first.Markers) != 1 || r.ended[2].State != "Complete" {
		t.Errorf("records %+v", r.ended)
	}
}

func TestCompleteSpecStartsNoSession(t *testing.T) {
	r := prepare(t, "complete", 5)
	if _, err := r.engine.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	result, err := r.engine.Run(context.Background())
	if err != nil || result.Ending != loop.EndComplete || result.Iterations != 0 {
		t.Errorf("result %+v, %v", result, err)
	}
}

func TestDeniedCallsAreReported(t *testing.T) {
	r := prepare(t, "denied", 1)
	if _, err := r.engine.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(r.denials) != 1 || r.denials[0].Target != "sudo true" {
		t.Errorf("denials %+v", r.denials)
	}
}

func TestInterruptEndsTheSessionAndStartsNoOther(t *testing.T) {
	r := prepare(t, "hang", 5)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.observe = func(e event.Event) {
		if s, ok := e.(event.StatusChanged); ok && s.State == "hanging" {
			cancel()
		}
	}
	started := time.Now()
	result, err := r.engine.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(started); took > 30*time.Second {
		t.Errorf("the session was not ended: %s", took)
	}
	if result.Ending != loop.EndInterrupted || result.Iterations != 1 || !slices.Equal(r.outcomes(), []loop.Outcome{loop.Interrupted}) {
		t.Errorf("result %+v, records %+v", result, r.ended)
	}
	if logged := r.lines(t, loop.LogPath(r.root)); !strings.Contains(logged[0], `"outcome":"interrupted"`) {
		t.Errorf("log %v", logged)
	}
	// Claude is asked to stop, not killed, so it can stop what it is running.
	if runtime.GOOS != "windows" {
		r.lines(t, filepath.Join(r.root, "terminated"))
	}
}

func TestInterruptWaitsForClaudeToExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("claude is killed at once")
	}
	r := prepare(t, "slow-exit", 5)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.observe = func(e event.Event) {
		if s, ok := e.(event.StatusChanged); ok && s.State == "hanging" {
			cancel()
		}
	}
	if _, err := r.engine.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.root, "stopped")); err != nil {
		t.Errorf("the run ended while claude was still stopping: %v", err)
	}
}

func TestOnlyOneLoopRunsASpec(t *testing.T) {
	r := prepare(t, "hang", 5)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var second error
	r.observe = func(e event.Event) {
		if s, ok := e.(event.StatusChanged); ok && s.State == "hanging" {
			_, second = r.engine.Run(context.Background())
			cancel()
		}
	}
	if _, err := r.engine.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if second == nil || !strings.Contains(second.Error(), "already running for demo") {
		t.Errorf("second run: %v", second)
	}
	if sessions := r.lines(t, filepath.Join(r.root, "pids")); len(sessions) != 1 {
		t.Errorf("sessions %v", sessions)
	}
	// The lock goes with the run.
	r.observe = nil
	t.Setenv(fakeClaude, "complete")
	if result, err := r.engine.Run(context.Background()); err != nil || result.Ending != loop.EndComplete {
		t.Errorf("after the first run: %+v, %v", result, err)
	}
}

func TestIterateRefusesArgumentsThatBreakTheLoop(t *testing.T) {
	for _, arg := range []string{"--continue", "--resume=abc", "--json-schema"} {
		cfg := config.Default(os.Args[0])
		cfg.Args = []string{arg}
		_, err := claude.Iterate(context.Background(), cfg, "", t.TempDir(), "{}", func(event.Event) {}, nil)
		if err == nil || !strings.Contains(err.Error(), "refusing to start") {
			t.Errorf("%s: %v", arg, err)
		}
	}
}

func TestFindKeepsTheNameInsideTheSpecsFolder(t *testing.T) {
	root := prepare(t, "complete", 1).root
	for _, name := range []string{"", ".", "..", "../demo", "a/b", `a\b`, "/etc", "c:x", "demo/../demo"} {
		if _, err := loop.Find(root, name); err == nil || !strings.Contains(err.Error(), "invalid spec name") {
			t.Errorf("%q: %v", name, err)
		}
	}
	if _, err := loop.Find(root, "absent"); err == nil || !strings.Contains(err.Error(), ".local/specs/absent/spec.md does not exist") {
		t.Errorf("absent: %v", err)
	}
}

func TestRaiseRunsAfterEachRecordedIteration(t *testing.T) {
	r := prepare(t, "progress,complete", 5)
	calls := 0
	r.engine.Raise = func(context.Context) {
		calls++
	}
	if _, err := r.engine.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("raise ran %d times, want 2", calls)
	}
}

func TestRequestsCarryTheBranchSizeAndRecordOverruns(t *testing.T) {
	r := prepare(t, "progress,complete", 5)
	sizes := []int{150, 260}
	n := 0
	r.engine.Branch = func(context.Context) *loop.Branch {
		// Measured before and after each iteration.
		size := sizes[min(n/2, 1)]
		n++
		return &loop.Branch{Base: "main", Size: size, Target: 100, Max: 200, Limit: 220}
	}
	if _, err := r.engine.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	requests := r.lines(t, filepath.Join(r.root, "requests"))
	if !strings.Contains(requests[0], `"branch":{"base":"main","size":150,"target":100,"max":200,"limit":220,"instruction":"The branch is at or over the target size`) ||
		!strings.Contains(requests[0], "fp -prs -queue") {
		t.Errorf("request %s", requests[0])
	}
	if r.ended[0].Size != 150 || r.ended[0].Overrun || r.ended[1].Size != 260 || !r.ended[1].Overrun {
		t.Errorf("records %+v %+v", r.ended[0], r.ended[1])
	}
}
