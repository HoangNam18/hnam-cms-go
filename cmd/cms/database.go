package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"hnamcms/internal/content"
)

func manageDatabase(ctx context.Context, path string, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: cms db {status [-json] | backup -out FILE}")
	}
	options := flag.NewFlagSet("db "+args[0], flag.ContinueOnError)
	var asJSON bool
	var out string
	switch args[0] {
	case "status":
		options.BoolVar(&asJSON, "json", false, "print database status as JSON")
	case "backup":
		options.StringVar(&out, "out", "", "new SQLite backup file")
	default:
		return fmt.Errorf("unknown db command %q", args[0])
	}
	if err := options.Parse(args[1:]); err != nil {
		return err
	}
	if options.NArg() != 0 {
		return fmt.Errorf("unexpected positional argument %q", options.Arg(0))
	}
	if args[0] == "backup" {
		if out == "" {
			return errors.New("-out is required")
		}
		return content.Backup(ctx, path, out)
	}
	status, err := content.InspectDatabase(ctx, path)
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(status)
	}
	fmt.Printf("user_version: %d\nExpected schema version: %d\nPending migrations: %t\nJournal mode: %s\nArticles: %d\nRevisions: %d\n",
		status.UserVersion, status.ExpectedVersion, status.PendingMigrations, status.JournalMode, status.Articles, status.Revisions)
	return nil
}
