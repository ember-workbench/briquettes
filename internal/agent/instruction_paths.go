package agent

import (
	"fmt"
	"io/fs"
	"strings"
)

// ValidateInstructionFiles accepts portable relative paths without traversal.
// Declarations use workflow-relative paths; activity inputs use resolved paths.
func ValidateInstructionFiles(paths []string) error {
	for _, name := range paths {
		if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00\r\n") {
			return fmt.Errorf("instruction file %q must be a relative path without traversal", name)
		}
	}
	return nil
}
