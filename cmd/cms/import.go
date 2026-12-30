package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"

	"hnamcms/internal/content"
)

func importContent(ctx context.Context, db string, args []string) error {
	flags := flag.NewFlagSet("import-json", flag.ContinueOnError)
	file := flags.String("file", "", "versioned content snapshot file")
	dryRun := flags.Bool("dry-run", false, "validate the import without writing")
	actor := flags.String("withdrawal-actor", "", "active administrator to attribute restored withdrawals to")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("import-json does not accept positional arguments")
	}
	report, err := content.ImportJSON(ctx, db, *file, *actor, *dryRun)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}
