//go:build !linux

package update

import "errors"

func lockUpdate(string) (func(), error) {
	return nil, errors.New("standalone updates require Linux")
}
