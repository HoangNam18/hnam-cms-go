package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"

	"hnamcms/internal/content"
)

func manageLocales(ctx context.Context, path string, args []string) error {
	flags := flag.NewFlagSet("locales", flag.ContinueOnError)
	defaultFlag := flags.String("default", "", "default site locale")
	enabledFlag := flags.String("enabled", "", "comma-separated enabled locales")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("locales does not accept positional arguments")
	}
	var newDefault, enabled *string
	flags.Visit(func(option *flag.Flag) {
		switch option.Name {
		case "default":
			newDefault = defaultFlag
		case "enabled":
			enabled = enabledFlag
		}
	})
	var settings content.SiteLocales
	var err error
	if newDefault == nil && enabled == nil {
		settings, err = content.ReadLocales(ctx, path)
	} else {
		settings, err = content.WriteLocales(ctx, path, newDefault, enabled)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(settings)
}
