package briquettescli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"

	"github.com/ember-workbench/briquettes/internal/buildinfo"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func versionCommand(ctx context.Context, args []string, out, diagnostic io.Writer) error {
	options, flags, err := commandFlags("version", diagnostic)
	if err != nil {
		return err
	}
	flags.Usage = func() {}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			api, err := apiHelp("version")
			if err != nil {
				return err
			}
			return writeCommandHelp(out, "version", commandHelp["version"], api, flags)
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected version arguments: %v", flags.Args())
	}
	build := buildinfo.Current()
	if _, err := fmt.Fprintf(out, "Client Version: %s (revision %s, modified=%t)\n", build.Version, build.Revision, build.Modified); err != nil {
		return err
	}
	server, err := serverVersion(ctx, options)
	if err != nil {
		if _, writeErr := fmt.Fprintln(out, "Server Version: unavailable"); writeErr != nil {
			return writeErr
		}
		return fmt.Errorf("read API version: %w", err)
	}
	_, err = fmt.Fprintf(out, "Server Version: %s (revision %s, modified=%t; API %s)\n", server.Version, server.Revision, server.Modified, server.ContractVersion)
	return err
}

func serverVersion(ctx context.Context, options *commandOptions) (wire.ServiceInfo, error) {
	var info wire.ServiceInfo
	if err := options.resolveConnection(); err != nil {
		return info, err
	}
	client, err := newExecutionClientWithToken(options.url, false, options.token)
	if err != nil {
		return info, err
	}
	response, err := client.rest.GetServiceInfo(ctx)
	if err != nil {
		return info, err
	}
	if err := decodeRESTResponse(response, http.StatusOK, &info); err != nil {
		return info, err
	}
	if info.Version == "" {
		return info, fmt.Errorf("server does not report application version; upgrade the API")
	}
	return info, nil
}
