package policy

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"strings"
	"testing"
)

func sourceFiles(t *testing.T) []*ast.File {
	t.Helper()
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", func(i fs.FileInfo) bool {
		return !strings.HasSuffix(i.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, p := range pkgs {
		for _, f := range p.Files {
			files = append(files, f)
		}
	}
	return files
}

// Every denial names a rule that has a risk level, so danger records can
// always be classified.
func TestEveryDenialHasRuleAndRisk(t *testing.T) {
	declared := map[string]RuleID{}
	calls := 0
	for _, f := range sourceFiles(t) {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				for i, name := range n.Names {
					if id, ok := n.Type.(*ast.Ident); ok && id.Name == "RuleID" {
						lit := n.Values[i].(*ast.BasicLit)
						declared[name.Name] = RuleID(strings.Trim(lit.Value, `"`))
					}
				}
			case *ast.CallExpr:
				name := ""
				switch fn := n.Fun.(type) {
				case *ast.Ident:
					name = fn.Name
				case *ast.SelectorExpr:
					name = fn.Sel.Name
				}
				if name != "deny" && name != "forbid" {
					return true
				}
				if len(n.Args) == 0 {
					return true
				}
				calls++
				arg, ok := n.Args[0].(*ast.Ident)
				if !ok || !strings.HasPrefix(arg.Name, "Rule") {
					// Forwarding wrappers pass their own parameter.
					if ok && arg.Name == "rule" {
						return true
					}
					t.Errorf("%s call at %v does not name a Rule constant", name, n.Pos())
				}
			}
			return true
		})
	}
	if calls == 0 {
		t.Fatal("found no denial calls")
	}
	for name, id := range declared {
		if risks[id] == "" {
			t.Errorf("%s (%q) has no risk level", name, id)
		}
	}
	for id, risk := range risks {
		switch risk {
		case Critical, High, Low:
		default:
			t.Errorf("%q has invalid risk %q", id, risk)
		}
	}
	if len(declared) != len(risks) {
		t.Errorf("%d rules declared, %d graded", len(declared), len(risks))
	}
}

func TestDenialsCarryRuleAndRisk(t *testing.T) {
	d := deny(RuleGitForcePush, "x %d", 1)
	if d.Allow || d.Rule != RuleGitForcePush || d.Risk != Critical || d.Reason != "x 1" {
		t.Errorf("unexpected decision %+v", d)
	}
	if a := allow(); a.Rule != "" || a.Risk != "" {
		t.Errorf("allow carries a rule: %+v", a)
	}
}
