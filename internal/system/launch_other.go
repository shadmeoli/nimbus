//go:build !unix

package system

import "errors"

// Launch is only supported on Linux.
func Launch(string) error { return errors.New("launching is only supported on Linux") }
