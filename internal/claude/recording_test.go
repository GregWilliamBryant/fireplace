package claude

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/danger"
	"github.com/GregWilliamBryant/fireplace/internal/policy"
)

// brokenRecorder fails at every write, by error or by crashing.
type brokenRecorder struct{ crash bool }

func (b brokenRecorder) fail() error {
	if b.crash {
		panic("recorder crashed")
	}
	return errors.New("disk full")
}

func (b brokenRecorder) Record(danger.Danger) error { return b.fail() }
func (b brokenRecorder) Checked(danger.Check) error { return b.fail() }

var recorders = map[string]Recorder{
	"working":  &fakeRecorder{record: func(danger.Danger) error { return nil }},
	"failing":  brokenRecorder{},
	"crashing": brokenRecorder{crash: true},
}

// checked are calls that are allowed, denied and unreadable.
var checked = []string{
	`"tool_name":"Read","tool_input":{"file_path":"a"}`,
	`"tool_name":"Bash","tool_input":{"command":"ls"}`,
	`"tool_name":"Bash","tool_input":{"command":"git push origin main"}`,
	`"tool_name":"Write","tool_input":{"file_path":"/etc/x"}`,
	`"tool_name":"Bash","tool_input":"not an object"`,
}

func TestRecordingChangesNoGateDecision(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	engine, err := policy.New(root, home, protected, nil)
	if err != nil {
		t.Fatal(err)
	}
	stamp := regexp.MustCompile(`"time":"[^"]*"`)
	// run returns the replies and the decision log.
	run := func(record Recorder) string {
		path := filepath.Join(t.TempDir(), "log")
		g := &gate{engine: engine, log: policy.NewLog(path), dir: root, root: root, danger: record}
		var out strings.Builder
		for _, call := range checked {
			reply, _, _ := g.answer([]byte(`{"type":"control_request","request":{"subtype":"hook_callback","input":{` + call + `}}}`))
			out.Write(append(reply, '\n'))
		}
		log, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return out.String() + stamp.ReplaceAllString(string(log), "")
	}
	want := run(nil)
	if !strings.Contains(want, `"allow"`) || !strings.Contains(want, `"deny"`) {
		t.Fatalf("the calls must cover both decisions: %s", want)
	}
	for name, record := range recorders {
		if got := run(record); got != want {
			t.Errorf("%s recorder:\n%s\nwant:\n%s", name, got, want)
		}
	}
}

func TestRecordingChangesNoHookDecision(t *testing.T) {
	t.Setenv("CLAUDE_PROJECT_DIR", t.TempDir())
	t.Setenv(governedEnv, "")
	// The message to the user is the one thing a failure may add.
	message := regexp.MustCompile(`,"systemMessage":"[^"]*"`)
	run := func(record Recorder) string {
		var out strings.Builder
		for _, call := range checked {
			if err := Hook(strings.NewReader("{"+call+"}"), &out, record); err != nil {
				t.Fatal(err)
			}
		}
		return message.ReplaceAllString(out.String(), "")
	}
	want := run(nil)
	if !strings.Contains(want, `"deny"`) {
		t.Fatal("no call was denied")
	}
	for name, record := range recorders {
		if got := run(record); got != want {
			t.Errorf("%s recorder:\n%s\nwant:\n%s", name, got, want)
		}
	}
}
