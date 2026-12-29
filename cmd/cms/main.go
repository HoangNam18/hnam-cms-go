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
	"os"
	"os/signal"
	"syscall"
	"time"

	"hnamcms/internal/admin"
	"hnamcms/internal/content"
	"hnamcms/internal/site"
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
		fmt.Fprintln(root.Output(), "Usage: cms [-db path] {serve | draft | edit | revisions | publish | user | worker} [options]")
		root.PrintDefaults()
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
	if command == "user" {
		return manageUsers(ctx, *dbPath, root.Args()[1:])
	}
	options := flag.NewFlagSet(command, flag.ContinueOnError)
	var action func(*content.Store) error
	var timeouts *serverTimeouts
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
		timeouts = registerTimeouts(options)
		action = func(store *content.Store) error { return serve(ctx, *addr, *origin, store, *timeouts) }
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
	if timeouts != nil {
		if err := timeouts.validate(); err != nil {
			return err
		}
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
		fmt.Fprintln(os.Stdout, "Usage: cms user {create | disable} -username USER [-role ROLE]")
		return nil
	}
	action := args[0]
	if action != "create" && action != "disable" {
		return errors.New("user command must be create or disable")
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
	if action == "disable" {
		return store.DisableUser(ctx, *username)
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

type serverTimeouts struct {
	readHeader, write, idle, shutdown time.Duration
}

func registerTimeouts(options *flag.FlagSet) *serverTimeouts {
	var t serverTimeouts
	options.DurationVar(&t.readHeader, "read-header-timeout", 5*time.Second, "time allowed to read request headers")
	options.DurationVar(&t.write, "write-timeout", 15*time.Second, "time allowed to write a response")
	options.DurationVar(&t.idle, "idle-timeout", time.Minute, "time to wait for the next request on an idle connection")
	options.DurationVar(&t.shutdown, "shutdown-timeout", 5*time.Second, "time allowed for graceful shutdown")
	return &t
}

func (t serverTimeouts) validate() error {
	switch {
	case t.readHeader <= 0:
		return errors.New("-read-header-timeout must be positive")
	case t.write <= 0:
		return errors.New("-write-timeout must be positive")
	case t.idle <= 0:
		return errors.New("-idle-timeout must be positive")
	case t.shutdown <= 0:
		return errors.New("-shutdown-timeout must be positive")
	}
	return nil
}

func serve(ctx context.Context, addr, origin string, store *content.Store, timeouts serverTimeouts) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	publicOrigin, err := site.CanonicalOrigin(origin, listener.Addr())
	if err != nil {
		return err
	}
	publicHandler, err := site.NewWithOrigin(store, publicOrigin)
	if err != nil {
		return err
	}
	handler, err := admin.New(store, publicHandler, origin, listener.Addr())
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: timeouts.readHeader,
		WriteTimeout:      timeouts.write,
		IdleTimeout:       timeouts.idle,
	}
	serverResult := make(chan error, 1)
	go func() { serverResult <- server.Serve(listener) }()
	log.Printf("Serving CMS at http://%s", listener.Addr())

	select {
	case err := <-serverResult:
		return err
	case <-ctx.Done():
		ctx, cancel := context.WithTimeout(context.Background(), timeouts.shutdown)
		defer cancel()
		return server.Shutdown(ctx)
	}
}
