package sandboxes

import (
	"strings"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	maxPathBytes          = 4096
	maxProcessIDBytes     = 1024
	maxCommandArgs        = 128
	maxArgumentBytes      = 64 << 10
	maxEnvironmentEntries = 128
	maxFileMode           = 0777
)

func validatePath(value string) error {
	if strings.TrimSpace(value) == "" || len(value) > maxPathBytes || strings.ContainsRune(value, 0) {
		return workitems.ErrInvalid
	}
	return nil
}
func validateProcess(value string) error {
	if strings.TrimSpace(value) == "" || len(value) > maxProcessIDBytes || strings.ContainsRune(value, 0) {
		return workitems.ErrInvalid
	}
	return nil
}
func validateStart(r StartRequest) error {
	if len(r.Command) == 0 || len(r.Command) > maxCommandArgs || strings.TrimSpace(r.Command[0]) == "" || len(r.CWD) > maxPathBytes || strings.ContainsRune(r.CWD, 0) || len(r.Env) > maxEnvironmentEntries {
		return workitems.ErrInvalid
	}
	for _, arg := range r.Command {
		if len(arg) > maxArgumentBytes || strings.ContainsRune(arg, 0) {
			return workitems.ErrInvalid
		}
	}
	for k, v := range r.Env {
		if k == "" || strings.ContainsAny(k, "=\x00") || len(k) > maxArgumentBytes || len(v) > maxArgumentBytes || strings.ContainsRune(v, 0) {
			return workitems.ErrInvalid
		}
	}
	return nil
}
