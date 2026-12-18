package policy

import (
	"runtime"
	"strings"
	"testing"
)

func TestRedirectionThroughVariables(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("paths and links are POSIX")
	}
	root, _ := repository(t)
	p := engine(t, root)
	allowed := []string{
		`out=out.txt; echo hi > "$out"`,
		`out=out.txt; echo hi > $out`,
		`out=out.txt; echo hi >> ${out}`,
		"out='out.txt'\necho hi > \"$out\"",
		`dir=sub; echo hi > "$dir/out.txt"`,
		`dir=sub name=x; echo hi > $dir/$name.txt`,
		`out=a.txt && echo hi > $out`,
		`out=a.txt; true && out=b.txt; echo hi > $out`,
		`out=a.txt; { echo hi; } > $out`,
		`for f in a b; do echo hi > $f.txt; done`,
		`for f in a b; do echo hi > "sub/$f"; done`,
	}
	denied := []string{
		// The value leaves the repository or reaches a protected file.
		`out=/etc/passwd; echo > $out`,
		`out=../x; echo > "$out"`,
		`d=..; echo > $d/x`,
		`d=escape; echo > $d/x`,
		`out=.claude/settings.json; echo > $out`,
		`d=.git; echo > $d/config`,
		`out=a; cd ..; echo > $out`,
		// One of several possible values does.
		`out=a; true && out=../x; echo > $out`,
		`out=a; false || out=/etc/x; echo > $out`,
		`for f in a ../x; do echo > $f; done`,
		// The variable may not have been assigned here.
		`echo > $out`,
		`echo > $out; out=a`,
		`true && out=a; echo > $out`,
		`(out=a); echo > $out`,
		`out=a & echo > $out`,
		`out=a | cat; echo > $out`,
		`out=a true; echo > $out`,
		`out=a; out=b true; echo > $out`,
		`out=a echo > $out`,
		`for f in a; do true; done; echo > $f`,
		// Something else may have changed it.
		`out=a; read out; echo > $out`,
		`out=a; 'read' out; echo > $out`,
		`out=a; \read out; echo > $out`,
		`out=a; r=read; $r out; echo > $out`,
		`out=a; command read out; echo > $out`,
		`out=a; printf -v out ../x; echo > $out`,
		`out=a; printf 'x%n' out; echo > $out`,
		`out=a; getln out; echo > $out`,
		`out=a; source env.sh; echo > $out`,
		`out=a; . env.sh; echo > $out`,
		`out=a; eval x; echo > $out`,
		`out=a; export out=../x; echo > $out`,
		`out=a; declare -n out=other; echo > $out`,
		`out=a; unset out; echo > $out`,
		`out=a; f() { out=../x; }; f; echo > $out`,
		`out=a; if true; then out=../x; fi; echo > $out`,
		`out=a; while true; do echo > $out; out=../x; done`,
		`out=a; for f in 1 2; do echo > $out; out=../x; done`,
		`out=a; out+=/../../x; echo > $out`,
		`out=(a ../x); echo > $out`,
		`out=a; echo ${out:=b}; echo > $out`,
		`out=1; echo $((out = 2)); echo > $out`,
		`out=a; (( out = 2 )); echo > $out`,
		`IFS=/; out=a/b; echo > $out`,
		// The value is not plain text.
		`out=$(echo ../x); echo > $out`,
		`out=$HOME/x; echo > $out`,
		`out=~/x; echo > $out`,
		`out='a b'; echo > $out`,
		`out='*'; echo > $out`,
		`out={a,../b}; echo > $out`,
		`out=; echo > $out/x`,
		`out=a; echo > ${out/a/..}`,
		`out=a; b=$out; echo > $b`,
		// zsh reads these differently from bash.
		`out=sub/deeper/x; echo > $out:h:h:h:h`,
		`out=sub; echo > $out[1]`,
		`path=a; echo > $path`,
		`status=a; echo > $status`,
		`out=a; print -v out ../x; echo > $out`,
		`out=a; setopt anything; echo > $out`,
		`PWD=a; echo > $PWD`,
	}
	for _, c := range allowed {
		if d := p.Decide(Request{Action: Run, Command: c}); !d.Allow {
			t.Errorf("denied %q: %s", c, d.Reason)
		}
	}
	for _, c := range denied {
		if d := p.Decide(Request{Action: Run, Command: c}); d.Allow {
			t.Errorf("allowed %q", c)
		}
	}
}

func TestUnknownWriteTargetIsNamed(t *testing.T) {
	root, _ := repository(t)
	p := engine(t, root)
	for command, want := range map[string]string{
		`echo > "$out"`:                        `the value of "$out" is not known`,
		`echo > sub/$name`:                     `the value of sub/$name is not known`,
		`echo > $(mktemp)`:                     `the value of $(mktemp) is not known`,
		`touch "$somewhere"`:                   `the value of "$somewhere" is not known`,
		`grep -rl x sub | xargs sed -i s/a/b/`: `list the files first, then run the command without xargs`,
	} {
		if d := p.Decide(Request{Action: Run, Command: command}); d.Allow || !strings.Contains(d.Reason, want) {
			t.Errorf("%q: got %+v, want a reason containing %s", command, d, want)
		}
	}
}
