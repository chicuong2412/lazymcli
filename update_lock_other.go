//go:build !linux

package main

import "errors"

func lockUpdate(string) (func(), error) {
	return nil, errors.New("standalone updates require Linux")
}
