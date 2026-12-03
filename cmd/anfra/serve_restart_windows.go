//go:build windows

package main

import "errors"

func (r *serveRestart) run() error {
	return errors.New("anfra serve can't restart itself on Windows: start it again")
}
