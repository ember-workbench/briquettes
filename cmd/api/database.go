package main

import (
	"os"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
	apidatabase "github.com/ember-workbench/briquettes/internal/api/database"
)

type settings struct {
	databaseURL string
	apiToken    string
}

func loadSettings() settings {
	address := os.Getenv(apidatabase.EnvURL)
	result := settings{databaseURL: address, apiToken: os.Getenv(apiauth.EnvToken)}
	return result
}
