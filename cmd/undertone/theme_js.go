//go:build js

package main

import (
	"errors"

	"github.com/mparrett/undertone/engine"
)

// loadTheme has no file to read in a browser.
func loadTheme(string) (*engine.Theme, error) {
	return nil, errors.New("a theme file cannot be read in the browser")
}
