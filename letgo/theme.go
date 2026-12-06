package letgo

import (
	"fmt"

	"github.com/nooga/let-go/pkg/vm"

	"github.com/mparrett/undertone/engine"
	"github.com/mparrett/undertone/score"
)

// playTheme starts an authored theme, given as
// {:grids [grid ...] :then :generate|:silence|:loop :bass :reed}, where each
// grid is
// {:lead [degrees] :bass [degrees] :pulse [bools] :drums ["X.x." ...] :bed true
// :octave 1} (:octave moves the lead an octave down, -1, or up, 1). Three
// more keys each take a vector of layer names, as engine.Grid's sets of the
// same names: :generated, the layers the generator plays (:bed true is
// shorthand for [:drone :fifth :pad :air], and adds to it); :arc, the lanes
// the arc may level; and :varies, the lanes memory may vary.
// :then defaults to :generate, and :bass names the lead instrument the bass
// lane plays for as long as the theme does (engine.Theme.Bass), absent
// keeping the palette's. nil or no grids stops a theme. Before
// music-start the theme waits and starts with the music, since a title theme
// is wanted before the gesture that unlocks audio.
func (m *Music) playTheme(v vm.Value) (vm.Value, error) {
	t, err := theme(v)
	if err != nil {
		return vm.NIL, fmt.Errorf("undertone/play-theme: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.out == nil { // not started, waiting for the gesture, or stopped
		m.theme, m.themeEnd = t, nil
		return vm.NIL, nil
	}
	m.synth.PlayTheme(t)
	return vm.NIL, nil
}

// reviseTheme replaces what the playing theme holds and keeps its place
// (engine.Synth.ReviseTheme): the theme as play-theme takes it, and when it
// lands, :row, :grid or :loop. A theme waiting on music-start is replaced
// whatever the when, since no place in it has played yet; one the output is
// already rendering as it opens is revised as a playing one is.
func (m *Music) reviseTheme(v, when vm.Value) (vm.Value, error) {
	t, at, err := reviseArgs(v, when)
	if err != nil {
		return vm.NIL, fmt.Errorf("undertone/revise-theme: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.out == nil {
		switch {
		case m.theme == nil:
		case m.opening != nil && m.theme == m.openingTheme:
			m.opening.ReviseTheme(t, at)
		default:
			m.theme = t
		}
		return vm.NIL, nil
	}
	m.synth.ReviseTheme(t, at)
	return vm.NIL, nil
}

// reviseArgs reads a revise-theme's theme and when. No theme is an error
// here, where play-theme takes nil to stop one: a revision with nothing in
// it would be ignored, which hides a bug in the game.
func reviseArgs(v, when vm.Value) (*engine.Theme, engine.At, error) {
	t, err := theme(v)
	if err != nil {
		return nil, 0, err
	}
	if t == nil {
		return nil, 0, fmt.Errorf("takes a theme with grids; play-theme with nil stops one")
	}
	at, err := score.ReviseAt(plain(when))
	if err != nil {
		return nil, 0, err
	}
	return t, at, nil
}

// themeEnd is an undertone/end-theme's count.
type themeEnd struct {
	n int
	u engine.ThemeUnit
}

// endTheme ends the playing theme after a count of grids, bars or rows, given
// as {:grids n}, {:bars n} or {:rows n} (engine.Synth.EndTheme). For a theme
// waiting on music-start, the count applies once it starts.
func (m *Music) endTheme(v vm.Value) (vm.Value, error) {
	e, err := endThemeArgs(v)
	if err != nil {
		return vm.NIL, fmt.Errorf("undertone/end-theme: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.out == nil {
		if m.theme != nil {
			m.themeEnd = &e
		}
		return vm.NIL, nil
	}
	m.synth.EndTheme(e.n, e.u)
	return vm.NIL, nil
}

// endThemeArgs reads {:grids n}, {:bars n} or {:rows n}: one key, n a
// positive integer.
func endThemeArgs(v vm.Value) (themeEnd, error) {
	n, u, err := score.ThemeEnd(plain(v))
	return themeEnd{n, u}, err
}

// themePlaying reports whether the last theme has still to finish, counting
// one waiting for music-start.
func (m *Music) themePlaying() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.out == nil {
		return m.theme != nil
	}
	return m.synth.ThemePlaying()
}

// theme reads a theme through the reader every host shares.
func theme(v vm.Value) (*engine.Theme, error) { return score.Theme(plain(v)) }
