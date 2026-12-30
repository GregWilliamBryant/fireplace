package loop_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

func write(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func addSpec(t *testing.T, root, name, state, extra string) {
	t.Helper()
	write(t, root, ".local/specs/"+name+"/spec.md", "# "+name+"\n\n**State:** "+state+"\n\n"+extra+"\n")
}

const design = `# Design

### Not a milestone

## Roadmap

### MS 1 — Sessions — Todo
### MS 2 — Loops — In progress

## Later

### MS 3 — Elsewhere
`

func TestPlanOrdersEligibleSpecsAndExplainsTheRest(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/project/design.md", design)
	if got := loop.Roadmap(root); !slices.Equal(got, []string{"Sessions — Todo", "Loops — In progress"}) {
		t.Fatalf("roadmap %q", got)
	}
	loops := "**Milestone:** [Loops](/docs/project/design.md#roadmap)"
	sessions := "**Milestone:** Sessions"
	addSpec(t, root, "a-unplaced", "Todo", "")
	addSpec(t, root, "b-loops", "Todo", loops)
	addSpec(t, root, "c-sessions", "Todo", sessions)
	addSpec(t, root, "d-started", "In progress", loops)
	addSpec(t, root, "e-first", "In progress", sessions+"\n**After:** `z-done`, [c-sessions](../c-sessions/spec.md)")
	addSpec(t, root, "f-missing", "Todo", "**After:** nowhere")
	addSpec(t, root, "g-cycle", "Todo", "**After:** h-cycle")
	addSpec(t, root, "h-cycle", "Todo", "**After:** g-cycle")
	addSpec(t, root, "i-behind", "Todo", "**After:** g-cycle")
	addSpec(t, root, "j-other", "Needs direction", "")
	addSpec(t, root, "k-self", "Todo", "**After:** k-self")
	addSpec(t, root, "l-nearly", "todo", "")
	addSpec(t, root, "z-done", "Complete", "**After:** nowhere")
	write(t, root, ".local/specs/m-empty/notes.md", "")

	specs, err := loop.List(root)
	if err != nil {
		t.Fatal(err)
	}
	order, skipped := loop.Plan(specs, loop.Roadmap(root))
	var names []string
	for _, c := range order {
		names = append(names, c.Name)
	}
	// e-first waits for c-sessions, then goes ahead of the Todo specs as it is
	// in progress.
	if want := []string{"d-started", "c-sessions", "e-first", "b-loops", "a-unplaced"}; !slices.Equal(names, want) {
		t.Fatalf("order %q", names)
	}
	if got, want := order[2].Reason, "In progress · roadmap milestone 1, Sessions · after z-done, c-sessions"; got != want {
		t.Errorf("reason %q", got)
	}
	why := map[string]string{}
	for _, s := range skipped {
		why[s.Name] = s.Reason
	}
	for name, want := range map[string]string{
		"f-missing": "After names nowhere, which does not exist",
		"g-cycle":   "After forms a cycle: g-cycle → h-cycle → g-cycle",
		"h-cycle":   "After forms a cycle: h-cycle → g-cycle → h-cycle",
		"i-behind":  "waits for g-cycle",
		"j-other":   `its state is "Needs direction"`,
		"k-self":    "After forms a cycle: k-self → k-self",
		"l-nearly":  `its state is "todo"`,
		"m-empty":   "no spec.md",
	} {
		if !strings.Contains(why[name], want) {
			t.Errorf("%s: %q does not say %q", name, why[name], want)
		}
	}
	if len(why) != 8 {
		t.Errorf("skipped %v", why)
	}
	if specs[0].Complete() {
		t.Error("planning changed the specs it was given")
	}
}
