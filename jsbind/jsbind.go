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
	"errors"
	"strconv"
	"strings"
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
			// a key that is undefined is one left out, as JavaScript reads
			// it: null is how a page says nothing on purpose
			if e := v.Get(k); e.Type() != js.TypeUndefined {
				out[k] = Value(e)
			}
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
		// a seed is 64 bits and a number here loses one past 2^53: such a
		// one goes as a decimal string, which the reader takes back
		if t <= -1<<53 || t >= 1<<53 {
			return strconv.FormatInt(t, 10)
		}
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

// Binding is the settings as they stand, which each setParameters is laid
// over, and where they are sent.
type Binding struct {
	Params engine.Params
	// Send sends the settings on. Nil sends them to the synth as they are; a
	// host with more than one synth, or with settings of its own that the
	// map has no key for, sends them itself.
	Send func(p engine.Params, w score.When) engine.Landing
}

// named is a verb's argument that is a name or a map: a string is the name
// itself, as "now" or ":now", unless it opens a map, when it is EDN text.
func named(a []js.Value, i int) (any, error) {
	if i >= len(a) {
		return nil, nil
	}
	if a[i].Type() == js.TypeString && !strings.HasPrefix(strings.TrimSpace(a[i].String()), "{") {
		return score.Keyword(strings.TrimPrefix(a[i].String(), ":")), nil
	}
	return Arg(a[i])
}

func failed(err error) any { return map[string]any{"error": err.Error()} }

// Add adds the binding's verbs to api, a page's or a game's object of
// functions, acting on syn. start is the settings syn began with, which the
// first setParameters is laid over.
//
//	setParameters(map, when)  undertone/set-parameters: when is "pattern" (as none is), "now" or
//	                          {over: seconds}; {value: where it lands} or {error}
//	deriveSpec(mood, seed, level, tension)
//	                          undertone/derive-spec, the map setParameters takes: mood is a mood's
//	                          entry or a built-in mood's name, and a seed past 2^53 a decimal
//	                          string; {value} or {error}
//	registerShot(spec), registerLead(spec), registerPalette(spec), registerPatch(spec),
//	registerArrangement(spec)
//	                          undertone/register-shot and its three fellows
//	trigger(shots)            undertone/trigger: one trigger map or a vector of them
//	cut(map)                  undertone/cut: {group, "fade-ms"}
//	playTheme(theme)          undertone/play-theme
//	reviseTheme(theme, when)  undertone/revise-theme: when is "row", "grid" or "loop"
//	endTheme(count)           undertone/end-theme: {grids: n}, {bars: n} or {rows: n}
//	themePlaying()            undertone/theme-playing?
//	readTheme(theme)          the theme as the reader took it, without playing it: {value} or {error}
//	readEDN(text)             EDN text as an object: {value} or {error}
//	themeEDN(theme)           a theme as the EDN text lg takes: {value} or {error}
func Add(api map[string]any, syn *engine.Synth, start engine.Params) *Binding {
	b := &Binding{Params: start}
	api["setParameters"] = js.FuncOf(func(_ js.Value, a []js.Value) any {
		v, err := arg(a, 0)
		if err != nil {
			return failed(err)
		}
		at, err := named(a, 1)
		if err != nil {
			return failed(err)
		}
		w, err := score.SettingsWhen(at)
		if err != nil {
			return failed(err)
		}
		// laid over a copy, so a map that is refused leaves nothing behind
		p := b.Params
		if err := score.Settings(&p, v); err != nil {
			return failed(err)
		}
		b.Params = p
		send := b.Send
		if send == nil {
			send = func(p engine.Params, w score.When) engine.Landing { return w.Send(syn, p) }
		}
		return map[string]any{"value": JS(score.LandingValue(send(p, w)))}
	})
	api["deriveSpec"] = js.FuncOf(func(_ js.Value, a []js.Value) any {
		if len(a) != 4 {
			return failed(errors.New("deriveSpec takes a mood, a seed, a level and a tension"))
		}
		mood, err := named(a, 0)
		if err != nil {
			return failed(err)
		}
		// a seed as a string is the number, not text to read
		seed, ok := score.Seed(Value(a[1]))
		level, ok2 := Value(a[2]).(int64)
		if !ok || !ok2 || a[3].Type() != js.TypeNumber {
			return failed(errors.New("deriveSpec wants an integer seed and level, and a number for tension; a seed past 2^53 goes as a decimal string"))
		}
		derived, err := score.DeriveSpec(mood, seed, int(level), a[3].Float())
		if err != nil {
			return failed(err)
		}
		return map[string]any{"value": JS(derived)}
	})
	// a spec is read, then judged by the engine as it is registered
	register := func(read func(v any) error) js.Func {
		return js.FuncOf(func(_ js.Value, a []js.Value) any {
			v, err := arg(a, 0)
			if err != nil {
				return err.Error()
			}
			return said(read(v))
		})
	}
	api["registerShot"] = register(func(v any) error {
		s, err := score.Shot(v)
		if err != nil {
			return err
		}
		return engine.RegisterShot(s)
	})
	api["registerLead"] = register(func(v any) error {
		s, err := score.Lead(v)
		if err != nil {
			return err
		}
		return engine.RegisterLead(s)
	})
	api["registerPatch"] = register(func(v any) error {
		s, err := score.Patch(v)
		if err != nil {
			return err
		}
		return engine.RegisterPatch(s)
	})
	api["registerArrangement"] = register(func(v any) error {
		s, err := score.Arrangement(v)
		if err != nil {
			return err
		}
		return engine.RegisterArrangement(s)
	})
	api["registerPalette"] = register(func(v any) error {
		s, err := score.Palette(v)
		if err != nil {
			return err
		}
		return engine.RegisterPalette(s)
	})
	// A host may have a verb of its own under a name lg has, which answers
	// with more than lg's does (the studio's trigger says which shots were
	// staged): it stands.
	if _, own := api["trigger"]; !own {
		api["trigger"] = js.FuncOf(func(_ js.Value, a []js.Value) any {
			v, err := arg(a, 0)
			if err != nil {
				return err.Error()
			}
			shots, err := score.Trigger(v)
			if err != nil {
				return err.Error()
			}
			for _, sh := range shots {
				syn.TriggerShot(sh)
			}
			return ""
		})
	}
	if _, own := api["cut"]; !own {
		api["cut"] = js.FuncOf(func(_ js.Value, a []js.Value) any {
			v, err := arg(a, 0)
			if err != nil {
				return err.Error()
			}
			group, fadeMS, err := score.Cut(v)
			if err != nil {
				return err.Error()
			}
			syn.Cut(group, fadeMS)
			return ""
		})
	}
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
		// indexing a call with no argument would panic, and a panic in a
		// callback ends the whole wasm program
		if len(a) == 0 || a[0].Type() != js.TypeString {
			return map[string]any{"error": "readEDN takes EDN text"}
		}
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
	return b
}
