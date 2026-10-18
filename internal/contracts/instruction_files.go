package contracts

import (
	"fmt"
	"io/fs"
	"strings"
)

// ValidateInstructionFiles accepts portable paths relative to the checkout's
// .midnight/instructions directory, with arbitrary filenames and subdirectories.
func ValidateInstructionFiles(paths []string) error {
	for _, name := range paths {
		if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00\r\n") {
			return fmt.Errorf("instruction file %q must be relative to %s/ without traversal", name, InstructionDirectory)
		}
	}
	return nil
}
