//go:build !unix

package briquettescli

import "os"

func inputStdin() (*os.File, func(), error) { return os.Stdin, func() {}, nil }
