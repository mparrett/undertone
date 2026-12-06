package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// musicWords are names the sound engine must not use: the music layer's
// types, its clock and its tables. The compiler already keeps a kernel
// method from a Synth's music fields; this keeps it from the package's.
var musicWords = map[string]bool{
	"Params": true, "paramCmd": true, "Landing": true, "At": true,
	"rows": true, "nTracks": true, "trackRow": true, "trackLayer": true, "Steps": true,
	"Grid": true, "Theme": true, "Layers": true, "LayerNames": true,
	"MoodSpec": true, "Phrasing": true, "Memory": true, "motifState": true, "Shade": true,
	"leadLine": true, "padLine": true, "lines": true, "drumHit": true, "touch": true,
	"scaleTone": true, "Synth": true,
}

// Every method of the kernel, and the file that declares it, is free of the
// music layer's names. A method that needs one belongs on Synth.
func TestKernelLine(t *testing.T) {
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	methods := 0
	check := func(n ast.Node, where string) {
		ast.Inspect(n, func(n ast.Node) bool {
			// what is reached through a value is that value's business:
			// only the bare names are the package's
			if sel, ok := n.(*ast.SelectorExpr); ok {
				ast.Inspect(sel.X, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok && musicWords[id.Name] {
						t.Errorf("%s: %s uses %s, a music layer's name", fset.Position(id.Pos()), where, id.Name)
					}
					return true
				})
				return false
			}
			if id, ok := n.(*ast.Ident); ok && musicWords[id.Name] {
				t.Errorf("%s: %s uses %s, a music layer's name", fset.Position(id.Pos()), where, id.Name)
			}
			return true
		})
	}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, isFunc := d.(*ast.FuncDecl)
			if p == "kernel.go" {
				check(d, "kernel.go")
				if isFunc && fn.Recv != nil {
					methods++
				}
				continue
			}
			if !isFunc || fn.Recv == nil {
				continue
			}
			typ := fn.Recv.List[0].Type
			if st, ok := typ.(*ast.StarExpr); ok {
				typ = st.X
			}
			if id, ok := typ.(*ast.Ident); ok && id.Name == "kernel" {
				methods++
				check(fn, "kernel."+fn.Name.Name)
			}
		}
	}
	if methods < 10 {
		t.Fatalf("found only %d kernel methods: is the kernel still a type here?", methods)
	}
}
