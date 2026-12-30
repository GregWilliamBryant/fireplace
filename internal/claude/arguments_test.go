package claude

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

func valueAfter(args []string, flag string) (string, bool) {
	i := slices.Index(args, flag)
	if i < 0 || i+1 >= len(args) {
		return "", false
	}
	return args[i+1], true
}

func TestProtocolIsAppendedToTheSystemPrompt(t *testing.T) {
	args := arguments(config.Default("claude"), "BE BRIEF")
	if got, ok := valueAfter(args, "--append-system-prompt"); !ok || got != "BE BRIEF" {
		t.Fatalf("got %q, %v in %v", got, ok, args)
	}
	if slices.Contains(args, "--system-prompt") {
		t.Fatal("must append, never replace, the default system prompt")
	}
}

func TestNoProtocolMeansNoFlag(t *testing.T) {
	if slices.Contains(arguments(config.Default("claude"), ""), "--append-system-prompt") {
		t.Fatal("empty protocol should add no flag")
	}
}

func TestWithoutModel(t *testing.T) {
	kept, removed := WithoutModel([]string{"--model", "opus", "--verbose", "--model=haiku", "--fallback-model", "sonnet"})
	if want := []string{"--verbose", "--fallback-model", "sonnet"}; !removed || !slices.Equal(kept, want) {
		t.Errorf("kept %q, removed %v", kept, removed)
	}
	if kept, removed := WithoutModel([]string{"--verbose"}); removed || len(kept) != 1 {
		t.Errorf("kept %q, removed %v", kept, removed)
	}
}

func TestLoopRefusesArgsThatReplaceItsOwn(t *testing.T) {
	for _, arg := range []string{"--append-system-prompt", "--append-system-prompt-file=x", "--json-schema", "--resume"} {
		cfg := config.Default("claude")
		cfg.Args = []string{arg}
		_, err := Iterate(context.Background(), cfg, "", t.TempDir(), "", nil, nil)
		name, _, _ := strings.Cut(arg, "=")
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", arg, err)
		}
	}
}

func TestSchemaIsOnlyPassedWhenConfigured(t *testing.T) {
	cfg := config.Default("claude")
	if _, ok := valueAfter(arguments(cfg, ""), "--json-schema"); !ok {
		t.Fatal("schema expected")
	}
	cfg.Schema = nil
	if _, ok := valueAfter(arguments(cfg, ""), "--json-schema"); ok {
		t.Fatal("no schema expected")
	}
}
