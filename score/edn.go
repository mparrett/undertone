package score

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Read reads one EDN form as plain values: the data lg's reader takes, and no
// more. A map is a map[string]any, its keys keywords or strings; a vector, a
// list or a set is a []any; a keyword is a Keyword and a bare word a Symbol.
// A tagged literal, a character or a quoted form is an error, as is anything
// after the form but blanks and comments.
func Read(src string) (any, error) {
	r := &reader{s: src}
	v, err := r.form()
	if err != nil {
		return nil, err
	}
	if r.blank(); r.i < len(r.s) {
		return nil, r.errorf("more after the form")
	}
	return v, nil
}

type reader struct {
	s string
	i int
}

// errEnd is the input running out where a form was wanted.
var errEnd = errors.New("ends before the form does")

func (r *reader) errorf(format string, a ...any) error {
	line, col := 1, 1
	for _, c := range r.s[:min(r.i, len(r.s))] {
		if c == '\n' {
			line, col = line+1, 1
		} else {
			col++
		}
	}
	return fmt.Errorf("%d:%d: %s", line, col, fmt.Sprintf(format, a...))
}

// blank skips whitespace, commas (whitespace in EDN) and comments.
func (r *reader) blank() {
	for r.i < len(r.s) {
		switch c := r.s[r.i]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ',':
			r.i++
		case c == ';':
			for r.i < len(r.s) && r.s[r.i] != '\n' {
				r.i++
			}
		default:
			return
		}
	}
}

func (r *reader) form() (any, error) {
	for {
		r.blank()
		if r.i >= len(r.s) {
			return nil, r.errorf("%s", errEnd)
		}
		// #_ discards the form after it
		if !strings.HasPrefix(r.s[r.i:], "#_") {
			break
		}
		r.i += 2
		if _, err := r.form(); err != nil {
			return nil, err
		}
	}
	switch c := r.s[r.i]; c {
	case '[':
		r.i++
		return r.seq(']')
	case '(':
		r.i++
		return r.seq(')')
	case '{':
		r.i++
		return r.mapForm()
	case '"':
		return r.str()
	case ':':
		r.i++
		t := r.token()
		if t == "" || t[0] == ':' {
			return nil, r.errorf("not a keyword")
		}
		return Keyword(t), nil
	case '#':
		if strings.HasPrefix(r.s[r.i:], "#{") {
			r.i += 2
			return r.seq('}')
		}
		return nil, r.errorf("a tagged literal is not read here")
	case ']', ')', '}':
		return nil, r.errorf("%q closes nothing", c)
	case '\'', '`', '~', '@', '^', '\\':
		return nil, r.errorf("%q is code, and this reads data", c)
	}
	t := r.token()
	switch t {
	case "nil":
		return nil, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	if c := t[0]; c >= '0' && c <= '9' || (c == '-' || c == '+' || c == '.') && len(t) > 1 && (t[1] >= '0' && t[1] <= '9' || t[1] == '.') {
		if n, err := strconv.ParseInt(t, 10, 64); err == nil {
			return n, nil
		}
		// A whole number past int64 is a seed written unsigned: it is kept
		// as its 64 bits, as lg holds one, and not rounded into a float.
		if strings.Trim(t, "0123456789") == "" {
			u, err := strconv.ParseUint(t, 10, 64)
			if err != nil {
				return nil, r.errorf("%s is too large: a whole number here is 64 bits", t)
			}
			return int64(u), nil
		}
		// only what is written as a float: 12N or 0x10 is not one
		if strings.Trim(t, "0123456789.eE+-") == "" {
			if f, err := strconv.ParseFloat(t, 64); err == nil {
				return f, nil
			}
		}
		return nil, r.errorf("%s is not a number read here", t)
	}
	return Symbol(t), nil
}

// token reads up to the next delimiter.
func (r *reader) token() string {
	from := r.i
	for r.i < len(r.s) && !strings.ContainsRune(" \t\n\r,;()[]{}\"", rune(r.s[r.i])) {
		r.i++
	}
	return r.s[from:r.i]
}

func (r *reader) seq(end byte) (any, error) {
	out := []any{}
	for {
		r.blank()
		if r.i >= len(r.s) {
			return nil, r.errorf("%s: no %q", errEnd, end)
		}
		if r.s[r.i] == end {
			r.i++
			return out, nil
		}
		v, err := r.form()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
}

func (r *reader) mapForm() (any, error) {
	out := map[string]any{}
	for {
		r.blank()
		if r.i >= len(r.s) {
			return nil, r.errorf("%s: no '}'", errEnd)
		}
		if r.s[r.i] == '}' {
			r.i++
			return out, nil
		}
		k, err := r.form()
		if err != nil {
			return nil, err
		}
		key, ok := name(k)
		if !ok {
			return nil, r.errorf("a key is a keyword or a string, not %s", show(k))
		}
		if _, dup := out[key]; dup {
			return nil, r.errorf(":%s is there twice", key)
		}
		r.blank()
		if r.i < len(r.s) && r.s[r.i] == '}' {
			return nil, r.errorf(":%s has no value", key)
		}
		if out[key], err = r.form(); err != nil {
			return nil, err
		}
	}
}

func (r *reader) str() (any, error) {
	r.i++ // the opening quote
	var b strings.Builder
	for r.i < len(r.s) {
		c := r.s[r.i]
		r.i++
		switch c {
		case '"':
			return b.String(), nil
		case '\\':
			if r.i >= len(r.s) {
				return nil, r.errorf("%s: no closing quote", errEnd)
			}
			e := r.s[r.i]
			r.i++
			switch e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case '"', '\\':
				b.WriteByte(e)
			case 'u':
				if r.i+4 > len(r.s) {
					return nil, r.errorf("\\u wants four hex digits")
				}
				n, err := strconv.ParseUint(r.s[r.i:r.i+4], 16, 32)
				if err != nil {
					return nil, r.errorf("\\u wants four hex digits")
				}
				r.i += 4
				b.WriteRune(rune(n))
			default:
				return nil, r.errorf("\\%c is not an escape", e)
			}
		default:
			b.WriteByte(c)
		}
	}
	return nil, r.errorf("%s: no closing quote", errEnd)
}

// Write writes plain values as EDN on one line. A float is written with a
// point, so that it reads back a float; a map[string]any's keys are sorted,
// a Pairs's kept as they are.
func Write(v any) string {
	var b strings.Builder
	write(&b, v, -1)
	return b.String()
}

// Pretty is Write, breaking a map, or a vector of maps or vectors, that would
// pass 80 columns into a line for each of its entries. A vector of plain
// values stays on its line however long: a lane reads as a row.
func Pretty(v any) string {
	var b strings.Builder
	write(&b, v, 0)
	return b.String()
}

const prettyWidth = 80

// write writes v starting at column col, or on one line when col is -1.
func write(b *strings.Builder, v any, col int) {
	switch t := v.(type) {
	case nil:
		b.WriteString("nil")
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case int:
		b.WriteString(strconv.Itoa(t))
	case int64:
		b.WriteString(strconv.FormatInt(t, 10))
	case float64:
		s := strconv.FormatFloat(t, 'g', -1, 64)
		if !strings.ContainsAny(s, ".e") {
			s += ".0"
		}
		b.WriteString(s)
	case string:
		writeString(b, t)
	case Keyword:
		b.WriteString(":" + string(t))
	case Symbol:
		b.WriteString(string(t))
	case []any:
		if !nested(t) {
			col = -1
		}
		writeSeq(b, col, "[", "]", len(t), func(b *strings.Builder, i, col int) { write(b, t[i], col) })
	case Pairs:
		writePairs(b, t, col)
	case map[string]any:
		p := make(Pairs, 0, len(t))
		for k, x := range t {
			p = append(p, Pair{k, x})
		}
		sort.Slice(p, func(i, j int) bool { return p[i].Key < p[j].Key })
		writePairs(b, p, col)
	default:
		// not a plain value: a door let something through. Written so that
		// an error can show it, and as a string so that it reads back as one.
		writeString(b, fmt.Sprint(t))
	}
}

// nested is whether a vector holds a map or a vector.
func nested(vec []any) bool {
	for _, e := range vec {
		switch e.(type) {
		case []any, map[string]any, Pairs:
			return true
		}
	}
	return false
}

func writePairs(b *strings.Builder, p Pairs, col int) {
	writeSeq(b, col, "{", "}", len(p), func(b *strings.Builder, i, col int) {
		b.WriteString(":" + p[i].Key + " ")
		if col >= 0 {
			col += utf8.RuneCountInString(p[i].Key) + 2
		}
		write(b, p[i].Value, col)
	})
}

// writeSeq writes n entries between open and end: on one line if that fits
// (or col is -1), else one to a line, each under the first.
func writeSeq(b *strings.Builder, col int, open, end string, n int, entry func(b *strings.Builder, i, col int)) {
	var flat strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			flat.WriteByte(' ')
		}
		entry(&flat, i, -1)
	}
	b.WriteString(open)
	if col < 0 || col+1+utf8.RuneCountInString(flat.String())+1 <= prettyWidth {
		b.WriteString(flat.String())
		b.WriteString(end)
		return
	}
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteString("\n" + strings.Repeat(" ", col+1))
		}
		entry(b, i, col+1)
	}
	b.WriteString(end)
}

func writeString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, c := range s {
		switch c {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(c)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(c)
		}
	}
	b.WriteByte('"')
}
