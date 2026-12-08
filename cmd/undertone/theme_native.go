//go:build !js

package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/mparrett/undertone/engine"
	"github.com/mparrett/undertone/score"
)

// loadTheme reads -theme's file: the map undertone/play-theme takes, as EDN,
// or a def of one, so a theme can be played from a game's source.
func loadTheme(path string) (*engine.Theme, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	v, err := score.Read(string(b))
	if err != nil {
		// a theme was a JSON file through v0.3.0: say where that went
		if strings.Contains(string(b), `"grids"`) || strings.HasPrefix(strings.TrimSpace(string(b)), "[{") {
			return nil, fmt.Errorf("%w (a theme file is EDN now, the map undertone/play-theme takes: examples/theme_json_to_edn.py rewrites a JSON one)", err)
		}
		return nil, err
	}
	t, err := score.Theme(score.Defined(v))
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, errors.New("no grids")
	}
	return t, nil
}
