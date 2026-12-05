//go:build js

// Package jsbind is the engine's binding for JavaScript: the verbs a game
// calls from lg (package letgo), under the same names in camel case and
// taking the same shapes, for a page or a game that is not written in lg.
//
// A verb takes a JavaScript object in the shape lg's map has, with a name a
// string where lg writes a keyword: playTheme({grids: [{lead: [5, 0, 0, 4],
// bed: true}], then: "loop"}). Or it takes the EDN text itself, as a string,
// so whatever a file or a text box holds can be handed over as it is. Both
// are read by package score, as lg's values are.
//
// A verb answers "" when it has done what was asked, and otherwise why not.
package jsbind

import (
	"syscall/js"

	"github.com/mparrett/undertone/engine"
	"github.com/mparrett/undertone/score"
)

// Value is a JavaScript value as the plain values package score reads: this
// binding's door into the reader every host shares. A whole number becomes
// an integer, so that it is written back as one.
func Value(v js.Value) any {
	switch v.Type() {
	case js.TypeBoolean:
		return v.Bool()
	case js.TypeNumber:
		f := v.Float()
		if f == float64(int64(f)) && f > -1<<53 && f < 1<<53 {
			return int64(f)
		}
		return f
	case js.TypeString:
		return v.String()
	case js.TypeObject:
		if js.Global().Get("Array").Call("isArray", v).Bool() {
			out := make([]any, v.Length())
			for i := range out {
				out[i] = Value(v.Index(i))
			}
			return out
		}
		keys := js.Global().Get("Object").Call("keys", v)
		out := make(map[string]any, keys.Length())
		for i := 0; i < keys.Length(); i++ {
			k := keys.Index(i).String()
			out[k] = Value(v.Get(k))
		}
		return out
	case js.TypeUndefined, js.TypeNull:
		return nil
	}
	// a function or a symbol: handed on as its text, for the reader to refuse
	return score.Symbol(js.Global().Call("String", v).String())
}

// JS is plain values as JavaScript's, for js.ValueOf: a map an object, a
// name a string.
func JS(v any) any {
	switch t := v.(type) {
	case score.Pairs:
		out := make(map[string]any, len(t))
		for _, p := range t {
			out[p.Key] = JS(p.Value)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = JS(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = JS(x)
		}
		return out
	case score.Keyword:
		return string(t)
	case score.Symbol:
		return string(t)
	case int64:
		return float64(t)
	}
	return v
}

// Arg is a verb's argument as plain values: a string is read as EDN text, and
// anything else as Value reads it.
func Arg(v js.Value) (any, error) {
	if v.Type() == js.TypeString {
		return score.Read(v.String())
	}
	return Value(v), nil
}

// arg is the i'th of a verb's arguments, nil when it was not passed.
func arg(a []js.Value, i int) (any, error) {
	if i >= len(a) {
		return nil, nil
	}
	return Arg(a[i])
}

func said(err error) any {
	if err != nil {
		return err.Error()
	}
	return ""
}

// Add adds the binding's verbs to api, a page's or a game's object of
// functions, acting on syn. What is here so far is a theme's verbs.
//
//	playTheme(theme)          undertone/play-theme
//	reviseTheme(theme, when)  undertone/revise-theme: when is "row", "grid" or "loop"
//	endTheme(count)           undertone/end-theme: {grids: n}, {bars: n} or {rows: n}
//	themePlaying()            undertone/theme-playing?
//	readTheme(theme)          the theme as the reader took it, without playing it: {value} or {error}
//	readEDN(text)             EDN text as an object: {value} or {error}
//	themeEDN(theme)           a theme as the EDN text lg takes: {value} or {error}
func Add(api map[string]any, syn *engine.Synth) {
	api["playTheme"] = js.FuncOf(func(_ js.Value, a []js.Value) any {
		v, err := arg(a, 0)
		if err != nil {
			return said(err)
		}
		t, err := score.Theme(v)
		if err != nil {
			return said(err)
		}
		syn.PlayTheme(t)
		return ""
	})
	api["reviseTheme"] = js.FuncOf(func(_ js.Value, a []js.Value) any {
		v, err := arg(a, 0)
		if err != nil {
			return said(err)
		}
		t, err := score.Theme(v)
		if err != nil {
			return said(err)
		}
		if t == nil {
			return "takes a theme with grids; playTheme with null stops one"
		}
		w, err := arg(a, 1)
		// "row" is a name here and a symbol as EDN: a when is never text to read
		if len(a) > 1 && a[1].Type() == js.TypeString {
			w, err = a[1].String(), nil
		}
		if err != nil {
			return said(err)
		}
		at, err := score.ReviseAt(w)
		if err != nil {
			return said(err)
		}
		syn.ReviseTheme(t, at)
		return ""
	})
	api["endTheme"] = js.FuncOf(func(_ js.Value, a []js.Value) any {
		v, err := arg(a, 0)
		if err != nil {
			return said(err)
		}
		n, u, err := score.ThemeEnd(v)
		if err != nil {
			return said(err)
		}
		syn.EndTheme(n, u)
		return ""
	})
	api["themePlaying"] = js.FuncOf(func(js.Value, []js.Value) any { return syn.ThemePlaying() })
	api["readEDN"] = js.FuncOf(func(_ js.Value, a []js.Value) any {
		v, err := score.Read(a[0].String())
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		return map[string]any{"value": JS(v)}
	})
	// A text box and a link both hold a theme to look at before it is played:
	// this is the reader's own account of it, every lane it wrote spelled out.
	// The text may be a def from a game's source.
	api["readTheme"] = js.FuncOf(func(_ js.Value, a []js.Value) any {
		v, err := arg(a, 0)
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		t, err := score.Theme(score.Defined(v))
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		if t == nil {
			return map[string]any{"error": "a theme is {:grids [{:lead [...] :bass [...]} ...] :then :generate}"}
		}
		return map[string]any{"value": JS(score.ThemeValue(t))}
	})
	api["themeEDN"] = js.FuncOf(func(_ js.Value, a []js.Value) any {
		v, err := arg(a, 0)
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		// through the engine's own value and back, so that what is written is
		// what the reader made of it: names as keywords, nothing left over
		t, err := score.Theme(v)
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		return map[string]any{"value": score.Pretty(score.ThemeValue(t))}
	})
}
