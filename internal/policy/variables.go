package policy

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// maxValues bounds the paths one redirection may resolve to.
const maxValues = 16

// plain is text that bash and zsh both take literally, quoted or not: no
// spaces, patterns, escapes, braces, tildes or zsh's ":" modifiers.
var plain = regexp.MustCompile(`^[A-Za-z0-9._/@%+,-]*$`)

// Only lower-case names are tracked, which leaves out the variables bash sets
// itself. These are the lower-case ones zsh sets, ties or protects.
var (
	trackable   = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	zshSpecials = strings.Fields(`aliases argv builtins cdpath commands dirstack
		dis_aliases fignore fpath functions funcstack galiases histchars history
		jobdirs jobstates jobtexts keymaps mailpath manpath module_path modules
		nameddirs options parameters path pipestatus prompt psvar reswords
		saliases signals status termcap terminfo userdirs usergroups watch widgets`)
)

// assigners are the bash and zsh builtins and precommands that can change a
// variable, or run something that does.
var assigners = strings.Fields(`. source eval exec read readarray mapfile declare
	typeset local export readonly unset getopts let set shopt trap alias unalias
	enable builtin command wait hash fc bind complete compopt compgen
	zparseopts vared setopt unsetopt emulate autoload zmodload integer float
	private print sysread zstat stat strftime zformat zstyle zregexparse noglob
	nocorrect - repeat printf getln zselect zgetattr zcurses zpty compadd functions disable r sched zle`)

// variables is what each tracked name may hold. A name that is absent is
// unknown.
type variables map[string][]string

// tracker follows literal assignments through one script, to learn where its
// redirections write. It models very little on purpose: on meeting anything
// else it gives up on the whole script, which leaves every variable unknown.
type tracker struct {
	targets map[*syntax.Redirect][]string
	lost    bool
}

// redirectTargets returns, for the redirections whose path is built only from
// literals and tracked variables, every path they may write.
func redirectTargets(file *syntax.File) map[*syntax.Redirect][]string {
	t := &tracker{targets: map[*syntax.Redirect][]string{}}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.ArithmExp: // $((x = 1))
			t.lost = true
		case *syntax.ParamExp: // ${x:=y}
			if !simple(n) {
				t.lost = true
			}
		}
		return !t.lost
	})
	t.statements(file.Stmts, variables{})
	if t.lost {
		return nil
	}
	return t.targets
}

func simple(p *syntax.ParamExp) bool {
	return p.Short || (p.Exp == nil && p.Repl == nil && p.Slice == nil && !p.Length && !p.Excl && !p.Width && p.Index == nil && p.Names == 0)
}

func (t *tracker) statements(list []*syntax.Stmt, env variables) variables {
	for _, st := range list {
		env = t.statement(st, env)
	}
	return env
}

// statement records where st's redirections write and returns the variables
// after it. env is not modified.
func (t *tracker) statement(st *syntax.Stmt, env variables) variables {
	if t.lost || st == nil {
		return env
	}
	if st.Background || st.Coprocess {
		foreground := *st
		foreground.Background, foreground.Coprocess = false, false
		t.lost = t.lost || st.Coprocess
		if len(st.Redirs) > 0 {
			t.lost = true
		}
		t.statement(&foreground, env)
		return env // it ran in a subshell
	}
	call, isCall := st.Cmd.(*syntax.CallExpr)
	if !isCall || len(call.Assigns) == 0 {
		for _, r := range st.Redirs {
			if paths, ok := expansions(r.Word, env); ok {
				t.targets[r] = paths
			}
		}
	}
	switch c := st.Cmd.(type) {
	case nil:
		return env
	case *syntax.CallExpr:
		return t.call(c, env)
	case *syntax.BinaryCmd:
		x := t.statement(c.X, env)
		switch c.Op {
		case syntax.AndStmt, syntax.OrStmt:
			return either(x, t.statement(c.Y, x))
		}
		// Each side of a pipe may run in a subshell, and zsh runs the last in
		// this one.
		return either(env, t.statement(c.Y, env))
	case *syntax.Subshell:
		t.statements(c.Stmts, env)
		return env
	case *syntax.Block:
		return t.statements(c.Stmts, env)
	case *syntax.ForClause:
		return t.loop(c, env)
	}
	t.lost = true
	return env
}

func (t *tracker) call(c *syntax.CallExpr, env variables) variables {
	out := maps.Clone(env)
	for _, a := range c.Assigns {
		if a.Append || a.Naked || a.Array != nil || a.Index != nil || a.Name == nil || a.Name.Value == "IFS" && len(c.Args) == 0 {
			t.lost = true
			return env
		}
		name := a.Name.Value
		delete(out, name)
		// An assignment in front of a command may or may not outlast it.
		if len(c.Args) > 0 || !trackable.MatchString(name) || slices.Contains(zshSpecials, name) {
			continue
		}
		values, ok := expansions(a.Value, variables{})
		if ok && len(values) == 1 && values[0] != "" {
			out[name] = values
		}
	}
	if len(c.Args) == 0 {
		return out
	}
	name, ok := literal(c.Args[0])
	if !ok || slices.Contains(assigners, name) {
		t.lost = true
	}
	return out
}

func (t *tracker) loop(c *syntax.ForClause, env variables) variables {
	iter, ok := c.Loop.(*syntax.WordIter)
	if !ok || c.Select || len(iter.Items) == 0 || len(iter.Items) > maxValues {
		t.lost = true
		return env
	}
	// A later pass sees what an earlier one assigned, so the body may assign
	// nothing.
	for _, st := range c.Do {
		syntax.Walk(st, func(node syntax.Node) bool {
			switch node.(type) {
			case *syntax.Assign, *syntax.ForClause:
				t.lost = true
			}
			return !t.lost
		})
	}
	name := iter.Name.Value
	inside := maps.Clone(env)
	delete(inside, name)
	var items []string
	known := trackable.MatchString(name) && !slices.Contains(zshSpecials, name)
	for _, w := range iter.Items {
		values, ok := expansions(w, variables{})
		if !ok || len(values) != 1 || values[0] == "" {
			known = false
			break
		}
		items = append(items, values[0])
	}
	if known {
		inside[name] = items
	}
	t.statements(c.Do, inside)
	out := maps.Clone(env)
	delete(out, name)
	return out
}

// either is what the variables may hold when only one of two paths was taken.
func either(a, b variables) variables {
	out := variables{}
	for name, values := range a {
		other, ok := b[name]
		if !ok {
			continue
		}
		merged := slices.Concat(values, other)
		slices.Sort(merged)
		if merged = slices.Compact(merged); len(merged) <= maxValues {
			out[name] = merged
		}
	}
	return out
}

// expansions returns every string w can expand to, if that is knowable.
func expansions(w *syntax.Word, env variables) ([]string, bool) {
	if w == nil {
		return nil, false
	}
	out := []string{""}
	var add func([]syntax.WordPart) bool
	add = func(parts []syntax.WordPart) bool {
		for _, part := range parts {
			var values []string
			switch p := part.(type) {
			case *syntax.Lit:
				values = []string{p.Value}
			case *syntax.SglQuoted:
				if p.Dollar {
					return false
				}
				values = []string{p.Value}
			case *syntax.DblQuoted:
				if p.Dollar || !add(p.Parts) {
					return false
				}
				continue
			case *syntax.ParamExp:
				if !simple(p) || p.Param == nil {
					return false
				}
				if values = env[p.Param.Value]; values == nil {
					return false
				}
			default:
				return false
			}
			var next []string
			for _, head := range out {
				for _, v := range values {
					if !plain.MatchString(v) {
						return false
					}
					next = append(next, head+v)
				}
			}
			if out = next; len(out) > maxValues {
				return false
			}
		}
		return true
	}
	if !add(w.Parts) {
		return nil, false
	}
	return out, true
}

// literal is the text of a word with no expansions or escapes.
func literal(w *syntax.Word) (string, bool) {
	var b strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if strings.Contains(p.Value, `\`) {
				return "", false
			}
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			if p.Dollar {
				return "", false
			}
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, inner := range p.Parts {
				lit, ok := inner.(*syntax.Lit)
				if !ok || strings.Contains(lit.Value, `\`) {
					return "", false
				}
				b.WriteString(lit.Value)
			}
		default:
			return "", false
		}
	}
	return b.String(), true
}
