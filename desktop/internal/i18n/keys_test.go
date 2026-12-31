package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// goSection matches a string that can only be a catalog key: one in a section
// whose texts Go code names. A constant holding a key, or a table of them, is
// found this way as well as a call of T.
var goSection = regexp.MustCompile(`^(errors|results|skipped|sensitive|formats|noPreview|tray)\.[A-Za-z0-9]+(\.[A-Za-z0-9]+)*$`)

// goOnly are the sections only Go code uses, where a key nobody names is a
// text nobody can see. The rest are shared with the UI's own code.
var goOnly = regexp.MustCompile(`^(errors|results|skipped|sensitive|formats|noPreview|tray|filters\.detectors|filters\.importDialog\.change)\.`)

// uiOwned are the keys in those sections that the UI names itself.
var uiOwned = map[string]bool{
	"errors.serviceAnswered": true,
}

// TestGoNamesOnlyKeysThatExist reads this module's source, for every platform
// at once, and checks each key it names against the English catalog: that it
// is there, and that it is given the values its text has places for. It also
// finds texts no code uses any more.
//
// TypeScript checks the UI's keys; nothing else checks these, and a wrong one
// would only show as "errors.relay.revokd" on somebody's screen.
func TestGoNamesOnlyKeysThatExist(t *testing.T) {
	t.Parallel()

	c, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	english := c.texts[English]
	used := map[string]bool{}
	fset := token.NewFileSet()

	// find marks a key as used and returns its text; a plural has several,
	// which all take the same values.
	find := func(key string) (string, bool) {
		text, ok := "", false
		for _, k := range []string{key, key + "_one", key + "_other"} {
			if s, found := english[k]; found {
				text, ok = s, true
				used[k] = true
			}
		}
		return text, ok
	}

	check := func(n ast.Node, key string, params []string) {
		text, ok := find(key)
		if !ok {
			t.Errorf("%s: %q is not in en.json", fset.Position(n.Pos()), key)
			return
		}
		var want []string
		for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
			want = append(want, m[1])
		}
		slices.Sort(want)
		slices.Sort(params)
		if want = slices.Compact(want); !slices.Equal(want, slices.Compact(params)) {
			t.Errorf("%s: %q is given %q, and its text has places for %q", fset.Position(n.Pos()), key, params, want)
		}
	}

	files := 0
	for _, root := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			files++
			called := map[ast.Node]bool{} // the T calls and literals already checked
			ast.Inspect(file, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					if call, key, params, ok := textCall(n); ok && !called[call] {
						called[call], called[call.Args[0]] = true, true
						check(n, key, params)
					}
				case *ast.BasicLit:
					if called[n] || n.Kind != token.STRING {
						return true
					}
					if s, err := strconv.Unquote(n.Value); err == nil && goSection.MatchString(s) {
						check(n, s, nil)
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("read %s: %v", root, err)
		}
	}
	if files < 20 {
		t.Fatalf("read %d Go files, want the whole module", files)
	}

	for key := range english {
		if goOnly.MatchString(key) && !used[key] && !uiOwned[key] {
			t.Errorf("no code uses %q", key)
		}
	}
}

// textCall reads T("key").With("a", …).With("b", …): the innermost call, the
// key, and the names of the values. A chain is met from its outside in, so
// the first time a T call is seen is with all of its values.
func textCall(call *ast.CallExpr) (inner *ast.CallExpr, key string, params []string, ok bool) {
	for {
		var name string
		var on ast.Expr
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			name = fun.Name
		case *ast.SelectorExpr:
			name, on = fun.Sel.Name, fun.X
		}
		switch {
		case name == "With" && len(call.Args) == 2:
			if s, isText := literal(call.Args[0]); isText {
				params = append(params, s)
			}
			next, isCall := on.(*ast.CallExpr)
			if !isCall {
				return nil, "", nil, false
			}
			call = next
		case name == "T" && len(call.Args) == 1:
			key, ok = literal(call.Args[0])
			return call, key, params, ok
		default:
			return nil, "", nil, false
		}
	}
}

func literal(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}
