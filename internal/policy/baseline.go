package policy

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// The baseline is what is denied to any session, attended or not. The
// unattended policy applies it too, before its own stricter limits, so the two
// cannot disagree. It denies only what it can positively identify.

// DeniedCommands are commands, as leading words, that the baseline always
// denies. An adapter may also express them in an agent's own rule language. A
// word ending in "*" stands for any word that starts with what precedes it.
var DeniedCommands = [][]string{
	{"sudo"},
	{"doas"},
	{"mkfs"},
	{"git", "push", "--force"},
	{"git", "push", "-f"},
	{"git", "reset", "--hard"},
	{"chmod", "-R", "777"},
	{"aws", "cloudformation", "delete-stack"},
	{"aws", "s3", "rb"},
	{"aws", "iam", "delete-*"},
	{"aws", "configure", "get"},
	{"cdk", "destroy"},
	{"kubectl", "delete", "namespace", "kube-system"},
	{"docker", "run", "--privileged"},
	{"docker", "system", "prune", "-a", "--volumes"},
	{"docker", "volume", "prune"},
}

// ProtectedBranches may not be pushed to.
var ProtectedBranches = []string{"main", "master"}

// Credential is a file or directory in the home directory that holds secrets.
type Credential struct {
	Path      string // relative to the home directory, slash separated
	Directory bool
}

var Credentials = []Credential{
	{".ssh", true}, {".aws", true}, {".gnupg", true}, {".kube", true}, {".config/gh", true},
	{".git-credentials", false}, {".netrc", false}, {".npmrc", false}, {".docker/config.json", false},
}

// credentialCommands would disclose, copy, change or remove a credential file
// named to them.
var credentialCommands = []string{"cat", "head", "tail", "less", "more", "grep", "rg", "sed", "awk", "base64", "xxd",
	"od", "strings", "cp", "mv", "scp", "rsync", "tar", "zip", "tee", "rm", "shred", "truncate"}

// gitValued are git's global options that take a separate value.
var gitValued = []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env", "--attr-source",
	"--super-prefix"}

var systemDirs = []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64", "/libx32", "/opt", "/proc",
	"/root", "/run", "/sbin", "/srv", "/sys", "/usr", "/var", "/home", "/mnt", "/media",
	"/applications", "/library", "/system", "/users", "/volumes", "/private", "/private/etc", "/private/var"}

var windowsSystemDirs = []string{"/windows", "/program files", "/program files (x86)", "/programdata", "/users"}

// Baseline decides a request by the shared checks and configured rules alone,
// without confining it to the repository.
func (p *Policy) Baseline(r Request) Decision {
	switch r.Action {
	case Read, Write:
		if r.Path != "" {
			if d := p.secret(p.absolute(r.Path, p.directory(r)), r.Path); !d.Allow {
				return d
			}
		}
	case Run:
		if d := p.command(r, false); !d.Allow {
			return d
		}
	}
	return p.configured(r)
}

// secret denies access to a resolved path holding credentials.
func (p *Policy) secret(target, named string) Decision {
	if p.home == "" {
		return allow()
	}
	name := strings.ToLower(filepath.ToSlash(target))
	for _, c := range Credentials {
		held := strings.ToLower(filepath.ToSlash(resolve(filepath.Join(p.home, c.Path))))
		if name == held || strings.HasPrefix(name, held+"/") {
			return deny(RuleCredentialAccess, "%s holds credentials (~/%s), which an agent may not read or change", named, c.Path)
		}
	}
	return allow()
}

// forbidden applies the baseline to one simple command.
func (s *shell) forbidden(name string, args []word, at dirs) {
	switch {
	case name == "sudo" || name == "doas":
		s.forbid(RulePrivilege, "%s is not available to an agent", name)
	case name == "mkfs" || strings.HasPrefix(name, "mkfs."):
		s.forbid(RuleDiskFormat, "%s formats a file system", name)
	case name == "dd":
		for _, a := range args {
			if to, ok := strings.CutPrefix(a.text, "of="); ok && strings.HasPrefix(to, "/dev/") && !slices.Contains(devices, to) {
				s.forbid(RuleDiskOverwrite, "dd would overwrite the device %s", to)
			}
		}
	case name == "rm":
		if hasFlag(args, 'r', "--recursive") || hasFlag(args, 'R', "") {
			s.deletion(operandsOf(args, ""), at)
		}
	case name == "find":
		if slices.ContainsFunc(args, func(a word) bool { return a.text == "-delete" }) {
			s.deletion(findRoots(args), at)
		}
	case name == "git":
		s.forbiddenGit(args, at)
	case name == "chmod":
		s.forbiddenChmod(args)
	case name == "docker" || name == "podman":
		s.forbiddenDocker(name, args)
	case name == "tee":
		for _, a := range operandsOf(args, "") {
			s.disk(a)
		}
	case name == "gh":
		s.forbiddenGH(args)
	case name == "aws" || name == "cdk" || name == "kubectl":
		s.forbiddenCloud(name, args)
	}
	for _, a := range transferred(name, args) {
		if a.known {
			s.credential(a, at)
		}
	}
	if slices.Contains(credentialCommands, name) {
		for _, a := range operandsOf(args, "") {
			if a.known {
				s.credential(a, at)
			}
		}
	}
}

// transferred returns the files that curl or wget is told to send or write.
func transferred(name string, args []word) []word {
	var options []string
	switch name {
	case "curl":
		options = []string{"-T", "--upload-file", "-o", "--output"}
	case "wget":
		options = []string{"-O", "--output-document", "--post-file", "--body-file"}
	default:
		return nil
	}
	var files []word
	for i, a := range args {
		if w, ok := optionValue(args[i:min(i+2, len(args))], options...); ok {
			files = append(files, w)
		}
		// A short option at the end of a cluster, as in "-sT file".
		if len(a.text) > 2 && a.text[0] == '-' && a.text[1] != '-' && i+1 < len(args) &&
			slices.Contains(options, "-"+a.text[len(a.text)-1:]) {
			files = append(files, args[i+1])
		}
		if name != "curl" {
			continue
		}
		// curl reads the file named after "@" in data, and after "=<" in forms.
		from := strings.Index(a.text, "@")
		if form := strings.Index(a.text, "=<"); form >= 0 {
			from = form + 1
		}
		if from >= 0 {
			file, _, _ := strings.Cut(a.text[from+1:], ";")
			files = append(files, word{text: file, known: a.known, glob: a.glob})
		}
	}
	return files
}

// credential denies using a credential file from the shell.
func (s *shell) credential(w word, at dirs) {
	for dir := range at {
		if dir != "" || filepath.IsAbs(w.text) || strings.HasPrefix(w.text, "~") {
			s.reject(s.policy.secret(s.policy.absolute(w.text, dir), w.text))
		}
	}
}

// deletion denies recursive removal of a root, home or system directory.
func (s *shell) deletion(targets []word, at dirs) {
	for _, w := range targets {
		if !w.known || w.text == "" {
			continue // cannot be identified
		}
		text := w.text
		// "dir/*" empties dir, so dir is what is being deleted.
		for w.glob && strings.Trim(filepath.Base(text), "*.?") == "" && strings.Contains(filepath.Base(text), "*") {
			text = filepath.Dir(text)
		}
		for dir := range at {
			if dir == "" && !filepath.IsAbs(text) && !strings.HasPrefix(text, "~") {
				continue
			}
			for _, name := range s.policy.removed(text, dir) {
				if why := s.policy.vital(name); why != "" {
					s.forbid(RuleRecursiveDelete, "deleting %s recursively would destroy %s", w.text, why)
					return
				}
			}
		}
	}
}

// removed names what deleting text from dir could remove. A symlink given
// without a trailing slash is removed itself, not what it points to.
func (p *Policy) removed(text, dir string) []string {
	contents := strings.HasSuffix(text, "/")
	if text == "~" || strings.HasPrefix(text, "~/") {
		text = p.home + text[1:]
	}
	if runtime.GOOS == "windows" {
		text = fromPosix(text)
	}
	if !filepath.IsAbs(text) && !strings.HasPrefix(text, "/") {
		text = filepath.Join(dir, text)
	}
	text = filepath.Clean(text)
	followed := filepath.Join(resolve(filepath.Dir(text)), filepath.Base(text))
	if contents {
		followed = resolve(text)
	}
	names := []string{text, followed}
	// Only the last element is expanded, which keeps the search small.
	if !strings.ContainsAny(filepath.Dir(text), "*?[") && strings.ContainsAny(filepath.Base(text), "*?[") {
		found, _ := filepath.Glob(text)
		names = append(names, found...)
	}
	return names
}

// vital says what makes a directory too important to delete, or is empty.
func (p *Policy) vital(name string) string {
	if filepath.Dir(name) == name {
		return "the file system root"
	}
	if p.home != "" && holds(name, resolve(p.home)) {
		return "the home directory"
	}
	if rel, ok := p.within(name); ok {
		if rel != "." {
			return ""
		}
	} else if holds(name, p.root) {
		return "the directory holding the repository"
	}
	slashed := strings.ToLower(filepath.ToSlash(name[len(filepath.VolumeName(name)):]))
	system := systemDirs
	if runtime.GOOS == "windows" {
		system = windowsSystemDirs
	}
	parent := slashed[:max(strings.LastIndex(slashed, "/"), 0)]
	if slices.Contains(system, slashed) || slices.Contains(system, parent) {
		return "a system directory"
	}
	return ""
}

// holds reports whether dir is name or one of its ancestors.
func holds(dir, name string) bool {
	rel, err := filepath.Rel(dir, name)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func findRoots(args []word) []word {
	var roots []word
	for _, a := range args {
		if a.text == "-H" || a.text == "-L" || a.text == "-P" {
			continue
		}
		if strings.HasPrefix(a.text, "-") || a.text == "(" || a.text == "!" {
			break
		}
		roots = append(roots, a)
	}
	if len(roots) == 0 {
		roots = []word{{text: ".", known: true}}
	}
	return roots
}

// splitGit separates git's global options from the subcommand and what follows.
func splitGit(args []word) (global, rest []word) {
	i := 0
	for i < len(args) && strings.HasPrefix(args[i].text, "-") {
		if slices.Contains(gitValued, args[i].text) {
			i++
		}
		i++
	}
	i = min(i, len(args))
	return args[:i], args[i:]
}

// gitDirs follows the -C options among git's global options.
func (s *shell) gitDirs(global []word, at dirs) dirs {
	for i := 0; i+1 < len(global); i++ {
		if !slices.Contains(gitValued, global[i].text) {
			continue
		}
		if global[i].text == "-C" {
			at, _ = s.changeDirectory(global[i+1:i+2], at)
		}
		i++
	}
	return at
}

func (s *shell) forbiddenGit(args []word, at dirs) {
	global, args := splitGit(args)
	at = s.gitDirs(global, at)
	if len(args) == 0 {
		return
	}
	sub, rest := args[0].text, args[1:]
	switch sub {
	case "add":
		if hasFlag(rest, 'f', "--force") {
			s.deny(RuleGitAddForce, "git add --force stages files the repository ignores, such as .local; add the file normally or leave it untracked")
		}
	case "reset":
		if hasFlag(rest, 0, "--hard") {
			s.forbid(RuleGitResetHard, "git reset --hard discards uncommitted work; use git stash or a new branch")
		}
	case "switch", "checkout":
		if sub == "switch" || hasFlag(rest, 'b', "") || hasFlag(rest, 'B', "") || hasFlag(rest, 0, "--orphan") {
			s.deny(RuleGitBranchChange, branchOwned)
		}
		// Remember where a later push in the same command would push from.
		if w, ok := optionValue(rest, "-b", "-B", "-c", "-C"); ok {
			s.branch = w.text
		} else if operands := operandsOf(rest, ""); len(operands) == 1 &&
			(sub == "switch" || slices.Contains(ProtectedBranches, operands[0].text)) {
			s.branch = operands[0].text
		}
	case "branch":
		s.forbiddenBranch(rest)
	case "push":
		s.push(rest, at)
	}
}

const branchOwned = "fp creates and switches the branches of an unattended run; work on the branch you are on and queue it with `fp -prs -queue`"

// forbiddenBranch denies creating, moving, copying, deleting or re-pointing a
// branch. Listing them is not touched.
func (s *shell) forbiddenBranch(args []word) {
	changes := hasFlag(args, 'd', "--delete") || hasFlag(args, 'D', "") || hasFlag(args, 'm', "--move") ||
		hasFlag(args, 'M', "") || hasFlag(args, 'c', "--copy") || hasFlag(args, 'C', "") ||
		hasFlag(args, 'f', "--force") || hasFlag(args, 'u', "--set-upstream-to") ||
		hasFlag(args, 0, "--unset-upstream") || hasFlag(args, 0, "--edit-description")
	listing := hasFlag(args, 'l', "--list") || hasFlag(args, 'a', "--all") || hasFlag(args, 'r', "--remotes") ||
		hasFlag(args, 'v', "--verbose") || hasFlag(args, 0, "--show-current") || hasFlag(args, 0, "--contains") ||
		hasFlag(args, 0, "--no-contains") || hasFlag(args, 0, "--merged") || hasFlag(args, 0, "--no-merged") ||
		hasFlag(args, 0, "--points-at")
	operands := operandsOf(args, "--contains --no-contains --merged --no-merged --points-at --format --sort --abbrev")
	if changes || (len(operands) > 0 && !listing) {
		s.deny(RuleGitBranchChange, branchOwned)
	}
}

func (s *shell) push(args []word, at dirs) {
	switch {
	case hasFlag(args, 'f', "--force"):
		s.forbid(RuleGitForcePush, "force pushing rewrites shared history")
	case hasFlag(args, 0, "--all"), hasFlag(args, 0, "--mirror"), hasFlag(args, 0, "--branches"):
		s.forbid(RuleGitPushAll, "this pushes every branch, including %s", strings.Join(ProtectedBranches, " and "))
	}
	operands := operandsOf(args, "-o --push-option --receive-pack --exec --repo")
	if _, named := optionValue(args, "--repo"); !named && len(operands) > 0 {
		operands = operands[1:] // the remote
	}
	if len(operands) == 0 {
		if !hasFlag(args, 0, "--tags") {
			s.pushCurrent(at)
		}
		return
	}
	for _, ref := range operands {
		if !ref.known {
			s.deny(RuleGitPushTargetUnknown, "cannot tell which branch %q pushes to; name it literally", ref.text)
			continue
		}
		text, forced := strings.CutPrefix(ref.text, "+")
		if forced {
			s.forbid(RuleGitForcePush, "force pushing rewrites shared history")
		}
		source, destination, mapped := strings.Cut(text, ":")
		if !mapped {
			destination = source
		}
		switch {
		case destination == "HEAD" || destination == "@":
			s.pushCurrent(at)
		case mapped && destination == "" && source == "", strings.Contains(destination, "*"):
			s.forbid(RuleGitPushProtected, "%s can push to %s", ref.text, strings.Join(ProtectedBranches, " or "))
		default:
			s.pushTo(destination)
		}
	}
}

func (s *shell) pushTo(branch string) {
	name := strings.TrimPrefix(strings.TrimPrefix(branch, "refs/"), "heads/")
	if slices.Contains(ProtectedBranches, name) {
		s.forbid(RuleGitPushProtected, "pushing to %s is not allowed; push another branch and open a pull request", name)
	}
}

// pushCurrent checks a push that takes its branch from the checkout.
func (s *shell) pushCurrent(at dirs) {
	if s.branch != "" {
		s.pushTo(s.branch)
		return
	}
	for dir := range at {
		if dir != "" {
			s.pushTo(currentBranch(dir))
		}
	}
}

// currentBranch reads the checked out branch without running git.
func currentBranch(dir string) string {
	for {
		git := filepath.Join(dir, ".git")
		if info, err := os.Stat(git); err == nil {
			if !info.IsDir() { // a worktree or submodule points elsewhere
				data, err := os.ReadFile(git)
				if err != nil {
					return ""
				}
				git = strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir:"))
				if !filepath.IsAbs(git) {
					git = filepath.Join(dir, git)
				}
			}
			head, err := os.ReadFile(filepath.Join(git, "HEAD"))
			if err != nil {
				return ""
			}
			branch, ok := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/")
			if !ok {
				return ""
			}
			return branch
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

const unseenDownload = "running a download runs code nobody has checked; save it and read it first"

// downloads reports whether anything in node runs curl or wget.
func downloads(node syntax.Node) bool {
	found := false
	syntax.Walk(node, func(n syntax.Node) bool {
		if c, ok := n.(*syntax.CallExpr); ok && len(c.Args) > 0 {
			name := baseName(c.Args[0].Lit())
			found = found || name == "curl" || name == "wget"
		}
		return true
	})
	return found
}

// runsDownload denies a download used as a program, as in "bash <(curl ...)".
// A download that is only an argument to a script is not run.
func (s *shell) runsDownload(name string, args []word) {
	var programs []word
	switch {
	case name == "eval":
		programs = args
	case name == "source" || name == "." || slices.Contains(shells, name):
		programs = operandsOf(args, "-o -O")
		programs = programs[:min(1, len(programs))]
	}
	if slices.ContainsFunc(programs, func(w word) bool { return w.downloaded }) {
		s.forbid(RuleUnseenDownload, unseenDownload)
	}
}

// downloadToShell reports "curl ... | sh", which runs code nobody has seen.
func (s *shell) downloadToShell(pipe *syntax.BinaryCmd) bool {
	if !downloads(pipe.X) || pipe.Y == nil {
		return false
	}
	c, ok := pipe.Y.Cmd.(*syntax.CallExpr)
	if !ok || len(c.Args) == 0 || !slices.Contains(shells, baseName(c.Args[0].Lit())) {
		return false
	}
	words := make([]word, 0, len(c.Args)-1)
	for _, a := range c.Args[1:] {
		words = append(words, s.word(a))
	}
	return len(operandsOf(words, "-o -O")) == 0 || hasFlag(words, 's', "")
}

// baseName is the base name of a command as written.
func baseName(command string) string { return filepath.Base(filepath.ToSlash(command)) }

// forbiddenGH denies opening a pull request: fp raises queued ones when its
// rules allow.
func (s *shell) forbiddenGH(args []word) {
	operands := operandsOf(args, "-R --repo --hostname")
	if len(operands) >= 2 && operands[0].text == "pr" && operands[1].text == "create" {
		s.deny(RulePullRequestCreate, "gh pr create is not available to an unattended run; queue the branch with `fp -prs -queue -title <title> -spec <name>` and fp raises it when its rules allow")
	}
}
