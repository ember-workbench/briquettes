package server

import (
	"net/http"

	"github.com/ember-workbench/briquettes/tests/fixtures/briquetteshttp"
)

func newFixture(service Service, mcp http.Handler, options ...Options) (http.Handler, error) {
	var opts Options
	if len(options) != 0 {
		opts = options[0]
	}
	opts.Surface, opts.Browser = OperatorSurface, briquetteshttp.Browser{}
	operator, err := New(service, nil, opts)
	if err != nil {
		return nil, err
	}
	machine, err := New(service, mcp, Options{Surface: MachineSurface, Callback: briquetteshttp.Callback{}})
	if err != nil {
		return nil, err
	}
	return briquetteshttp.Combine(operator, machine), nil
}
