//go:build !windows

package main

import (
	"errors"
	"os"
)

func secureStateDir(path string) error {
	if e := os.MkdirAll(path, 0700); e != nil {
		return e
	}
	s, e := os.Stat(path)
	if e != nil {
		return e
	}
	if s.Mode().Perm()&0077 != 0 {
		return errors.New("state directory must be private")
	}
	return nil
}
