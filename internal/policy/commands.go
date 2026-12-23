package policy

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// wrappers run the command given in their arguments; the value lists their
// options that take a separate value.
var wrappers = map[string]string{
	"env": "-u -C --unset --chdir", "nohup": "", "time": "-o -f", "nice": "-n",
	"timeout": "-s -k --signal --kill-after", "stdbuf": "-i -o -e", "command": "",
	"builtin": "", "exec": "-a", "setsid": "", "ionice": "-c -n -p",
	"xargs": "-I -n -P -d -E -L -s -a",
}

var shells = []string{"sh", "bash", "zsh", "dash", "ksh"}

// readers only report on their arguments, so may mention protected files.
var readers = []string{"cat", "ls", "grep", "rg", "head", "tail", "less", "wc", "diff", "stat", "file",
	"echo", "printf", "test", "[", "jq", "gh", "find", "cd"}

var gitReaders = []string{"log", "diff", "show", "status", "add", "commit", "blame", "grep", "ls-files", "push"}

// run checks one simple command. standalone is false when something is
// redirected into it.
func (s *shell) run(words []word, standalone bool, at dirs) (succeeded, after dirs) {
	if !words[0].known || words[0].glob {
		s.deny(RuleCommandUnresolved, "cannot tell which command %q runs; write its name literally", words[0].text)
		return at, at
	}
	name := strings.TrimSuffix(path.Base(filepath.ToSlash(words[0].text)), ".exe")
	args := words[1:]
	s.forbidden(name, args, at)
	s.runsDownload(name, args)
	s.mention(name, args)

	if valued, ok := wrappers[name]; ok {
		return s.wrapper(name, valued, args, at)
	}
	switch {
	case name == "cd" || name == "pushd":
		return s.changeDirectory(args, at)
	case name == "popd":
		return dirs{"": true}, dirs{"": true}
	case name == "sudo" || name == "doas" || name == "su":
		s.deny(RuleCommandUnavailable, "%s is not available to an unattended run", name)
		s.wrapper(name, "-u -g -h -p -C -D -r -t -U", args, at)
	case name == "eval":
		s.deny(RuleEvalUnchecked, "eval runs text that cannot be checked; run the command directly")
		s.evaluate(args, at)
	case slices.Contains(shells, name):
		s.subshell(name, args, standalone, at)
	default:
		s.writes(name, args, at)
	}
	return at, at
}

func (s *shell) mention(name string, args []word) {
	if slices.Contains(readers, name) {
		return
	}
	if name == "git" {
		if _, rest := splitGit(args); len(rest) > 0 && slices.Contains(gitReaders, rest[0].text) {
			return
		}
	}
	for _, a := range args {
		text := strings.ToLower(filepath.ToSlash(a.text))
		for _, m := range s.policy.mentions {
			if strings.Contains(text, m) {
				s.deny(RuleGovernedMention, "%s mentions %s, which an unattended run may only read (with cat, grep, ls or git)", name, m)
				return
			}
		}
	}
}

func (s *shell) wrapper(name, valued string, args []word, at dirs) (succeeded, after dirs) {
	i := 0
	for ; i < len(args); i++ {
		a := args[i].text
		if a == "--" {
			i++
			break
		}
		if strings.HasPrefix(a, "-") {
			if slices.Contains(strings.Fields(valued), a) {
				i++
			}
			continue
		}
		if name == "env" && strings.Contains(a, "=") {
			continue
		}
		break
	}
	if name == "timeout" {
		i++ // the duration
	}
	if i >= len(args) {
		return at, at
	}
	if (name == "env" || name == "xargs") && (hasFlag(args[:i], 'C', "--chdir") || hasFlag(args[:i], 'S', "--split-string")) {
		s.deny(RuleOptionUnchecked, "%s with this option cannot be checked; run the command directly", name)
		return at, at
	}
	inner := slices.Clone(args[i:])
	if name == "xargs" {
		// Further arguments arrive on standard input and cannot be known.
		inner = append(inner, word{text: fromXargs})
	}
	succeeded, after = s.run(inner, true, at)
	if name == "command" || name == "builtin" {
		return succeeded, after
	}
	return at, at
}

// evaluate checks the text given to eval as far as it is written out.
func (s *shell) evaluate(args []word, at dirs) {
	text := make([]string, len(args))
	for i, a := range args {
		if !a.known {
			return
		}
		text[i] = a.text
	}
	s.depth++
	s.script(strings.Join(text, " "), at)
	s.depth--
}

// subshell checks "sh -c"; a shell reading its program from a pipe or here
// document cannot be checked.
func (s *shell) subshell(name string, args []word, standalone bool, at dirs) {
	for i, a := range args {
		if a.text != "--" && strings.HasPrefix(a.text, "-") && !strings.HasPrefix(a.text, "--") && strings.Contains(a.text, "c") {
			if i+1 >= len(args) || !args[i+1].known {
				s.deny(RuleInlineProgramUnchecked, "the program given to %s -c cannot be checked; run the commands directly", name)
				return
			}
			s.depth++
			s.script(args[i+1].text, at)
			s.depth--
			return
		}
	}
	if len(operandsOf(args, "-o -O")) == 0 && !hasFlag(args, 0, "--version") || !standalone && hasFlag(args, 's', "") {
		s.deny(RuleStdinProgramUnchecked, "%s reading its program from input cannot be checked; run the commands directly", name)
	}
}

func (s *shell) each(targets []word, at dirs, destructive bool) {
	for _, w := range targets {
		s.target(w, at, destructive)
	}
}

// writes applies what is known about the files common commands change.
func (s *shell) writes(name string, args []word, at dirs) {
	switch name {
	case "rm", "rmdir", "unlink", "shred":
		s.each(operandsOf(args, ""), at, true)
	case "mv":
		operands := operandsOf(args, "-t --target-directory -S --suffix")
		s.each(operands, at, true)
		s.destination(args, operands, at)
	case "touch", "mkdir", "mkfifo", "tee":
		s.each(operandsOf(args, "-m --mode -r -d -t"), at, false)
	case "truncate":
		s.each(operandsOf(args, "-s --size -r --reference"), at, false)
	case "chmod", "chown", "chgrp":
		if operands := operandsOf(args, ""); len(operands) > 1 {
			s.each(operands[1:], at, hasFlag(args, 'R', "--recursive"))
		}
	case "cp", "install", "rsync", "scp":
		operands := operandsOf(args, "-t --target-directory -S --suffix -m --mode -o -g -e --exclude --include")
		s.destination(args, operands, at)
		if name == "rsync" && hasFlag(args, 0, "--remove-source-files") {
			s.each(operands, at, true)
		}
	case "ln":
		// Both ends: a link to outside is a way to write outside.
		operands := operandsOf(args, "-t --target-directory -S --suffix")
		s.each(operands, at, false)
		s.destination(args, operands, at)
	case "dd":
		for _, a := range args {
			if value, ok := strings.CutPrefix(a.text, "of="); ok {
				s.target(word{text: value, known: a.known, glob: a.glob}, at, false)
			}
		}
	case "sed":
		if hasFlag(args, 'i', "--in-place") {
			operands := operandsOf(args, "-e -f --expression --file")
			if _, ok := optionValue(args, "-e", "-f", "--expression", "--file"); !ok && len(operands) > 0 {
				operands = operands[1:]
			}
			s.each(operands, at, false)
		}
	case "curl":
		if w, ok := optionValue(args, "-o", "--output"); ok && w.text != "-" {
			s.target(w, at, false)
		}
	case "wget":
		if w, ok := optionValue(args, "-O", "--output-document", "-P", "--directory-prefix"); ok && w.text != "-" {
			s.target(w, at, false)
		}
	case "tar":
		if w, ok := optionValue(args, "-C", "--directory"); ok {
			s.target(w, at, false)
		}
		if w, ok := optionValue(args, "-f", "--file"); ok && hasFlag(args, 'c', "--create") && w.text != "-" {
			s.target(w, at, false)
		}
	case "unzip":
		if w, ok := optionValue(args, "-d"); ok {
			s.target(w, at, false)
		}
	case "go", "gcc", "cc", "sort":
		if w, ok := optionValue(args, "-o"); ok {
			s.target(w, at, false)
		}
	case "find":
		s.find(args, at)
	case "git":
		s.git(args, at)
	}
}

// destination checks where cp-like commands put things, including the names
// they create inside an existing directory.
func (s *shell) destination(args, operands []word, at dirs) {
	dest, explicit := optionValue(args, "-t", "--target-directory")
	sources := operands
	if !explicit {
		if len(operands) < 2 {
			return
		}
		dest, sources = operands[len(operands)-1], operands[:len(operands)-1]
	}
	recursive := hasFlag(args, 'r', "--recursive") || hasFlag(args, 'R', "") || hasFlag(args, 'a', "--archive")
	s.target(dest, at, false)
	if !dest.known || dest.glob {
		return
	}
	for dir := range at {
		info, err := os.Stat(s.policy.absolute(dest.text, dir))
		if err != nil || !info.IsDir() {
			continue
		}
		for _, src := range sources {
			if !src.known {
				continue // the destination itself has been checked
			}
			into := word{text: path.Join(filepath.ToSlash(dest.text), path.Base(filepath.ToSlash(src.text))), known: true, glob: src.glob}
			// A trailing "/." or "/" copies a directory's contents into dest.
			if strings.HasSuffix(src.text, "/.") || strings.HasSuffix(src.text, "/") {
				into = dest
			}
			s.target(into, dirs{dir: true}, recursive)
		}
	}
}

func (s *shell) find(args []word, at dirs) {
	roots := findRoots(args)
	for i, a := range args {
		switch a.text {
		case "-delete":
			s.each(roots, at, true)
		case "-fprint", "-fprint0", "-fprintf", "-fls":
			if i+1 < len(args) {
				s.target(args[i+1], at, false)
			}
		case "-exec", "-execdir", "-ok", "-okdir":
			var inner []word
			for _, b := range args[i+1:] {
				if b.text == ";" || b.text == "+" {
					break
				}
				if b.text == "{}" {
					inner = append(inner, roots...)
					continue
				}
				inner = append(inner, b)
			}
			if len(inner) > maxWords {
				s.deny(RuleFindExecUnchecked, "find -exec builds too many arguments to check")
			} else if len(inner) > 0 {
				s.run(inner, true, at)
			}
		}
	}
}

func (s *shell) git(all []word, at dirs) {
	global, args := splitGit(all)
	dir := s.gitDirs(global, at)
	if len(args) == 0 {
		return
	}
	sub, rest := args[0].text, args[1:]
	for _, option := range []string{"--git-dir", "--work-tree"} {
		if w, ok := optionValue(all, option); ok {
			s.target(w, dir, false)
		}
	}
	if !slices.Contains([]string{"log", "diff", "show", "status", "blame", "grep", "ls-files", "rev-parse"}, sub) {
		s.target(word{text: ".", known: true}, dir, false) // the repository acted on
	}
	switch sub {
	case "config":
		reading := hasFlag(rest, 'l', "--list") || hasFlag(rest, 0, "--get") || hasFlag(rest, 0, "--get-all")
		for _, a := range rest {
			switch {
			case reading:
			case a.text == "--global" || a.text == "--system":
				s.deny(RuleGitConfigOutside, "git config %s writes outside the repository", a.text)
			case strings.EqualFold(a.text, "core.hooksPath"):
				s.deny(RuleGitHooksPath, "changing core.hooksPath changes what governs this run")
			}
		}
	case "rm", "mv", "restore", "checkout":
		for _, w := range operandsOf(rest, "-b -B -s --source") {
			if w.text != "." {
				s.target(w, dir, sub == "rm" || sub == "mv")
			}
		}
	case "clean":
		if hasFlag(rest, 'x', "") || hasFlag(rest, 'X', "") {
			s.deny(RuleGitCleanIgnored, "git clean -x would delete ignored files, including fp's config and logs")
		}
	case "clone", "init":
		if operands := operandsOf(rest, "-b --branch --depth -o --origin"); len(operands) > 0 && (sub == "init" || len(operands) > 1) {
			s.target(operands[len(operands)-1], dir, false)
		}
	case "worktree":
		if operands := operandsOf(rest, "-b -B"); len(operands) > 1 && operands[0].text == "add" {
			s.target(operands[1], dir, false)
		}
	}
}
