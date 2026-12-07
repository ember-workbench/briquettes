// Package repositories defines the public view of configured repositories,
// independently of repository bindings frozen into work items.
package repositories

// Repository identifies a configured repository selectable for work.
type Repository struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}
