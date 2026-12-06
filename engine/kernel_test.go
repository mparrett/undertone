package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// musicFiles are the music layer's own: every name one of them declares at
// the top is a name the sound engine must not use.
var musicFiles = []string{
	"motif.go", "grid.go", "theme.go", "feel.go", "glide.go", "drums.go",
	"mood.go", "moodspec.go", "position.go", "notes.go", "layerlevels.go",
}

// musicInEngine are the music layer's names declared in engine.go, which
// holds both sides until it is split.
var musicInEngine = []string{
	"Params", "paramCmd", "Landing", "Layers", "Palette", "leadDef",
	"rows", "nTracks", "trackRow", "trackLayer", "leadLine", "padLine", "lines",
	"buildPatterns", "drawPattern", "rng", "Synth",
	"LayerDrone", "LayerFifth", "LayerPad", "LayerLead", "LayerAir", "LayerPulse", "LayerDrums", "LayerBass",
}

// kernelMay are the music files' names the kernel uses on purpose.
var kernelMay = map[string]string{
	"nDrums": "how many drum voices it holds; which lane each is, it does not know",
}

// Every method of the kernel, and the file that declares it, is free of the
// music layer's names: those the music's files declare, and the ones listed
// for engine.go. The compiler already keeps a kernel method from a Synth's
// music fields; this keeps it from the package's. It reads names, not
// types, so it cannot see a music type reached through a helper's result.
func TestKernelLine(t *testing.T) {
	fset := token.NewFileSet()
	music := map[string]bool{}
	for _, n := range musicInEngine {
		music[n] = true
	}
	for _, p := range musicFiles {
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					music[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					switch sp := sp.(type) {
					case *ast.TypeSpec:
						music[sp.Name.Name] = true
					case *ast.ValueSpec:
						for _, n := range sp.Names {
							music[n.Name] = true
						}
					}
				}
			}
		}
	}
	delete(music, "_")
	for n := range kernelMay {
		if !music[n] {
			t.Errorf("kernelMay lists %s, which is no music file's name", n)
		}
		delete(music, n)
	}
	if len(music) < 100 {
		t.Fatalf("found only %d music names: are musicFiles still the music's files?", len(music))
	}

	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	methods := 0
	check := func(n ast.Node, where string) {
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				// what is reached through a value is that value's business
				ast.Inspect(n.X, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok && id.Obj == nil && music[id.Name] {
						t.Errorf("%s: %s uses %s, a music layer's name", fset.Position(id.Pos()), where, id.Name)
					}
					return true
				})
				return false
			case *ast.KeyValueExpr:
				// a literal's key is a field of its type, not a name here
				if _, ok := n.Key.(*ast.Ident); ok {
					ast.Inspect(n.Value, func(n ast.Node) bool {
						if id, ok := n.(*ast.Ident); ok && id.Obj == nil && music[id.Name] {
							t.Errorf("%s: %s uses %s, a music layer's name", fset.Position(id.Pos()), where, id.Name)
						}
						return true
					})
					return false
				}
			case *ast.Ident:
				// Obj is set for what the file itself declares: a local, a
				// parameter, or a name of its own at the top
				if n.Obj == nil && music[n.Name] {
					t.Errorf("%s: %s uses %s, a music layer's name", fset.Position(n.Pos()), where, n.Name)
				}
			}
			return true
		})
	}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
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
