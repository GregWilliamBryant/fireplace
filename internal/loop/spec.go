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
	stateLine     = regexp.MustCompile(`(?m)^\*\*State:\*\*(.*)$`)
	milestoneLine = regexp.MustCompile(`(?m)^\*\*Milestone:\*\*(.*)$`)
	linkText      = regexp.MustCompile(`^\[([^\]]*)\]`)
	afterLine     = regexp.MustCompile(`(?m)^\*\*After:\*\*(.*)$`)
	heading       = regexp.MustCompile(`^##? `)
	// A list item with a marker. The identifier may open a link or bold text.
	taskLine = regexp.MustCompile(`^\s*[-*] (\[[ PCXx]\])\s+(?:\[|\*\*)?(T\d+[a-z]?\b)?`)
)

// Spec states, as the agentic project standards define them.
const (
	todoState       = "Todo"
	inProgressState = "In progress"
	completeState   = "Complete"
)

var errNoState = errors.New("has no **State:** line")

// Task markers, as the agentic project standards define them.
const (
	markerTodo         = "[ ]"
	markerInProgress   = "[P]"
	markerCodeComplete = "[C]"
	markerDone         = "[X]"
)

// Spec is a specification workspace in a repository.
type Spec struct {
	Root string
	Name string
}

// Document is what fp reads from spec.md.
type Document struct {
	State     string
	Milestone string   // its name; empty if none is given
	After     []string // specs that must be Complete before this one is chosen
	Tasks     []Task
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
	if err := checkLocal(root); err != nil {
		return s, err
	}
	_, err := s.Read()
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

func checkLocal(root string) error {
	info, err := os.Stat(filepath.Join(root, ".local"))
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return fmt.Errorf("no .local folder in %s: run fp from the root of a repository that has specs", root)
	}
	return nil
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

// Read reads the spec's state, milestone and the tasks listed under "## Tasks".
func (s Spec) Read() (Document, error) {
	var doc Document
	data, err := os.ReadFile(filepath.Join(s.Root, filepath.FromSlash(s.Path())))
	if err != nil {
		return doc, err
	}
	match := stateLine.FindSubmatch(data)
	if match == nil {
		return doc, fmt.Errorf("%s %w", s.Path(), errNoState)
	}
	doc.State = strings.TrimSpace(string(match[1]))
	if m := milestoneLine.FindSubmatch(data); m != nil {
		doc.Milestone = strings.TrimSpace(string(m[1]))
		if link := linkText.FindStringSubmatch(doc.Milestone); link != nil {
			doc.Milestone = strings.TrimSpace(link[1])
		}
	}
	for _, m := range afterLine.FindAllSubmatch(data, -1) {
		doc.After = append(doc.After, specNames(string(m[1]))...)
	}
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

// specNames splits a comma separated list of specs, each given plainly, as code
// or as a link's text.
func specNames(list string) []string {
	var names []string
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if link := linkText.FindStringSubmatch(item); link != nil {
			item = link[1]
		}
		if item = strings.Trim(item, "` \t\r."); item != "" {
			names = append(names, item)
		}
	}
	return names
}

// ActiveTask is the task the spec shows as underway now, or empty.
func (s Spec) ActiveTask() string {
	doc, err := s.Read()
	if err != nil {
		return ""
	}
	return doc.active("")
}

// Progress counts the tasks marked done, out of all that are listed.
func (d Document) Progress() (done, total int) {
	for _, t := range d.Tasks {
		if t.Marker == markerDone {
			done++
		}
	}
	return done, len(d.Tasks)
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
