package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/policy"
	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

const fakeClaude = "FP_TEST_FAKE_CLAUDE"

// TestMain lets this test binary stand in for claude.
func TestMain(m *testing.M) {
	if behaviour := os.Getenv(fakeClaude); behaviour != "" {
		fake(behaviour, os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

// fake speaks just enough of the protocol: it accepts the hook, asks about some
// calls and reports what it was told in the result.
func fake(behaviour string, args []string) {
	switch {
	case slices.Equal(args, []string{"--help"}):
		if behaviour != "no-host" {
			fmt.Println("--permission-prompts <target>")
		}
		return
	case slices.Equal(args, []string{"--version"}):
		if behaviour == "old" {
			fmt.Println("2.1.100 (Claude Code)")
			return
		}
		fmt.Println("2.2.0 (Claude Code)")
		return
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, maxLine)
	read := func() string {
		if !in.Scan() {
			os.Exit(0)
		}
		return in.Text()
	}
	cwd, _ := os.Getwd()
	read() // initialize
	if behaviour == "rejects" {
		fmt.Println(`{"type":"control_response","response":{"subtype":"error","request_id":"fp-initialize","error":"no hooks here"}}`)
		return
	}
	fmt.Println(`{"type":"control_response","response":{"subtype":"success","request_id":"fp-initialize","response":{}}}`)
	read() // the user turn
	if path, ok := strings.CutPrefix(behaviour, "replay:"); ok {
		session, _ := os.ReadFile(path)
		_, _ = os.Stdout.Write(session)
		os.Exit(1)
	}
	if event, ok := strings.CutPrefix(behaviour, "carries-on:"); ok {
		// It reports the event and would keep working until it is ended.
		fmt.Printf(`{"type":"rate_limit_event","rate_limit_info":%s}`+"\n", event)
		time.Sleep(2 * time.Second)
		fmt.Println(`{"type":"result","subtype":"success","result":"","structured_output":"finished"}`)
		return
	}
	if event, ok := strings.CutPrefix(behaviour, "finishes-then:"); ok {
		fmt.Println(`{"type":"result","subtype":"success","result":"","structured_output":"finished"}`)
		fmt.Printf(`{"type":"rate_limit_event","rate_limit_info":%s}`+"\n", event)
		return
	}
	settings, _ := os.ReadFile(args[slices.Index(args, "--settings")+1])
	replies := []string{string(settings), strings.Join(args, " ")}
	for _, request := range []string{
		`{"subtype":"hook_callback","callback_id":"fp-gate","input":{"tool_name":"Bash","tool_input":{"command":"touch ok"},"tool_use_id":"t1","cwd":%q}}`,
		`{"subtype":"can_use_tool","tool_name":"Write","input":{"file_path":"/etc/fp-test"},"tool_use_id":"t2"}`,
		`{"subtype":"hook_callback","callback_id":"fp-gate","input":{"tool_name":"Agent","tool_input":{},"tool_use_id":"t3","agent_id":"a1","cwd":%q}}`,
		`{"subtype":"hook_callback","callback_id":"fp-gate","input":"garbled"}`,
		`{"subtype":"something_new"}`,
	} {
		if strings.Contains(request, "%q") {
			request = fmt.Sprintf(request, cwd)
		}
		fmt.Printf(`{"type":"control_request","request_id":"r","request":%s}`+"\n", request)
		replies = append(replies, read())
	}
	result, _ := json.Marshal(replies)
	fmt.Printf(`{"type":"result","subtype":"success","result":"","structured_output":%s}`+"\n", result)
}

func governed(t *testing.T, behaviour string, cfg config.Config) (*Session, string, error) {
	t.Helper()
	t.Setenv(fakeClaude, behaviour)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	root := t.TempDir()
	cfg.Path = os.Args[0]
	s, err := StartGoverned(context.Background(), cfg, "BASE", root, nil)
	return s, root, err
}

func TestGovernedSessionAnswersByPolicy(t *testing.T) {
	s, root, err := governed(t, "ok", config.Default(""))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if err := s.Send("go"); err != nil {
		t.Fatal(err)
	}
	var denied []event.Denied
	var replies []string
	timeout := time.After(20 * time.Second)
	for replies == nil {
		select {
		case e, open := <-s.Events():
			if !open {
				t.Fatal("session ended without a result")
			}
			switch e := e.(type) {
			case event.Denied:
				denied = append(denied, e)
			case event.Completed:
				if err := json.Unmarshal(e.Structured, &replies); err != nil {
					t.Fatal(err)
				}
			case event.Failed:
				t.Fatal(e.Err)
			}
		case <-timeout:
			t.Fatal("timed out")
		}
	}

	settings, args := replies[0], replies[1]
	for _, want := range []string{`"ask":["Bash"`, `"CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH":"1"`} {
		if !strings.Contains(settings, want) {
			t.Errorf("settings lack %s: %s", want, settings)
		}
	}
	for _, want := range []string{"--permission-prompts host", "--permission-prompt-tool stdio", "--permission-mode manual", "--setting-sources project"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q: %s", want, args)
		}
	}
	for _, never := range []string{"bypassPermissions", "dangerously", "--model"} {
		if strings.Contains(args, never) {
			t.Errorf("args contain %q: %s", never, args)
		}
	}
	for i, want := range []string{
		`"permissionDecision":"allow"`, `"behavior":"deny","message":"fp: `,
		`"permissionDecision":"deny"`, `"permissionDecision":"deny"`, `"subtype":"error"`,
	} {
		if !strings.Contains(replies[i+2], want) {
			t.Errorf("reply %d lacks %s: %s", i, want, replies[i+2])
		}
	}
	if len(denied) != 3 || denied[0].Tool != "Write" || denied[0].Target != "/etc/fp-test" || denied[0].Reason == "" {
		t.Errorf("danger events: %+v", denied)
	}

	data, err := os.ReadFile(policy.LogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var first policy.Entry
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if len(lines) != 4 || first.Tool != "Bash" || first.Input != "touch ok" || !first.Allowed || first.Reason == "" {
		t.Errorf("decision log:\n%s", data)
	}
}

func TestIterateReportsTheLimitThatRefusedIt(t *testing.T) {
	for fixture, want := range map[string]usage.LimitError{
		"session-five-hour-limit.jsonl": {Limit: usage.FiveHour, ResetsAt: time.Unix(1797503400, 0)},
		"session-weekly-limit.jsonl":    {Limit: usage.Weekly, ResetsAt: time.Unix(1797645600, 0)},
	} {
		path, err := filepath.Abs(filepath.Join("testdata", "usage", fixture))
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(fakeClaude, "replay:"+path)
		t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
		cfg := config.Default("")
		cfg.Path = os.Args[0]
		_, err = Iterate(context.Background(), cfg, "", t.TempDir(), "go", func(event.Event) {}, nil)
		var got *usage.LimitError
		if !errors.As(err, &got) || got.Limit != want.Limit || !got.ResetsAt.Equal(want.ResetsAt) || got.Message == "" {
			t.Errorf("%s: %#v", fixture, err)
		}
	}
}

func TestIterateEndsASessionOnPaidExtraUsage(t *testing.T) {
	const fiveReset, weekReset = 1797503400, 1797645600
	windows := func(five, week string) string {
		return fmt.Sprintf(`"unifiedWindows":{"five_hour":{"utilization":%s,"resetsAt":%d},"seven_day":{"utilization":%s,"resetsAt":%d}}`, five, fiveReset, week, weekReset)
	}
	for name, c := range map[string]struct {
		info  string
		limit string // empty if the session is left to finish
		reset int64
	}{
		"serving":             {`{"status":"allowed","overageInUse":true,` + windows("1", "0.5") + `}`, usage.FiveHour, fiveReset},
		"serving, no windows": {`{"status":"allowed","isUsingOverage":true,"rateLimitType":"five_hour","resetsAt":1797503400}`, usage.FiveHour, fiveReset},
		"enabled, 5-hour":     {`{"status":"allowed","overageStatus":"allowed",` + windows("1", "0.5") + `}`, usage.FiveHour, fiveReset},
		"enabled, weekly":     {`{"status":"allowed","overageStatus":"allowed",` + windows("0.5", "1") + `}`, usage.Weekly, weekReset},
		"enabled, both":       {`{"status":"allowed","overageStatus":"allowed",` + windows("1", "1") + `}`, usage.Weekly, weekReset},
		"enabled, room left":  {`{"status":"allowed","overageStatus":"allowed",` + windows("0.99", "0.5") + `}`, "", 0},
		"disabled, full":      {`{"status":"allowed","overageStatus":"rejected",` + windows("1", "0.5") + `}`, "", 0},
		"unknown":             {`{"status":"allowed","isUsingOverage":false}`, "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(fakeClaude, "carries-on:"+c.info)
			t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
			cfg := config.Default("")
			cfg.Path = os.Args[0]
			out, err := Iterate(context.Background(), cfg, "", t.TempDir(), "go", func(event.Event) {}, nil)
			if c.limit == "" {
				if err != nil || string(out) != `"finished"` {
					t.Fatalf("got %s, %v", out, err)
				}
				return
			}
			var got *usage.LimitError
			if out != nil || !errors.As(err, &got) || got.Limit != c.limit || got.ResetsAt.Unix() != c.reset || !strings.Contains(got.Message, "paid extra usage") {
				t.Fatalf("got %s, %#v", out, err)
			}
		})
	}
}

func TestIterateReportsPaidExtraUsageLearnedAfterTheResult(t *testing.T) {
	t.Setenv(fakeClaude, `finishes-then:{"status":"allowed","overageInUse":true,"rateLimitType":"five_hour","resetsAt":1797503400}`)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	cfg := config.Default("")
	cfg.Path = os.Args[0]
	out, err := Iterate(context.Background(), cfg, "", t.TempDir(), "go", func(event.Event) {}, nil)
	var got *usage.LimitError
	if out != nil || !errors.As(err, &got) || got.Limit != usage.FiveHour {
		t.Fatalf("got %s, %#v", out, err)
	}
}

func TestGovernedSessionRefusesToStart(t *testing.T) {
	bypass := config.Default("")
	bypass.PermissionMode = "bypassPermissions"
	skip := config.Default("")
	skip.Args = []string{"--dangerously-skip-permissions"}
	override := config.Default("")
	override.Args = []string{"--settings={}"}
	rule := config.Default("")
	rule.Deny = []policy.Rule{{Match: "("}}
	tests := []struct {
		behaviour string
		cfg       config.Config
		want      string
	}{
		{"ok", bypass, `"permission_mode" is "bypassPermissions"`},
		{"ok", skip, "--dangerously-skip-permissions"},
		{"ok", override, "--settings"},
		{"ok", rule, "policy rule"},
		{"no-host", config.Default(""), "--permission-prompts"},
		{"old", config.Default(""), "2.1.346 or later"},
		{"rejects", config.Default(""), "no hooks here"},
	}
	for _, tt := range tests {
		s, _, err := governed(t, tt.behaviour, tt.cfg)
		if err == nil {
			_ = s.Close()
			t.Errorf("%s %s: started", tt.behaviour, tt.want)
		} else if !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error %q lacks %q", tt.behaviour, err, tt.want)
		}
	}
}

func TestGovernedSettingsKeepTheUsersChoicesButNotPermissions(t *testing.T) {
	user, root := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", user)
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(user, "settings.json"), `{"model":"mine","env":{"A":"user","B":"user"},"permissions":{"allow":["Bash"]},"hooks":{}}`)
	write(filepath.Join(root, ".claude", "settings.json"), `{"model":"project","env":{"B":"project","CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH":"9"}}`)
	got, err := governedSettings(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(got)
	for _, want := range []string{`"model":"project"`, `"A":"user"`, `"B":"project"`, `"CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH":"1"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("lacks %s: %s", want, data)
		}
	}
	if strings.Contains(string(data), `"allow"`) || strings.Contains(string(data), `"hooks"`) {
		t.Errorf("carried permissions: %s", data)
	}
	write(filepath.Join(user, "settings.json"), "{nope")
	if _, err := governedSettings(root, t.TempDir()); err == nil {
		t.Error("invalid user settings ignored")
	}
}

func TestGateDeniesWhatItCannotEvaluateOrRecord(t *testing.T) {
	root := t.TempDir()
	engine, err := policy.New(root, root, protected, nil)
	if err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(root, "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ask := func(log, line string) string {
		g := &gate{engine: engine, log: policy.NewLog(log), dir: root}
		reply, _, ok := g.answer([]byte(line))
		if !ok {
			t.Fatalf("not treated as a request: %s", line)
		}
		return string(reply)
	}
	good := filepath.Join(root, "log")
	for _, line := range []string{
		`{"type":"control_request","request_id":"1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":"not an object"}}`,
		`{"type":"control_request","request_id":"1","request":{"subtype":"can_use_tool","tool_name":"Bash"}}`,
		`{"type":"control_request","request_id":"1","request":{"subtype":"can_use_tool","input":{}}}`,
		`{"type":"control_request","request_id":"1","request":{"subtype":"can_use_tool","tool_name":"mcp__x__y","input":{}}}`,
		`{"type":"control_request","request_id":"1","request":{"subtype":"can_use_tool","tool_name":"Agent","input":{"isolation":"remote"}}}`,
	} {
		if reply := ask(good, line); !strings.Contains(reply, `"behavior":"deny"`) {
			t.Errorf("%s: %s", line, reply)
		}
	}
	once := filepath.Join(root, "once")
	g := &gate{engine: engine, log: policy.NewLog(once), dir: root}
	for _, line := range []string{
		`{"type":"control_request","request_id":"1","request":{"subtype":"hook_callback","input":{"tool_name":"Agent","tool_input":{"prompt":"p"},"tool_use_id":"t"}}}`,
		`{"type":"control_request","request_id":"2","request":{"subtype":"can_use_tool","tool_name":"Agent","input":{"prompt":"p"},"tool_use_id":"t"}}`,
	} {
		g.answer([]byte(line))
	}
	if data, _ := os.ReadFile(once); strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), "prompt") {
		t.Errorf("one call should be logged once, with its input: %s", data)
	}
	allowed := `{"type":"control_request","request_id":"1","request":{"subtype":"can_use_tool","tool_name":"Read","input":{}}}`
	if reply := ask(good, allowed); !strings.Contains(reply, `"behavior":"allow"`) {
		t.Errorf("read: %s", reply)
	}
	if reply := ask(filepath.Join(blocked, "log"), allowed); !strings.Contains(reply, "cannot be logged") {
		t.Errorf("unloggable: %s", reply)
	}
}
