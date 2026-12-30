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
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "-help" {
		fmt.Fprintln(os.Stderr, "Usage: cms [-db path] db {status [-json] | backup -out FILE}")
		return flag.ErrHelp
	}
	if args[0] == "backup" {
		options := flag.NewFlagSet("db backup", flag.ContinueOnError)
		out := options.String("out", "", "destination SQLite file")
		if err := options.Parse(args[1:]); err != nil {
			return err
		}
		if options.NArg() != 0 {
			return errors.New("db backup does not accept positional arguments")
		}
		return content.BackupDatabase(ctx, path, *out)
	}
	if args[0] != "status" {
		return fmt.Errorf("unknown db action %q", args[0])
	}
	options := flag.NewFlagSet("db status", flag.ContinueOnError)
	asJSON := options.Bool("json", false, "print machine-readable migration status")
	if err := options.Parse(args[1:]); err != nil {
		return err
	}
	if options.NArg() != 0 {
		return errors.New("db status does not accept positional arguments")
	}
	status, err := content.ReadDatabaseStatus(ctx, path)
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(status)
	}
	_, err = fmt.Printf("Schema version: %d (expected %d)\nJournal mode: %s\nArticles: %d\nRevisions: %d\nPending migrations: %d\n",
		status.UserVersion, status.ExpectedVersion, status.JournalMode, status.ArticleCount, status.RevisionCount, status.PendingMigrations)
	return err
}
