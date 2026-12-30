package policy

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Bounds that keep evaluation quick whatever the command says.
const (
	maxNesting = 4       // commands inside "sh -c" strings
	maxLength  = 1 << 16 // bytes of one command line
	maxDirs    = 8       // directories the shell may be in
	maxWords   = 256     // arguments built from "find -exec"
)

// word is a shell word as far as it can be known without running anything.
type word struct {
	text   string
	source string // as written, when not known
	known  bool   // no expansion that only the shell could perform
	glob   bool   // contains unquoted pattern characters
	// downloaded means the word holds what curl or wget fetched.
	downloaded bool
}

// dirs is the set of directories the shell may be in; "" means unknown.
type dirs map[string]bool

func (d dirs) union(other dirs) dirs {
	out := maps.Clone(d)
	maps.Copy(out, other)
	return out.bounded()
}

// bounded gives up on a set too large to check, which denies relative writes.
func (d dirs) bounded() dirs {
	if len(d) > maxDirs {
		return dirs{"": true}
	}
	return d
}

// shell walks one command line, keeping the first denial.
type shell struct {
	policy *Policy
	// confine applies the unattended limits as well as the baseline.
	confine bool
	branch  string // switched to earlier in the command
	depth   int
	denial  *Decision
	// targets are the paths that redirections through variables may write.
	targets map[*syntax.Redirect][]string
}

func (p *Policy) command(r Request, confine bool) Decision {
	if len(r.Command) > maxLength {
		return deny(RuleCommandTooLong, "the command is too long to check; put it in a script file")
	}
	s := &shell{policy: p, confine: confine}
	s.script(r.Command, dirs{p.directory(r): true})
	if s.denial != nil {
		return *s.denial
	}
	return allow()
}

// deny refuses for an unattended run only.
func (s *shell) deny(rule RuleID, format string, args ...any) {
	if s.confine {
		s.forbid(rule, format, args...)
	}
}

// forbid refuses for every session.
func (s *shell) forbid(rule RuleID, format string, args ...any) {
	if s.denial == nil {
		d := deny(rule, format, args...)
		s.denial = &d
	}
}

func (s *shell) reject(d Decision) {
	if !d.Allow && s.denial == nil {
		s.denial = &d
	}
}

func (s *shell) script(source string, at dirs) {
	if s.depth > maxNesting {
		s.forbid(RuleNestingTooDeep, "commands are nested too deeply to evaluate")
		return
	}
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(source), "")
	if err != nil {
		s.forbid(RuleParseFailure, "the command cannot be parsed, so it cannot be checked: %v", err)
		return
	}
	if s.confine {
		outer := s.targets
		s.targets = redirectTargets(file)
		defer func() { s.targets = outer }()
	}
	s.statements(file.Stmts, at)
}

func (s *shell) statements(list []*syntax.Stmt, at dirs) dirs {
	for _, st := range list {
		_, at = s.statement(st, at)
	}
	return at
}

// statement checks st and returns where the shell may be if it succeeded, and
// where it may be whatever the outcome.
func (s *shell) statement(st *syntax.Stmt, at dirs) (succeeded, after dirs) {
	if st == nil {
		return at, at
	}
	for _, r := range st.Redirs {
		s.redirect(r, at)
	}
	switch c := st.Cmd.(type) {
	case nil:
		return at, at
	case *syntax.CallExpr:
		succeeded, after = s.call(c, st.Redirs, at)
		if st.Negated {
			succeeded = after
		}
		return succeeded, after
	case *syntax.BinaryCmd:
		if (c.Op == syntax.Pipe || c.Op == syntax.PipeAll) && s.downloadToShell(c) {
			s.forbid(RulePipeToShell, "piping a download into a shell runs code nobody has checked; save it and read it first")
		}
		switch c.Op {
		case syntax.AndStmt:
			xOK, xAfter := s.statement(c.X, at)
			yOK, yAfter := s.statement(c.Y, xOK)
			return yOK, xAfter.union(yAfter)
		case syntax.OrStmt:
			xOK, xAfter := s.statement(c.X, at)
			yOK, yAfter := s.statement(c.Y, at.union(xAfter))
			if leaves(c.Y) {
				return xOK, xOK
			}
			return xOK.union(yOK), xAfter.union(yAfter)
		}
		s.statement(c.X, at)
		s.statement(c.Y, at)
		return at, at
	case *syntax.Subshell:
		s.statements(c.Stmts, at)
		return at, at
	case *syntax.Block:
		after = s.statements(c.Stmts, at)
		return after, after
	}
	// Loops, conditionals, functions, declarations: check everything inside and
	// assume any directory change there may or may not have happened.
	after = at
	syntax.Walk(st.Cmd, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.Stmt:
			_, moved := s.statement(n, after)
			after = after.union(moved)
			return false
		case *syntax.CmdSubst:
			s.statements(n.Stmts, after)
			return false
		case *syntax.ProcSubst:
			s.statements(n.Stmts, after)
			return false
		}
		return true
	})
	return after, after
}

// leaves reports a statement that ends the script, as in "cd x || exit 1".
func leaves(st *syntax.Stmt) bool {
	c, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || len(c.Args) == 0 {
		return false
	}
	name := c.Args[0].Lit()
	return name == "exit" || name == "return"
}

// substitutions checks commands run while a word is expanded.
func (s *shell) substitutions(node syntax.Node, at dirs) {
	syntax.Walk(node, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CmdSubst:
			s.statements(n.Stmts, at)
			return false
		case *syntax.ProcSubst:
			s.statements(n.Stmts, at)
			return false
		}
		return true
	})
}

func (s *shell) redirect(r *syntax.Redirect, at dirs) {
	if r.Word != nil {
		s.substitutions(r.Word, at)
	}
	if r.Hdoc != nil {
		s.substitutions(r.Hdoc, at)
	}
	switch r.Op {
	case syntax.RdrIn:
		if w := s.word(r.Word); w.known && w.text != "" {
			s.credential(w, at)
		}
	case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll, syntax.RdrInOut:
		w := s.word(r.Word)
		if paths, ok := s.targets[r]; ok && !w.known {
			for _, path := range paths {
				s.output(word{text: path, known: true}, at)
			}
			return
		}
		s.output(w, at)
	case syntax.DplOut:
		if w := s.word(r.Word); w.text != "-" && strings.Trim(w.text, "0123456789") != "" {
			s.output(w, at)
		}
	}
}

// output checks a file that a redirection writes.
func (s *shell) output(w word, at dirs) {
	if w.known && w.text != "" {
		s.credential(w, at)
		s.disk(w)
	}
	s.target(w, at, false)
}

// The characters a backslash escapes, which depends on where the text is
// written.
const (
	anyEscape     = "" // outside quotes
	quotedEscapes = "$`\"\\\n"
	hdocEscapes   = "$`\\\n"
)

func (s *shell) word(w *syntax.Word) word { return s.expand(w, anyEscape) }

// hdoc is the text a here document gives to the program reading it. A quoted
// delimiter keeps the body as written, backslashes included.
func (s *shell) hdoc(r *syntax.Redirect) word {
	quoted := r.Word != nil && (r.Word.Lit() == "" || strings.Contains(r.Word.Lit(), `\`))
	if quoted && r.Hdoc != nil {
		return word{text: r.Hdoc.Lit(), known: true}
	}
	return s.expand(r.Hdoc, hdocEscapes)
}

// expand is what can be known of w without running anything.
func (s *shell) expand(w *syntax.Word, escapes string) word {
	out := word{known: true}
	if w == nil {
		return word{}
	}
	var b strings.Builder
	var parts func([]syntax.WordPart, string)
	parts = func(list []syntax.WordPart, escapes string) {
		for i, part := range list {
			switch p := part.(type) {
			case *syntax.Lit:
				text := p.Value
				if escapes == anyEscape {
					if strings.ContainsAny(text, "*?[") {
						out.glob = true
					}
					if strings.Contains(text, "{") && (strings.Contains(text, ",") || strings.Contains(text, "..")) {
						out.known = false
					}
					if i == 0 && strings.HasPrefix(text, "~") && text != "~" && !strings.HasPrefix(text, "~/") {
						out.known = false // another user's home
					}
				}
				b.WriteString(unescape(text, escapes))
			case *syntax.SglQuoted:
				if p.Dollar && strings.Contains(p.Value, `\`) {
					out.known = false
				}
				b.WriteString(p.Value)
			case *syntax.DblQuoted:
				parts(p.Parts, quotedEscapes)
			case *syntax.ParamExp:
				if p.Short || (p.Exp == nil && p.Repl == nil && p.Slice == nil && !p.Length && !p.Excl && p.Index == nil) {
					if p.Param != nil && p.Param.Value == "HOME" && s.policy.home != "" {
						b.WriteString(s.policy.home)
						continue
					}
				}
				out.known = false
				b.WriteString("$?")
			default:
				out.known = false
				out.downloaded = out.downloaded || downloads(part)
				b.WriteString("$?")
			}
		}
	}
	parts(w.Parts, escapes)
	out.text = b.String()
	if !out.known {
		var src strings.Builder
		if syntax.NewPrinter().Print(&src, w) == nil {
			out.source = src.String()
		}
	}
	return out
}

func unescape(text, escapes string) string {
	if !strings.Contains(text, `\`) {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && i+1 < len(text) && (escapes == anyEscape || strings.IndexByte(escapes, text[i+1]) >= 0) {
			i++
			if text[i] == '\n' {
				continue
			}
		}
		b.WriteByte(text[i])
	}
	return b.String()
}

// fromXargs stands for the arguments xargs reads from its input.
const fromXargs = "(from xargs)"

var devices = []string{"/dev/null", "/dev/stdout", "/dev/stderr", "/dev/tty"}

// target denies unless every directory the shell may be in puts w inside the
// repository and unprotected. destructive also refuses directories that hold
// protected files.
func (s *shell) target(w word, at dirs, destructive bool) {
	if !s.confine {
		return
	}
	if slices.Contains(devices, w.text) || strings.HasPrefix(w.text, "/dev/fd/") {
		return
	}
	if !w.known || w.text == "" {
		if w.text == fromXargs {
			s.deny(RuleXargsWrite, "xargs would write to files named by its input, which cannot be checked; list the files first, then run the command without xargs, naming them")
		} else if w.source != "" {
			s.deny(RuleWriteTargetVariable, "cannot tell where this command writes: the value of %s is not known until it runs; use a literal path", w.source)
		} else {
			s.deny(RuleWriteTargetUnknown, "cannot tell where this command writes (%q); use a literal path", w.text)
		}
		return
	}
	for dir := range at {
		if dir == "" && !filepath.IsAbs(w.text) && !strings.HasPrefix(w.text, "~") {
			s.deny(RuleDirectoryUnknown, "cannot tell which directory %q is relative to; use a path from the repository root", w.text)
			return
		}
		names := []string{w.text}
		if w.glob {
			names = s.matches(w.text, dir)
		}
		for _, name := range names {
			resolved := s.policy.absolute(name, dir)
			s.reject(s.policy.writable(resolved, name))
			if rel, ok := s.policy.within(resolved); ok && destructive && s.policy.holdsProtected(rel) {
				s.deny(RuleGoverningFiles, "%s contains files that govern this run; name the files to change instead", name)
			}
		}
	}
}

// matches expands a pattern as the shell would, keeping the pattern's fixed
// directory so that a pattern matching nothing is still checked.
func (s *shell) matches(pattern, dir string) []string {
	fixed := pattern[:strings.IndexAny(pattern+"*", "*?[")]
	fixed = fixed[:strings.LastIndex(fixed, "/")+1]
	names := []string{fixed + "_"}
	full := s.policy.absolute(fixed+".", dir)
	if _, ok := s.policy.within(full); !ok {
		return names // already denied; do not search outside the repository
	}
	found, err := filepath.Glob(filepath.Join(full, pattern[len(fixed):]))
	if err != nil {
		return names
	}
	hidden := strings.HasPrefix(pattern[len(fixed):], ".")
	for _, f := range found {
		if hidden || !strings.HasPrefix(filepath.Base(f), ".") {
			names = append(names, f)
		}
	}
	return names
}

func (s *shell) call(c *syntax.CallExpr, redirects []*syntax.Redirect, at dirs) (succeeded, after dirs) {
	for _, a := range c.Assigns {
		s.substitutions(a, at)
	}
	words := make([]word, len(c.Args))
	for i, a := range c.Args {
		s.substitutions(a, at)
		words[i] = s.word(a)
	}
	if len(words) == 0 {
		return at, at
	}
	if readsProgramFromInput(words) {
		for _, r := range redirects {
			switch r.Op {
			case syntax.RdrIn:
				if s.word(r.Word).downloaded {
					s.forbid(RuleUnseenDownload, unseenDownload)
				}
			case syntax.WordHdoc:
				s.input(s.word(r.Word), at)
			case syntax.Hdoc, syntax.DashHdoc:
				s.input(s.hdoc(r), at)
			}
		}
	}
	piped := len(redirects) == 0
	return s.run(words, piped, at)
}

// readsProgramFromInput reports a shell, possibly behind a wrapper such as env,
// that is given no script to run.
func readsProgramFromInput(words []word) bool {
	isShell := func(w word) bool { return slices.Contains(shells, baseName(w.text)) }
	i := 0
	name := baseName(words[0].text)
	if _, wrapped := wrappers[name]; wrapped || name == "sudo" || name == "doas" {
		i = max(slices.IndexFunc(words, isShell), 0)
	}
	if !isShell(words[i]) {
		return false
	}
	args := words[i+1:]
	return len(operandsOf(args, "-o -O")) == 0 || hasFlag(args, 's', "")
}

// input checks text that a here document or here string gives a shell to run.
// Parts only the outer shell could fill in are left unidentified.
func (s *shell) input(program word, at dirs) {
	if program.downloaded {
		s.forbid(RuleUnseenDownload, unseenDownload)
	}
	s.depth++
	s.script(program.text, at)
	s.depth--
}

// changeDirectory follows cd. A target that does not exist yet leaves the
// previous directories possible unless the cd is known to have succeeded.
func (s *shell) changeDirectory(args []word, at dirs) (succeeded, after dirs) {
	operands := operandsOf(args, "")
	to := word{text: "~", known: true}
	if len(operands) > 0 {
		to = operands[0]
	}
	if !to.known || to.glob || to.text == "-" {
		return dirs{"": true}, dirs{"": true}
	}
	succeeded, after = dirs{}, dirs{}
	for dir := range at {
		if dir == "" && !filepath.IsAbs(to.text) {
			succeeded[""], after[""] = true, true
			continue
		}
		moved := s.policy.absolute(to.text, dir)
		succeeded[moved], after[moved] = true, true
		if info, err := os.Stat(moved); err != nil || !info.IsDir() {
			after[dir] = true
		}
	}
	return succeeded.bounded(), after.bounded()
}

// operandsOf returns the arguments that are not options. valued lists options,
// space separated, whose following argument belongs to them.
func operandsOf(args []word, valued string) []word {
	takes := strings.Fields(valued)
	var out []word
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a.text == "--" {
			return append(out, args[i+1:]...)
		}
		if strings.HasPrefix(a.text, "-") && len(a.text) > 1 {
			if slices.Contains(takes, a.text) {
				i++
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

// optionValue returns the value given to any of the named options, as
// "-o x", "-ox" or "--output=x".
func optionValue(args []word, names ...string) (word, bool) {
	for i, a := range args {
		for _, name := range names {
			switch {
			case a.text == name && i+1 < len(args):
				return args[i+1], true
			case strings.HasPrefix(name, "--") && strings.HasPrefix(a.text, name+"="):
				return word{text: a.text[len(name)+1:], known: a.known, glob: a.glob}, true
			case len(name) == 2 && name[0] == '-' && len(a.text) > 2 && strings.HasPrefix(a.text, name):
				return word{text: a.text[2:], known: a.known, glob: a.glob}, true
			}
		}
	}
	return word{}, false
}

// hasFlag reports a short letter in any option cluster, or a long option.
func hasFlag(args []word, short byte, long string) bool {
	for _, a := range args {
		if long != "" && (a.text == long || strings.HasPrefix(a.text, long+"=")) {
			return true
		}
		if short != 0 && len(a.text) > 1 && a.text[0] == '-' && a.text[1] != '-' && strings.IndexByte(a.text, short) > 0 {
			return true
		}
	}
	return false
}
