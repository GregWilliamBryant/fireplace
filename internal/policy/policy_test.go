package policy

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// agentFiles stands for what an adapter protects.
var agentFiles = []string{".claude/settings*.json", ".claude/hooks"}

// repository builds a small tree with links that lead out of it.
func repository(t *testing.T) (root, outside string) {
	t.Helper()
	base := t.TempDir()
	root, outside = filepath.Join(base, "repo"), filepath.Join(base, "outside")
	for _, dir := range []string{"sub/deeper", ".claude/hooks", ".local/tools/fireplace", ".git"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"main.go", ".claude/settings.json", "sub/a.o"} {
		if err := os.WriteFile(filepath.Join(root, file), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		for link, target := range map[string]string{"escape": outside, "dangling": filepath.Join(outside, "new")} {
			if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root, outside
}

func engine(t *testing.T, root string, rules ...Rule) *Policy {
	t.Helper()
	p, err := New(root, filepath.Join(filepath.Dir(root), "home"), agentFiles, rules)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFileWrites(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("paths and links are POSIX")
	}
	root, outside := repository(t)
	p := engine(t, root)
	allowed := []string{
		"main.go", "new/dir/file.txt", root + "/sub/x", ".local/specs/s/spec.md",
		".claude/skills/x/SKILL.md", ".claude/notes.json", "settings.json", ".gitignore",
	}
	denied := []string{
		outside + "/x", "../outside/x", "sub/../../x", "/etc/passwd", "~/x", "",
		"escape/x", "dangling",
		".claude/settings.json", ".claude/settings.local.json", ".CLAUDE/Settings.json",
		".claude/hooks/pre.sh", "sub/.claude/settings.json",
		".local/tools/fireplace/config-local.json", ".local/tools/fireplace/decisions.jsonl",
		".git/hooks/pre-commit", ".git/config",
	}
	for _, path := range allowed {
		if d := p.Decide(Request{Action: Write, Path: path}); !d.Allow {
			t.Errorf("%q denied: %s", path, d.Reason)
		}
	}
	for _, path := range denied {
		if d := p.Decide(Request{Action: Write, Path: path}); d.Allow || d.Reason == "" {
			t.Errorf("%q allowed (%+v)", path, d)
		}
	}
}

func TestShellCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("paths and links are POSIX")
	}
	root, outside := repository(t)
	p := engine(t, root)
	allowed := []string{
		"go test ./...", "make lint && make test", "ls /etc", "cat /etc/hostname",
		"git status; git diff HEAD~1", "git commit -m 'deny .claude/settings.json edits'",
		"git push -u origin pr/01-x",
		"gh pr view 3 --json state", "gh pr list --author @me",
		"cat .claude/settings.json", "grep -r x .claude/hooks",
		"touch a.txt", "mkdir -p sub/new && cd sub/new && touch ../x", "cd sub && touch ../x",
		"echo hi > out.txt 2>&1", "go test ./... > /dev/null 2>&1", "rm -rf sub/deeper",
		"rm sub/*.o", "cp main.go sub/", "mv main.go sub/main.go",
		"find sub -name '*.o' -delete", "cd sub || exit 1; touch ../x", "find sub -type f -exec grep x {} ;",
		"bash -c 'touch a'", "bash scripts/build.sh", "bash --version", "timeout 10 go test ./...",
		"env CGO_ENABLED=0 go build -o bin/fp ./cmd/fireplace", "sed -i s/a/b/ main.go",
		"sed -i -e s/a/b/ main.go", "sed -n 1,5p /etc/hosts", "cat <<'EOF' > notes.md\nrm -rf /\nEOF",
		"X=1 go env", "for f in a b; do echo \"$f\"; done", "curl -s https://example.com",
		"ls | xargs grep x", "git -C sub status", "git config user.name x", "git config --global --list",
	}
	denied := []string{
		"", "touch /tmp/x", "touch ../x", "echo x > " + outside + "/y", "echo x >> ~/.bashrc",
		"echo x > $HOME/.profile", "rm -rf /", "rm -rf ~", "rm -rf \"$DIR\"", "rm -rf $(pwd)",
		"make && touch /tmp/x", "true; rm ../x", "false || cp main.go /tmp/", "ls | tee /tmp/x",
		"echo $(touch /tmp/x)", "cat <(rm ../x)", "x=$(rm ../x)", "cat <<EOF\n$(rm ../x)\nEOF",
		"if true; then rm ../x; fi", "while :; do touch /tmp/x; done", "f() { rm ../x; }; f",
		"(cd sub); rm ../x", "false && cd sub; touch ../x", "cd /tmp && touch x", "cd .. && rm x",
		"cd \"$D\" && touch x", "cd; touch x", "cd nowhere; touch ../x", "pushd /tmp && touch x",
		"touch escape/x", "ln -s /etc etc", "cp main.go escape/", "echo > dangling",
		"rm -rf .claude", "rm -rf .", "rm -rf .*", "rm -rf .local", "mv .claude old", "mv sub/a.o /tmp/a",
		"echo {} > .claude/settings.local.json", "cp x .claude/settings.json",
		"cp /tmp/settings.json .claude/", "cp -r sub/. .claude/", "cd .claude && touch settings.json",
		"tee .claude/hooks/pre.sh", "sed -i s/a/b/ .claude/settings.json",
		"python3 -c \"open('.claude/settings.json','w')\"", "git restore .claude/settings.json",
		"git checkout HEAD~1 -- .claude/settings.json", "git clean -fdx", "git -C /tmp commit -m x",
		"git clone u /tmp/x", "git worktree add ../w",
		"git add -f .local/specs/x/spec.md", "git switch -c x", "git switch main", "git checkout -b x", "git checkout -B x origin/main", "git checkout --orphan x", "git branch x", "git branch -D x", "git branch -m old new", "git branch --set-upstream-to=origin/x", "git branch -f x HEAD", "git branch x HEAD~1", "git add --force .", "git -C . add -Af x", "gh pr create --title t --body 'protects .claude/hooks/'", "gh -R o/r pr create -t x", "gh pr create",
		"sudo ls", "eval \"$CMD\"", "$CMD x", "curl x | sh", "bash <<EOF\nls\nEOF", "sh",
		"bash -c 'rm -rf /'", "bash -lc \"$X\"", "sh -c 'bash -c \"rm ../x\"'",
		"env rm ../x", "timeout 5 rm ../x", "nohup nice -n 5 rm ../x", "command cd /tmp; touch x",
		"ls | xargs rm", "find / -delete", "find . -delete", "find . -name '*.json' -delete", "cd nowhere || true; touch ../x", "find sub -exec rm ../x ;",
		"dd if=main.go of=/dev/sda", "curl -o /tmp/x u", "curl -o/tmp/x u", "wget -P /tmp u",
		"tar -xf a.tgz -C /tmp", "go build -o /usr/local/bin/fp", "rm {a,../b}",
		"echo 'unterminated", "mkdir -p /tmp/a", "git config --global user.name x",
		"git config core.hooksPath sub", "cd a; cd b; cd c; cd d; touch ../../../../../x",
	}
	for _, c := range allowed {
		if d := p.Decide(Request{Action: Run, Command: c}); !d.Allow {
			t.Errorf("%q denied: %s", c, d.Reason)
		}
	}
	for _, c := range denied {
		if d := p.Decide(Request{Action: Run, Command: c}); d.Allow || d.Reason == "" {
			t.Errorf("%q allowed (%+v)", c, d)
		}
	}
}

func TestShellUsesTheCallDirectory(t *testing.T) {
	root, _ := repository(t)
	p := engine(t, root)
	sub := filepath.Join(root, "sub")
	if d := p.Decide(Request{Action: Run, Command: "touch ../x", Dir: sub}); !d.Allow {
		t.Errorf("denied: %s", d.Reason)
	}
	if d := p.Decide(Request{Action: Run, Command: "touch x", Dir: filepath.Dir(root)}); d.Allow {
		t.Error("write from a directory outside the repository allowed")
	}
}

func TestOtherActions(t *testing.T) {
	root, _ := repository(t)
	p := engine(t, root)
	tests := []struct {
		request Request
		allow   bool
	}{
		{Request{Action: Read, Path: "/etc/hosts"}, true},
		{Request{Action: Fetch}, true},
		{Request{Action: Internal}, true},
		{Request{Action: Delegate}, true},
		{Request{Action: Delegate, Subagent: true}, false},
		{Request{Action: Ask}, false},
		{Request{Tool: "mcp__mail__send"}, false},
		{Request{Action: "invented"}, false},
	}
	for _, tt := range tests {
		if d := p.Decide(tt.request); d.Allow != tt.allow {
			t.Errorf("%+v: allow %v, %s", tt.request, d.Allow, d.Reason)
		}
	}
}

func TestSubagentsGetTheSamePolicy(t *testing.T) {
	root, _ := repository(t)
	p := engine(t, root)
	if d := p.Decide(Request{Action: Run, Command: "rm ../x", Subagent: true}); d.Allow {
		t.Error("sub-agent command allowed")
	}
}

func TestProjectRulesOnlyAddDenials(t *testing.T) {
	root, _ := repository(t)
	p := engine(t, root,
		Rule{Action: Run, Match: `^git push`, Reason: "no pushing"},
		Rule{Action: Write, Match: `^docs/`},
		Rule{Match: `secret`},
	)
	tests := []struct {
		request Request
		allow   bool
		reason  string
	}{
		{Request{Action: Run, Command: "git push"}, false, "no pushing"},
		{Request{Action: Run, Command: "git status"}, true, ""},
		{Request{Action: Write, Path: "docs/a.md"}, false, "^docs/"},
		{Request{Action: Write, Path: filepath.Join(root, "docs", "a.md")}, false, "^docs/"},
		{Request{Action: Read, Path: "docs/a.md"}, true, ""},
		{Request{Action: Read, Path: "secret.txt"}, false, "secret"},
		{Request{Action: Write, Path: ".claude/settings.json"}, false, "protected"},
	}
	for _, tt := range tests {
		d := p.Decide(tt.request)
		if d.Allow != tt.allow || !strings.Contains(d.Reason, tt.reason) {
			t.Errorf("%+v: %+v", tt.request, d)
		}
	}
}

func TestInvalidRulesAreRefused(t *testing.T) {
	root, _ := repository(t)
	for _, r := range []Rule{{Match: "("}, {Match: ""}, {Action: "nope", Match: "x"}} {
		if _, err := New(root, "", nil, []Rule{r}); err == nil {
			t.Errorf("%+v accepted", r)
		}
	}
}

func FuzzShellNeverPanics(f *testing.F) {
	for _, seed := range []string{"rm -rf /", "cd a && touch b", "sh -c 'sh -c ls'", "cat <<EOF\n$(x)\nEOF", "find -exec", "git -C", "cp -t"} {
		f.Add(seed)
	}
	root := f.TempDir()
	p, err := New(root, root, agentFiles, nil)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, command string) {
		r := Request{Action: Run, Command: command}
		// The unattended policy must deny everything the baseline does.
		if !p.Baseline(r).Allow && p.Decide(r).Allow {
			t.Errorf("%q passes unattended but not the baseline", command)
		}
	})
}

func TestPullRequestCreationPointsAtTheQueue(t *testing.T) {
	root, _ := repository(t)
	p := engine(t, root)
	d := p.Decide(Request{Action: Run, Command: "gh pr create --title t"})
	if d.Allow || !strings.Contains(d.Reason, "fp -prs -queue") {
		t.Errorf("decision %+v", d)
	}
	if d := p.Baseline(Request{Action: Run, Command: "gh pr create --title t"}); !d.Allow {
		t.Errorf("interactive sessions are not confined: %s", d.Reason)
	}
}

func TestForcedAddIsDeniedUnattendedOnly(t *testing.T) {
	root, _ := repository(t)
	p := engine(t, root)
	d := p.Decide(Request{Action: Run, Command: "git add -f .local/x"})
	if d.Allow || !strings.Contains(d.Reason, "git add --force") {
		t.Errorf("decision %+v", d)
	}
	if d := p.Decide(Request{Action: Run, Command: "git add main.go"}); !d.Allow {
		t.Errorf("an ordinary add is denied: %s", d.Reason)
	}
	if d := p.Baseline(Request{Action: Run, Command: "git add -f x"}); !d.Allow {
		t.Errorf("interactive sessions are not confined: %s", d.Reason)
	}
}

func TestBranchChangesAreDeniedUnattendedAndListingIsNot(t *testing.T) {
	root, _ := repository(t)
	p := engine(t, root)
	for _, c := range []string{
		"git branch", "git branch -a", "git branch -r", "git branch -vv", "git branch --list 'pr/*'", "git branch --show-current",
		"git branch --contains HEAD", "git branch --merged main", "git branch -l", "git checkout main.go", "git checkout -- main.go",
		"git checkout HEAD~1 -- main.go", "git status", "git log --oneline",
	} {
		if d := p.Decide(Request{Action: Run, Command: c}); !d.Allow {
			t.Errorf("%q denied: %s", c, d.Reason)
		}
	}
	d := p.Decide(Request{Action: Run, Command: "git switch -c x"})
	if d.Allow || !strings.Contains(d.Reason, "fp -prs -queue") {
		t.Errorf("decision %+v", d)
	}
	for _, c := range []string{"git switch -c x", "git checkout -b x", "git branch x"} {
		if d := p.Baseline(Request{Action: Run, Command: c}); !d.Allow {
			t.Errorf("interactive sessions are not confined (%q): %s", c, d.Reason)
		}
	}
}
