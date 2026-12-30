package telemetry

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"modernc.org/sqlite"
)

const mime = "text/plain; version=0.0.4; charset=utf-8"

var bounds = [...]float64{0.005, 0.025, 0.1, 0.5, 1, 5}

var counters struct {
	sync.Mutex
	status [6]uint64
	bucket [len(bounds)]uint64
	count  uint64
	sum    float64
	errors atomic.Uint64
}

func SQLiteError(err error) {
	var sqliteError *sqlite.Error
	if errors.As(err, &sqliteError) {
		counters.errors.Add(1)
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 && status >= 200 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(body)
}

func Observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		start := time.Now()
		w := &statusWriter{ResponseWriter: out}
		next.ServeHTTP(w, r)
		status := w.status
		if status == 0 {
			status = http.StatusOK
		}
		elapsed := time.Since(start).Seconds()
		counters.Lock()
		defer counters.Unlock()
		class := status / 100
		if class <= 5 {
			counters.status[class]++
		}
		for index, bound := range bounds {
			if elapsed <= bound {
				counters.bucket[index]++
			}
		}
		counters.count++
		counters.sum += elapsed
	})
}

func scrape(out io.Writer) {
	counters.Lock()
	defer counters.Unlock()
	fmt.Fprintln(out, "# TYPE hnam_cms_http_requests_total counter")
	for class := 1; class <= 5; class++ {
		fmt.Fprintf(out, "hnam_cms_http_requests_total{status_class=\"%dxx\"} %d\n", class, counters.status[class])
	}
	fmt.Fprintln(out, "# TYPE hnam_cms_http_request_duration_seconds histogram")
	for index, bound := range bounds {
		fmt.Fprintf(out, "hnam_cms_http_request_duration_seconds_bucket{le=\"%g\"} %d\n", bound, counters.bucket[index])
	}
	fmt.Fprintf(out, "hnam_cms_http_request_duration_seconds_bucket{le=\"+Inf\"} %d\n", counters.count)
	fmt.Fprintf(out, "hnam_cms_http_request_duration_seconds_sum %g\n", counters.sum)
	fmt.Fprintf(out, "hnam_cms_http_request_duration_seconds_count %d\n", counters.count)
	fmt.Fprintf(out, "# TYPE hnam_cms_sqlite_errors_total counter\nhnam_cms_sqlite_errors_total %d\n", counters.errors.Load())
}

func Listen(address string) (func(), error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return nil, errors.New("metrics address must be a loopback IP and port")
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Cache-Control", "no-store")
		scrape(w)
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("metrics: %v", err)
		}
	}()
	log.Printf("Serving metrics at http://%s", listener.Addr())
	return func() { _ = server.Close() }, nil
}
