package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"hnamcms/internal/admin"
	"hnamcms/internal/content"
	"hnamcms/internal/site"
	"hnamcms/internal/telemetry"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	root := flag.NewFlagSet("cms", flag.ContinueOnError)
	driver := root.String("db-driver", "sqlite", "Storage adapter for the database path")
	dbPath := root.String("db", "cms.db", "SQLite database path")
	root.Usage = func() {
		fmt.Fprintln(root.Output(), "Usage: cms [-db path] {serve | draft | edit | revisions | publish | user | worker | export-json | import-json | export-static | db} [options]")
		root.PrintDefaults()
		fmt.Fprintln(root.Output(), "Use locales to view or configure site languages.")
	}
	if err := root.Parse(args); err != nil {
		return err
	}
	if *driver != "sqlite" {
		return errors.New("unsupported database driver")
	}
	if root.NArg() == 0 {
		root.Usage()
		return flag.ErrHelp
	}
	command := root.Arg(0)
	if command == "locales" {
		return manageLocales(ctx, *dbPath, root.Args()[1:])
	}
	if command == "db" {
		return manageDatabase(ctx, *dbPath, root.Args()[1:])
	}
	if command == "import-json" {
		return importContent(ctx, *dbPath, root.Args()[1:])
	}
	if command == "export-static" {
		options := flag.NewFlagSet(command, flag.ContinueOnError)
		output := options.String("out", "", "static export directory")
		origin := options.String("origin", "", "canonical origin for the sitemap")
		if err := options.Parse(root.Args()[1:]); err != nil {
			return err
		}
		if options.NArg() != 0 {
			return errors.New("export-static does not accept positional arguments")
		}
		return site.ExportStatic(ctx, *dbPath, *output, *origin)
	}
	if command == "user" {
		return manageUsers(ctx, *dbPath, root.Args()[1:])
	}
	if command == "revisions" && root.NArg() > 1 && root.Arg(1) == "prune" {
		options := flag.NewFlagSet("revisions prune", flag.ContinueOnError)
		slug := options.String("slug", "", "article slug")
		keep := options.Int("keep", -1, "number of newest revisions to keep")
		dryRun := options.Bool("dry-run", false, "list candidates without writing")
		if err := options.Parse(root.Args()[2:]); err != nil {
			return err
		}
		if options.NArg() != 0 {
			return errors.New("revisions prune does not accept positional arguments")
		}
		ids, err := content.PruneRevisions(ctx, *dbPath, *slug, *keep, *dryRun)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(ids)
	}
	options := flag.NewFlagSet(command, flag.ContinueOnError)
	var action func(*content.Store) error
	switch command {
	case "worker":
		once := options.Bool("once", false, "process at most one due job")
		status := options.Bool("status", false, "print publication queue status")
		action = func(store *content.Store) error {
			if *status && *once {
				return errors.New("-once and -status are mutually exclusive")
			}
			if *status {
				value, err := store.QueueStatus(ctx)
				if err != nil {
					return err
				}
				return json.NewEncoder(os.Stdout).Encode(value)
			}
			return store.RunWorker(ctx, *once)
		}
	case "serve":
		addr := options.String("addr", "127.0.0.1:8098", "HTTP listen address")
		origin := options.String("origin", "", "browser origin for administration")
		metrics := options.String("metrics-addr", "", "optional loopback metrics address")
		templates := options.String("templates-dir", "", "directory containing an optional public page.html")
		var proxies []netip.Prefix
		options.Func("trusted-proxy", "CIDR of a trusted reverse proxy for login throttling (repeatable)", func(value string) error {
			prefix, err := netip.ParsePrefix(value)
			if err != nil {
				return err
			}
			if prefix.Addr().Is4In6() {
				return errors.New("use native IPv4 CIDR notation")
			}
			proxies = append(proxies, prefix.Masked())
			return nil
		})
		action = func(store *content.Store) error {
			return serve(ctx, *addr, *origin, *metrics, *templates, store, proxies)
		}
	case "draft":
		slug := options.String("slug", "", "article slug")
		title := options.String("title", "", "article title")
		file := options.String("file", "", "UTF-8 content file")
		action = func(store *content.Store) error {
			body, err := readBody(*file)
			if err != nil {
				return err
			}
			if err := store.CreateDraft(ctx, *slug, *title, body); err != nil {
				return err
			}
			fmt.Printf("Saved draft %s\n", *slug)
			return nil
		}
	case "publish":
		slug := options.String("slug", "", "article slug")
		revision := options.Int64("revision", 0, "reviewed revision ID")
		version := options.Int64("version", 0, "reviewed draft version")
		action = func(store *content.Store) error {
			explicit := false
			options.Visit(func(setting *flag.Flag) {
				explicit = explicit || setting.Name == "revision" || setting.Name == "version"
			})
			var err error
			switch {
			case !explicit:
				err = store.Publish(ctx, *slug)
			case *revision > 0 && *version > 0:
				err = store.PublishRevision(ctx, *slug, content.Publication{RevisionID: *revision, LockVersion: *version})
			default:
				return errors.New("-revision and -version must both be positive")
			}
			if err != nil {
				return err
			}
			fmt.Printf("Published article at /articles/%s\n", *slug)
			return nil
		}
	case "edit":
		slug := options.String("slug", "", "article slug")
		title := options.String("title", "", "article title")
		file := options.String("file", "", "UTF-8 content file")
		version := options.Int64("version", 0, "version of the draft being edited")
		action = func(store *content.Store) error {
			if *version < 1 {
				return errors.New("-version must be positive")
			}
			body, err := readBody(*file)
			if err != nil {
				return err
			}
			return store.SaveDraft(ctx, *slug, *title, body, *version)
		}
	case "export-json":
		// Export opens SQLite read-only after CLI validation.
	case "revisions":
		slug := options.String("slug", "", "article slug")
		action = func(store *content.Store) error {
			history, err := store.GetHistory(ctx, *slug)
			if err != nil {
				return err
			}
			return json.NewEncoder(os.Stdout).Encode(history)
		}
	default:
		return fmt.Errorf("unknown command %q", command)
	}
	if err := options.Parse(root.Args()[1:]); err != nil {
		return err
	}
	if options.NArg() > 0 {
		return fmt.Errorf("unexpected positional argument %q", options.Arg(0))
	}
	if command == "export-json" {
		value, err := content.ExportJSON(ctx, *dbPath)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(os.Stdout, value)
		return err
	}
	openStore := content.Open
	if command == "worker" {
		openStore = content.OpenWorker
	}
	store, err := openStore(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	return action(store)
}

func readBody(path string) (string, error) {
	if path == "" {
		return "", errors.New("-file is required")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, content.MaxBodyBytes+1))
	return string(body), err
}

func manageUsers(ctx context.Context, path string, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Usage: cms user {create | disable | sessions | revoke-sessions} -username USER [-role ROLE]")
		return nil
	}
	action := args[0]
	switch action {
	case "create", "disable", "sessions", "revoke-sessions":
	default:
		return errors.New("user command must be create, disable, sessions, or revoke-sessions")
	}
	options := flag.NewFlagSet(action, flag.ContinueOnError)
	username := options.String("username", "", "username")
	var role *string
	if action == "create" {
		role = options.String("role", "", "editor, publisher or administrator")
	}
	if err := options.Parse(args[1:]); err != nil {
		return err
	}
	if options.NArg() != 0 || *username == "" {
		return errors.New("-username is required")
	}
	store, err := content.Open(ctx, path)
	if err != nil {
		return err
	}
	defer store.Close()
	switch action {
	case "disable":
		return store.DisableUser(ctx, *username)
	case "sessions":
		expiries, err := store.SessionExpiries(ctx, *username)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{
			"username": *username, "count": len(expiries), "expires_at": expiries,
		})
	case "revoke-sessions":
		count, err := store.RevokeSessions(ctx, *username)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"username": *username, "revoked": count})
	}
	info, err := os.Stdin.Stat()
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeCharDevice != 0 {
		return errors.New("read the password from stdin using a source that does not echo input")
	}
	password, err := io.ReadAll(io.LimitReader(os.Stdin, 1027))
	if err != nil {
		return err
	}
	defer clear(password)
	return store.CreateUser(ctx, *username, *role, bytes.TrimSuffix(bytes.TrimSuffix(password, []byte("\n")), []byte("\r")))
}

func serve(ctx context.Context, addr, origin, metrics, templates string, store *content.Store, proxies []netip.Prefix) error {
	publicPage, err := site.LoadPublicTemplate(templates)
	if err != nil {
		return err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	publicOrigin, err := site.CanonicalOrigin(origin, listener.Addr())
	if err != nil {
		return err
	}
	publicHandler, err := site.NewWithPublicTemplate(store, publicOrigin, publicPage)
	if err != nil {
		return err
	}
	handler, err := admin.NewWithTrustedProxies(store, publicHandler, origin, listener.Addr(), proxies)
	if err != nil {
		return err
	}
	if metrics != "" {
		closeMetrics, err := telemetry.Listen(metrics)
		if err != nil {
			return err
		}
		defer closeMetrics()
		handler = telemetry.Observe(handler)
	}
	server := &http.Server{
		Handler:           site.WithSearch(store, handler),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       time.Minute,
	}
	serverResult := make(chan error, 1)
	go func() { serverResult <- server.Serve(listener) }()
	log.Printf("Serving CMS at http://%s", listener.Addr())

	select {
	case err := <-serverResult:
		return err
	case <-ctx.Done():
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			return err
		}
		if err := store.CheckpointAfterShutdown(ctx); err != nil {
			log.Printf("SQLite shutdown checkpoint: %v", err)
		}
		return nil
	}
}
