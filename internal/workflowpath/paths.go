// Package workflowpath owns the repository layout shared by workflow loading
// and agent instruction loading.
package workflowpath

const (
	// RootDirectory contains named repository workflow folders.
	RootDirectory = ".midnight/workflows"
	// DefinitionFilename is the entry point in each workflow folder.
	DefinitionFilename = "workflow.yaml"
)

// Directory returns the repository-relative directory for a validated workflow name.
func Directory(name string) string { return RootDirectory + "/" + name }
