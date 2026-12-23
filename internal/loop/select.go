package loop

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Choice is a spec fp -auto takes, and why.
type Choice struct {
	Name   string
	Reason string
}

// Skip is an unfinished spec that is not run, and why.
type Skip struct {
	Name   string
	Reason string
}

var (
	milestoneHeading = regexp.MustCompile(`^###\s+(.*)$`)
	milestoneNumber  = regexp.MustCompile(`^(?:MS|Milestone)\s*\d+\s*[—–:-]\s*`)
)

// Roadmap lists the headings of the milestones under "## Roadmap" in
// docs/project/design.md, in order and without their numbers. A repository with
// no roadmap has none, which leaves specs to be ordered by state and name.
func Roadmap(root string) []string {
	data, err := os.ReadFile(filepath.Join(root, "docs", "project", "design.md"))
	if err != nil {
		return nil
	}
	var milestones []string
	inRoadmap := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if heading.MatchString(line) {
			inRoadmap = line == "## Roadmap"
		} else if m := milestoneHeading.FindStringSubmatch(line); inRoadmap && m != nil {
			milestones = append(milestones, milestoneNumber.ReplaceAllString(m[1], ""))
		}
	}
	return milestones
}

// milestoneRank is the place of a spec's milestone in the roadmap, counting from
// zero. One that is not there ranks after all that are.
func milestoneRank(roadmap []string, milestone string) int {
	name := strings.ToLower(milestoneNumber.ReplaceAllString(milestone, ""))
	for i, title := range roadmap {
		title = strings.ToLower(title)
		// A heading may end with the milestone's state.
		rest, found := strings.CutPrefix(title, name)
		rest = strings.TrimSpace(rest)
		if name != "" && found && (rest == "" || strings.HasPrefix(rest, "—") || strings.HasPrefix(rest, "–") || strings.HasPrefix(rest, "- ")) {
			return i
		}
	}
	return len(roadmap)
}

func byName(specs []Listed) map[string]Listed {
	named := make(map[string]Listed, len(specs))
	for _, s := range specs {
		named[s.Name] = s
	}
	return named
}

// blocked says why an unfinished spec cannot be chosen. It is empty if the spec
// is eligible.
func blocked(s Listed, specs map[string]Listed) string {
	switch {
	case s.Unreadable != "":
		return s.Unreadable
	case s.State != todoState && s.State != inProgressState:
		return fmt.Sprintf("its state is %q, not %s or %s", s.State, todoState, inProgressState)
	}
	for _, name := range s.After {
		if _, ok := specs[name]; !ok {
			return fmt.Sprintf("After names %s, which does not exist", name)
		}
	}
	if path := cycle(s.Name, specs); path != nil {
		return "After forms a cycle: " + strings.Join(path, " → ")
	}
	for _, name := range s.After {
		if dependency := specs[name]; !dependency.Complete() {
			return fmt.Sprintf("waits for %s, which is not %s", name, completeState)
		}
	}
	return ""
}

// cycle returns the chain of unfinished specs that leads from the named one back
// to itself, or nil if there is none.
func cycle(start string, specs map[string]Listed) []string {
	seen := map[string]bool{}
	var walk func(path []string) []string
	walk = func(path []string) []string {
		for _, next := range specs[path[len(path)-1]].After {
			if next == start {
				return append(path, next)
			}
			dependency, ok := specs[next]
			if !ok || dependency.Complete() || seen[next] {
				continue
			}
			seen[next] = true
			if found := walk(append(path, next)); found != nil {
				return found
			}
		}
		return nil
	}
	return walk([]string{start})
}

// next chooses among the eligible specs that may be taken: In progress before
// Todo, then by the milestone's place in the roadmap, then by name.
func next(specs []Listed, roadmap []string, may func(name string) bool) (Choice, bool) {
	named := byName(specs)
	var eligible []Listed
	for _, s := range specs {
		if may(s.Name) && !s.Complete() && blocked(s, named) == "" {
			eligible = append(eligible, s)
		}
	}
	if len(eligible) == 0 {
		return Choice{}, false
	}
	best := slices.MinFunc(eligible, func(a, b Listed) int {
		return cmp.Or(
			cmp.Compare(a.rank(), b.rank()),
			cmp.Compare(milestoneRank(roadmap, a.Milestone), milestoneRank(roadmap, b.Milestone)),
			cmp.Compare(a.Name, b.Name))
	})
	reason := best.State
	if place := milestoneRank(roadmap, best.Milestone); place < len(roadmap) {
		reason += fmt.Sprintf(" · roadmap milestone %d, %s", place+1, best.Milestone)
	} else {
		reason += " · no roadmap milestone"
	}
	if len(best.After) > 0 {
		reason += " · after " + strings.Join(best.After, ", ")
	}
	return Choice{Name: best.Name, Reason: reason}, true
}

// Plan is the order fp -auto would take if every spec it ran became Complete,
// and the unfinished specs it would leave.
func Plan(specs []Listed, roadmap []string) (order []Choice, skipped []Skip) {
	specs = slices.Clone(specs)
	for {
		choice, ok := next(specs, roadmap, func(string) bool { return true })
		if !ok {
			break
		}
		order = append(order, choice)
		i := slices.IndexFunc(specs, func(s Listed) bool { return s.Name == choice.Name })
		specs[i].State = completeState
	}
	named := byName(specs)
	for _, s := range specs {
		if !s.Complete() {
			skipped = append(skipped, Skip{s.Name, blocked(s, named)})
		}
	}
	return order, skipped
}
