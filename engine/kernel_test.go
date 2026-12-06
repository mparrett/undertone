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

// kernelFiles are the sound engine's own: nothing in one may use a music
// layer's name. A kernel method in any other file is held to the same.
var kernelFiles = map[string]bool{
	"kernel.go": true, "voice.go": true, "patches.go": true, "reverb.go": true,
}

// kernelMay are the music files' names the kernel uses on purpose.
var kernelMay = map[string]string{
	"nDrums": "how many drum voices it holds; which lane each is, it does not know",
}

// Every method of the kernel, and every file of its own, is free of the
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
	// top reports whether id is a name the file being read declares at its
	// top: in a music file those are the music's names, and a kernel method
	// there may not use them
	var top func(id *ast.Ident) bool
	check := func(n ast.Node, where string) {
		// a method's own name is in its type's space, not the package's
		var own *ast.Ident
		if fn, ok := n.(*ast.FuncDecl); ok && fn.Recv != nil {
			own = fn.Name
		}
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				// what is reached through a value is that value's business
				ast.Inspect(n.X, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok && (id.Obj == nil || top(id)) && music[id.Name] {
						t.Errorf("%s: %s uses %s, a music layer's name", fset.Position(id.Pos()), where, id.Name)
					}
					return true
				})
				return false
			case *ast.KeyValueExpr:
				// a literal's key is a field of its type, not a name here
				if _, ok := n.Key.(*ast.Ident); ok {
					ast.Inspect(n.Value, func(n ast.Node) bool {
						if id, ok := n.(*ast.Ident); ok && (id.Obj == nil || top(id)) && music[id.Name] {
							t.Errorf("%s: %s uses %s, a music layer's name", fset.Position(id.Pos()), where, id.Name)
						}
						return true
					})
					return false
				}
			case *ast.Ident:
				// Obj is set for what the file itself declares: a local or a
				// parameter, which is no one's name, or a name at its top
				if n != own && (n.Obj == nil || top(n)) && music[n.Name] {
					t.Errorf("%s: %s uses %s, a music layer's name", fset.Position(n.Pos()), where, n.Name)
				}
			}
			return true
		})
	}
	// the kernel's types: a method of one is the kernel's wherever it is written
	kernelTypes := map[string]bool{}
	for p := range kernelFiles {
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok {
				for _, sp := range g.Specs {
					if ts, ok := sp.(*ast.TypeSpec); ok {
						kernelTypes[ts.Name.Name] = true
					}
				}
			}
		}
	}
	if !kernelTypes["kernel"] || !kernelTypes["Voice"] {
		t.Fatalf("the kernel's files declare %v: are kernelFiles still its files?", kernelTypes)
	}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		own := kernelFiles[p]
		top = func(id *ast.Ident) bool { return !own && f.Scope.Objects[id.Name] == id.Obj }
		for _, d := range f.Decls {
			fn, isFunc := d.(*ast.FuncDecl)
			if kernelFiles[p] {
				check(d, p)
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
			if id, ok := typ.(*ast.Ident); ok && kernelTypes[id.Name] {
				methods++
				check(fn, id.Name+"."+fn.Name.Name)
			}
		}
	}
	if methods < 10 {
		t.Fatalf("found only %d kernel methods: is the kernel still a type here?", methods)
	}
}
