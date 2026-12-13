package main

import (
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
	dbPath := root.String("db", "cms.db", "SQLite database path")
	root.Usage = func() {
		fmt.Fprintln(root.Output(), "Usage: cms [-db path] {serve | draft | edit | revisions | publish} [options]")
		root.PrintDefaults()
	}
	if err := root.Parse(args); err != nil {
		return err
	}
	if root.NArg() == 0 {
		root.Usage()
		return flag.ErrHelp
	}
	command := root.Arg(0)
	options := flag.NewFlagSet(command, flag.ContinueOnError)
	var action func(*content.Store) error
	switch command {
	case "serve":
		addr := options.String("addr", "127.0.0.1:8098", "HTTP listen address")
		action = func(store *content.Store) error { return serve(ctx, *addr, site.New(store)) }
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
	store, err := content.Open(ctx, *dbPath)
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

func serve(ctx context.Context, addr string, handler http.Handler) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	server := &http.Server{
		Handler:           handler,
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
		return server.Shutdown(ctx)
	}
}
