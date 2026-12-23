package loop

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

var (
	stateLine = regexp.MustCompile(`(?m)^\*\*State:\*\*(.*)$`)
	heading   = regexp.MustCompile(`^##? `)
	// A list item with a marker. The identifier may open a link or bold text.
	taskLine = regexp.MustCompile(`^\s*[-*] (\[[ PCXx]\])\s+(?:\[|\*\*)?(T\d+[a-z]?\b)?`)
)

const completeState = "Complete"

// Task markers, as the agentic project standards define them.
const (
	markerTodo         = "[ ]"
	markerInProgress   = "[P]"
	markerCodeComplete = "[C]"
)

// Spec is a specification workspace in a repository.
type Spec struct {
	Root string
	Name string
}

// Document is what fp reads from spec.md.
type Document struct {
	State string
	Tasks []Task
}

// Task is an entry in the spec's task list.
type Task struct {
	ID     string // such as T2; empty if the task has none
	Marker string // "[ ]", "[P]", "[C]" or "[X]"
}

// Find returns the named spec under root/.local/specs. A name is a single path
// element, so it cannot reach outside that folder.
func Find(root, name string) (Spec, error) {
	s := Spec{Root: root, Name: name}
	if !validName(name) {
		return s, fmt.Errorf("invalid spec name %q: give the name of a folder in .local/specs", name)
	}
	info, err := os.Stat(filepath.Join(root, ".local"))
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return s, fmt.Errorf("no .local folder in %s: run fp from the root of a repository that has specs", root)
	}
	_, err = s.Read()
	if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
		return s, err
	}
	names, err := Names(root)
	if err != nil {
		return s, err
	}
	known := "there are no specs in .local/specs"
	if len(names) > 0 {
		known = "specs: " + strings.Join(names, ", ")
	}
	return s, fmt.Errorf("no spec %q: %s does not exist; %s", name, s.Path(), known)
}

// Names lists, in order, the folders in root/.local/specs that hold a spec.md.
func Names(root string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, ".local", "specs"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		s := Spec{Root: root, Name: entry.Name()}
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(s.Path())))
		if err == nil && !info.IsDir() && validName(s.Name) {
			names = append(names, s.Name)
		}
	}
	return names, nil
}

// validName reports whether name is a single path element.
func validName(name string) bool {
	return name != "" && name != "." && !strings.Contains(name, "..") && !strings.ContainsAny(name, `/\:`)
}

// Path is spec.md relative to the root, with forward slashes.
func (s Spec) Path() string { return path.Join(".local", "specs", s.Name, "spec.md") }

// Read reads the spec's state and the tasks listed under "## Tasks".
func (s Spec) Read() (Document, error) {
	var doc Document
	data, err := os.ReadFile(filepath.Join(s.Root, filepath.FromSlash(s.Path())))
	if err != nil {
		return doc, err
	}
	match := stateLine.FindSubmatch(data)
	if match == nil {
		return doc, fmt.Errorf("%s has no **State:** line", s.Path())
	}
	doc.State = strings.TrimSpace(string(match[1]))
	inTasks := false
	for _, line := range strings.Split(string(data), "\n") {
		if heading.MatchString(line) {
			inTasks = strings.TrimSpace(line) == "## Tasks"
		} else if m := taskLine.FindStringSubmatch(line); inTasks && m != nil {
			doc.Tasks = append(doc.Tasks, Task{ID: m[2], Marker: strings.ToUpper(m[1])})
		}
	}
	return doc, nil
}

func (d Document) marker(id string) string {
	for _, t := range d.Tasks {
		if t.ID == id {
			return t.Marker
		}
	}
	return ""
}

func (d Document) underway(id string) bool {
	m := d.marker(id)
	return m == markerInProgress || m == markerCodeComplete
}

// active is the task being worked on: preferred if it is underway, otherwise
// the first task in progress, otherwise the first code complete. It is empty if
// no task is underway.
func (d Document) active(preferred string) string {
	if preferred != "" && d.underway(preferred) {
		return preferred
	}
	for _, marker := range []string{markerInProgress, markerCodeComplete} {
		for _, t := range d.Tasks {
			if t.ID != "" && t.Marker == marker {
				return t.ID
			}
		}
	}
	return ""
}
