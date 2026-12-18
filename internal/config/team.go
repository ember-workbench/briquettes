package config

// AgentRef identifies an agent by its deployed name.
type AgentRef struct {
	Name string `json:"name"`
}

// Expert supplies guidance the foreman uses to select a delegate.
type Expert struct {
	Description string `yaml:"description"`
}

// Team selects one foreman and zero or more delegates keyed by agent name.
// Briquettes freezes this selection when it creates a work item.
type Team struct {
	Name    string            `yaml:"name"`
	Foreman string            `yaml:"foreman"`
	Experts map[string]Expert `yaml:"experts"`
}
