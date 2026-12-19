// Command serve is the local static server for docs/.
//
// Usage:
//
//	go run ./cmd/serve [-addr 127.0.0.1:8080] [dir]
//
// The positional directory defaults to "docs". It serves exact MIME types,
// raw .gz bytes (never Content-Encoding: gzip), explicit Content-Length, and
// returns 404 for missing files with no directory listing or SPA fallback.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var contentTypes = map[string]string{
	".html":    "text/html",
	".css":     "text/css",
	".js":      "text/javascript",
	".json":    "application/json",
	".geojson": "application/geo+json",
	".wasm":    "application/wasm",
	".gz":      "application/gzip",
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "usage: serve [-addr host:port] [dir]\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	dir := "docs"
	if flag.NArg() > 1 {
		flag.Usage()
		os.Exit(2)
	}
	if flag.NArg() == 1 {
		dir = flag.Arg(0)
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		log.Fatalf("serve: %v", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		log.Fatalf("serve: %v", err)
	}
	if !info.IsDir() {
		log.Fatalf("serve: %s is not a directory", dir)
	}

	logger := log.New(os.Stdout, "", log.LstdFlags)
	logger.Printf("serving %s on http://%s/", dir, *addr)
	h := &handler{root: root}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           logRequests(logger, h),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("serve: %v", err)
	}
}

type handler struct {
	root string
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	upath := r.URL.Path
	if upath == "" {
		upath = "/"
	}
	if !strings.HasPrefix(upath, "/") {
		upath = "/" + upath
	}
	if strings.ContainsAny(upath, "\\\x00") {
		http.NotFound(w, r)
		return
	}
	if upath == "/" {
		upath = "/index.html"
	}
	// No directory listings and no SPA fallback: only exact files are served.
	if strings.HasSuffix(upath, "/") {
		http.NotFound(w, r)
		return
	}
	clean := path.Clean(upath)
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		http.NotFound(w, r)
		return
	}
	local := filepath.Join(h.root, filepath.FromSlash(rel))
	if !withinRoot(h.root, local) {
		http.NotFound(w, r)
		return
	}

	f, err := os.Open(local)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}

	ctype, ok := contentTypes[strings.ToLower(filepath.Ext(local))]
	if !ok {
		ctype = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	// Never set Content-Encoding: .gz is served as raw bytes (the worker
	// checks for the 1f 8b gzip magic itself).
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func withinRoot(root, local string) bool {
	rel, err := filepath.Rel(root, local)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return !filepath.IsAbs(rel)
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += int64(n)
	return n, err
}

func logRequests(logger *log.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		logger.Printf("%s %s -> %d (%d bytes)", r.Method, r.URL.RequestURI(), sw.status, sw.bytes)
	})
}
