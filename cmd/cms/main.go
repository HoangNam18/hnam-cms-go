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
	dbPath := root.String("db", "cms.db", "đường dẫn tệp SQLite")
	root.Usage = func() {
		fmt.Fprintln(root.Output(), "Cách dùng  cms [-db path] {serve | draft | edit | revisions | publish | user | preview-wxr} [tùy chọn]")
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
	if command == "user" {
		return manageUsers(ctx, *dbPath, root.Args()[1:])
	}
	options := flag.NewFlagSet(command, flag.ContinueOnError)
	var action func(*content.Store) error
	switch command {
	case "preview-wxr":
		if root.NArg() != 2 {
			return errors.New("cách dùng: cms preview-wxr export.xml")
		}
		file, err := os.Open(root.Arg(1))
		if err != nil {
			return err
		}
		defer file.Close()
		report, err := content.PreviewWXR(file)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	case "serve":
		addr := options.String("addr", "127.0.0.1:8098", "địa chỉ HTTP")
		origin := options.String("origin", "", "địa chỉ gốc của trình duyệt khi dùng quản trị")
		action = func(store *content.Store) error { return serve(ctx, *addr, *origin, store) }
	case "draft":
		slug := options.String("slug", "", "đường dẫn bài viết")
		title := options.String("title", "", "tiêu đề bài viết")
		file := options.String("file", "", "tệp nội dung UTF-8")
		action = func(store *content.Store) error {
			body, err := readBody(*file)
			if err != nil {
				return err
			}
			if err := store.CreateDraft(ctx, *slug, *title, body); err != nil {
				return err
			}
			fmt.Printf("Đã lưu bản nháp %s\n", *slug)
			return nil
		}
	case "publish":
		slug := options.String("slug", "", "đường dẫn bài viết")
		revision := options.Int64("revision", 0, "ID revision đã kiểm tra")
		version := options.Int64("version", 0, "phiên bản bản nháp đã kiểm tra")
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
				return errors.New("cần cung cấp cả -revision và -version với số dương")
			}
			if err != nil {
				return err
			}
			fmt.Printf("Bài viết đã xuất bản tại /articles/%s\n", *slug)
			return nil
		}
	case "edit":
		slug := options.String("slug", "", "đường dẫn bài viết")
		title := options.String("title", "", "tiêu đề bài viết")
		file := options.String("file", "", "tệp nội dung UTF-8")
		version := options.Int64("version", 0, "phiên bản bản nháp đang chỉnh sửa")
		action = func(store *content.Store) error {
			if *version < 1 {
				return errors.New("cần cung cấp -version với số dương")
			}
			body, err := readBody(*file)
			if err != nil {
				return err
			}
			return store.SaveDraft(ctx, *slug, *title, body, *version)
		}
	case "revisions":
		slug := options.String("slug", "", "đường dẫn bài viết")
		action = func(store *content.Store) error {
			history, err := store.GetHistory(ctx, *slug)
			if err != nil {
				return err
			}
			return json.NewEncoder(os.Stdout).Encode(history)
		}
	default:
		return fmt.Errorf("lệnh không hợp lệ %q", command)
	}
	if err := options.Parse(root.Args()[1:]); err != nil {
		return err
	}
	if options.NArg() > 0 {
		return fmt.Errorf("tham số vị trí không hợp lệ %q", options.Arg(0))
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
		return "", errors.New("lệnh draft cần -file")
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
		fmt.Fprintln(os.Stdout, "Cách dùng  cms user {create | disable} -username USER [-role ROLE]")
		return nil
	}
	action := args[0]
	if action != "create" && action != "disable" {
		return errors.New("user command must be create or disable")
	}
	options := flag.NewFlagSet(action, flag.ContinueOnError)
	username := options.String("username", "", "tên tài khoản")
	var role *string
	if action == "create" {
		role = options.String("role", "", "editor, publisher hoặc administrator")
	}
	if err := options.Parse(args[1:]); err != nil {
		return err
	}
	if options.NArg() != 0 || *username == "" {
		return errors.New("cần cung cấp -username")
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
		return errors.New("cần truyền mật khẩu qua stdin từ nguồn không hiện ký tự")
	}
	password, err := io.ReadAll(io.LimitReader(os.Stdin, 1027))
	if err != nil {
		return err
	}
	defer clear(password)
	return store.CreateUser(ctx, *username, *role, bytes.TrimSuffix(bytes.TrimSuffix(password, []byte("\n")), []byte("\r")))
}

func serve(ctx context.Context, addr, origin string, store *content.Store) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	handler, err := admin.New(store, site.New(store), origin, listener.Addr())
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       time.Minute,
	}
	serverResult := make(chan error, 1)
	go func() { serverResult <- server.Serve(listener) }()
	log.Printf("Phục vụ CMS tại http://%s", listener.Addr())

	select {
	case err := <-serverResult:
		return err
	case <-ctx.Done():
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(ctx)
	}
}
