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
)

var stateLine = regexp.MustCompile(`(?m)^\*\*State:\*\*(.*)$`)

const completeState = "Complete"

// Spec is a specification workspace in a repository.
type Spec struct {
	Root string
	Name string
}

// Find returns the named spec under root/.local/specs. A name is a single path
// element, so it cannot reach outside that folder.
func Find(root, name string) (Spec, error) {
	s := Spec{Root: root, Name: name}
	if name == "" || name == "." || strings.Contains(name, "..") || strings.ContainsAny(name, `/\:`) {
		return s, fmt.Errorf("invalid spec name %q: give the name of a folder in .local/specs", name)
	}
	if _, err := s.State(); errors.Is(err, fs.ErrNotExist) {
		return s, fmt.Errorf("no spec %q: %s does not exist", name, s.Path())
	} else if err != nil {
		return s, err
	}
	return s, nil
}

// Path is spec.md relative to the root, with forward slashes.
func (s Spec) Path() string { return path.Join(".local", "specs", s.Name, "spec.md") }

// State reads the spec's State line.
func (s Spec) State() (string, error) {
	data, err := os.ReadFile(filepath.Join(s.Root, filepath.FromSlash(s.Path())))
	if err != nil {
		return "", err
	}
	match := stateLine.FindSubmatch(data)
	if match == nil {
		return "", fmt.Errorf("%s has no **State:** line", s.Path())
	}
	return strings.TrimSpace(string(match[1])), nil
}
