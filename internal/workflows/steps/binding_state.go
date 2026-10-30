package steps

// BindingState contains values visible to the interpreter. Incoming follows the
// most recent edge; Outputs keeps the latest completed visit for each named step.
type BindingState struct {
	Workflow string
	Inputs   map[string]string
	Incoming Result
	Outputs  map[string]Result
}
