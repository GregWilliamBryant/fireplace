package policy

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// resolve follows symlinks as far as the path exists, so that a link inside the
// repository cannot lead a write outside it.
func resolve(name string) string {
	name = filepath.Clean(name)
	for range 40 {
		existing, rest := name, ""
		for {
			if _, err := os.Lstat(existing); err == nil {
				break
			}
			parent := filepath.Dir(existing)
			if parent == existing {
				return name
			}
			existing, rest = parent, filepath.Join(filepath.Base(existing), rest)
		}
		if real, err := filepath.EvalSymlinks(existing); err == nil {
			return filepath.Join(real, rest)
		}
		// A dangling link: follow it by hand, since writing creates its target.
		target, err := os.Readlink(existing)
		if err != nil {
			return name
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(existing), target)
		}
		name = filepath.Join(target, rest)
	}
	return name
}

func (p *Policy) directory(r Request) string {
	if r.Dir == "" {
		return p.root
	}
	return r.Dir
}

func (p *Policy) absolute(name, dir string) string {
	if name == "~" || strings.HasPrefix(name, "~/") {
		name = p.home + name[1:]
	}
	if runtime.GOOS == "windows" {
		name = fromPosix(name)
	}
	if !filepath.IsAbs(name) && !strings.HasPrefix(name, "/") {
		name = filepath.Join(dir, name)
	}
	return resolve(name)
}

// fromPosix turns a Git Bash path such as /c/work into c:/work. Other rooted
// paths are left alone, and so are treated as outside the repository.
func fromPosix(name string) string {
	if len(name) >= 2 && name[0] == '/' && (len(name) == 2 || name[2] == '/') {
		return name[1:2] + ":/" + strings.TrimPrefix(name[2:], "/")
	}
	return name
}

// within reports whether an absolute, resolved path is the repository or inside
// it, and its slash-separated path from the root.
func (p *Policy) within(name string) (string, bool) {
	rel, err := filepath.Rel(p.root, name)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// ownFiles are protected whatever the agent: fp's config and decision log, and
// the parts of git that run commands.
var ownFiles = []string{".local/tools/fireplace", ".config/tools/fireplace", ".git/hooks", ".git/config"}

// protected names the pattern guarding a path, or is empty. A pattern is a
// slash-separated path of name patterns, matched at any depth, and covers
// whatever is beneath it. Matching ignores case because macOS and Windows file
// systems usually do.
func (p *Policy) protected(rel string) string {
	segments := strings.Split(strings.ToLower(rel), "/")
	for _, guard := range p.protect {
		parts := strings.Split(guard, "/")
		for i := 0; i+len(parts) <= len(segments); i++ {
			if matchSegments(parts, segments[i:i+len(parts)]) {
				return guard
			}
		}
	}
	return ""
}

// holdsProtected reports whether removing or replacing rel would take protected
// files with it.
func (p *Policy) holdsProtected(rel string) bool {
	if rel == "." {
		return true
	}
	segments := strings.Split(strings.ToLower(rel), "/")
	for _, guard := range p.protect {
		parts := strings.Split(guard, "/")
		for n := 1; n < len(parts) && n <= len(segments); n++ {
			if matchSegments(parts[:n], segments[len(segments)-n:]) {
				return true
			}
		}
	}
	return false
}

func matchSegments(patterns, names []string) bool {
	for i, pattern := range patterns {
		if ok, _ := path.Match(pattern, names[i]); !ok {
			return false
		}
	}
	return true
}

func (p *Policy) write(r Request) Decision {
	if r.Path == "" {
		return deny(RulePathMissing, "no file path to evaluate")
	}
	return p.writable(p.absolute(r.Path, p.directory(r)), r.Path)
}

func (p *Policy) writable(target, named string) Decision {
	rel, ok := p.within(target)
	if !ok {
		return deny(RuleWriteOutsideRepository, "%s is outside the repository; write inside %s (scratch files belong under .local/)", named, p.root)
	}
	if guard := p.protected(rel); guard != "" {
		return deny(RuleWriteGoverning, "%s is protected (%s): an unattended run may not change what governs it", named, guard)
	}
	return allow()
}
