package agent

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/ember-workbench/briquettes/internal/workflowpath"
	"go.temporal.io/sdk/temporal"
)

const maxInstructionBytes = 64 * 1024

// loadInstructionFiles reads resolved repository-relative paths from one workflow
// directory, confining file paths and symlinks to that directory.
func loadInstructionFiles(checkout string, paths []string) ([]InstructionFile, error) {
	if err := ValidateInstructionFiles(paths); err != nil {
		return nil, invalidInstructionFiles(err.Error())
	}
	if len(paths) == 0 {
		return nil, nil
	}
	relative, ok := strings.CutPrefix(paths[0], workflowpath.RootDirectory+"/")
	name, _, hasFile := strings.Cut(relative, "/")
	if !ok || !hasFile {
		return nil, invalidInstructionFiles("instruction files must resolve inside a workflow directory")
	}
	directory := workflowpath.Directory(name)
	for _, path := range paths {
		if !strings.HasPrefix(path, directory+"/") {
			return nil, invalidInstructionFiles("instruction files must resolve inside the same workflow directory")
		}
	}
	repository, err := os.OpenRoot(checkout)
	if err != nil {
		return nil, fmt.Errorf("open checkout for instruction files: %w", err)
	}
	defer repository.Close()
	info, err := repository.Lstat(directory)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, invalidInstructionFiles(fmt.Sprintf("instruction files directory %s is missing", directory))
		}
		return nil, fmt.Errorf("inspect instruction files directory %s: %w", directory, err)
	}
	if !info.IsDir() {
		return nil, invalidInstructionFiles(fmt.Sprintf("instruction files directory %s must be a real directory", directory))
	}
	root, err := repository.OpenRoot(directory)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, invalidInstructionFiles(fmt.Sprintf("instruction files directory %s is missing", directory))
		}
		return nil, fmt.Errorf("open instruction files directory %s: %w", directory, err)
	}
	defer root.Close()
	var files []InstructionFile
	remaining := maxInstructionBytes
	for _, path := range paths {
		content, err := readInstructionFile(root, strings.TrimPrefix(path, directory+"/"), remaining)
		if err != nil {
			return nil, err
		}
		remaining -= len(content)
		files = append(files, InstructionFile{Path: path, Content: string(content)})
	}
	return files, nil
}

func readInstructionFile(root *os.Root, path string, remaining int) ([]byte, error) {
	// Check the type before opening, so a configured FIFO cannot block the worker.
	info, err := root.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, invalidInstructionFiles(fmt.Sprintf("instruction file %q is missing", path))
		}
		return nil, fmt.Errorf("instruction file %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, invalidInstructionFiles(fmt.Sprintf("instruction file %q must be a regular file", path))
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open instruction file %q: %w", path, err)
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, int64(remaining)+1))
	if err != nil {
		return nil, fmt.Errorf("read instruction file %q: %w", path, err)
	}
	if len(content) > remaining {
		return nil, invalidInstructionFiles("instruction file contents exceed 64 KiB combined")
	}
	if !utf8.Valid(content) {
		return nil, invalidInstructionFiles(fmt.Sprintf("instruction file %q must contain UTF-8 text", path))
	}
	return content, nil
}

func invalidInstructionFiles(message string) error {
	return temporal.NewNonRetryableApplicationError(message, "InvalidInstructionFiles", nil)
}
