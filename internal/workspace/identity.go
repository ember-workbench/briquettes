package workspace

import (
	"fmt"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// ID selects a named directory, independently of step visits and activity attempts.
type ID struct {
	ExecutionID string `json:"execution_id"`
	Group       string `json:"group"`
	Name        string `json:"name"`
}

// For binds an explicitly selected directory to the execution and storage group.
func For(inv stepcontract.Invocation, group, name string) ID {
	return ID{ExecutionID: inv.ExecutionID, Group: group, Name: name}
}

// ValidateFor prevents traversal and cross-execution or cross-group access.
func (id ID) ValidateFor(inv stepcontract.Invocation, group string) error {
	if err := id.Validate(); err != nil {
		return err
	}
	if id.Group != group || id.ExecutionID != inv.ExecutionID {
		return fmt.Errorf("workspace identity does not match invocation")
	}
	return nil
}

// Validate checks an exported workspace reference before resolving its path.
func (id ID) Validate() error {
	if !stepcontract.ValidID(id.ExecutionID) || !stepcontract.ValidID(id.Group) || !stepcontract.ValidID(id.Name) {
		return fmt.Errorf("invalid workspace reference")
	}
	return nil
}

// ValueType supplies the shared workspace-reference binding contract.
var ValueType = stepcontract.JSONType[ID]("workspace", ID.Validate)
