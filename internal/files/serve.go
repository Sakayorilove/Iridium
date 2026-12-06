package files

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Files whose bytes are hashed for the sha256 header on first serving; larger ones get it once
// worked out (by .../info or an upload's check).
const sumOnServe = 64 << 20

// sandbox is every served file's Content-Security-Policy: nothing in it runs or loads, so an
// SVG or HTML file cannot act as the page.
const sandbox = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; media-src 'self'; sandbox"

// ServeFile serves the file at path (checked by the caller): Range and If-Range, ETag from its
// size and modification time, its sha256 in Repr-Digest and X-Sha256 where known, its sniffed
// type, and the sandbox CSP. Images, video, audio, PDF and plain text show inline; the rest,
// and any with ?download, download.
func (s *Service) ServeFile(w http.ResponseWriter, r *http.Request, path string) {
	if HTMLPreview(r) {
		f, err := os.Open(path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		ServeHTMLPreview(w, r, filepath.Base(path), f)
		return
	}
	s.serve(w, r, path, sniff(path), r.URL.Query().Has("download"))
}

// HTMLPreview is requested only by the interactive viewer. A download always gets original bytes.
func HTMLPreview(r *http.Request) bool {
	q := r.URL.Query()
	return q.Get("preview") == "html" && !q.Has("download")
}

const maxHTMLPreview = 8 << 20

// ServeHTMLPreview runs the document in a unique origin even when opened outside the viewer.
// Codex fragments can load the published visualization runtime, including its versioned imports.
func ServeHTMLPreview(w http.ResponseWriter, r *http.Request, name string, src io.Reader) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".htm":
	default:
		http.Error(w, "HTML required", http.StatusUnsupportedMediaType)
		return
	}
	b, err := io.ReadAll(io.LimitReader(src, maxHTMLPreview+1))
	if err != nil {
		http.Error(w, "unreadable file", http.StatusBadRequest)
		return
	}
	if len(b) > maxHTMLPreview {
		http.Error(w, "HTML preview exceeds 8 MB", http.StatusRequestEntityTooLarge)
		return
	}
	const runtime = "https://persistent.oaistatic.com/plugins/visualize/"
	h := w.Header()
	h.Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' "+runtime+
		"; style-src 'unsafe-inline' "+runtime+"; img-src data: blob:; font-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "private, no-store")
	// Archify exports a whole page. Codex normally writes an HTML fragment.
	start := bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	head := bytes.ToLower(start[:min(len(start), 1024)])
	if !bytes.Contains(head, []byte("<!doctype")) && !bytes.Contains(head, []byte("<html")) {
		b = append([]byte(htmlFragmentHead), start...)
	}
	serveContent(w, r, name, "text/html; charset=utf-8", time.Time{}, bytes.NewReader(b), false)
}

const htmlFragmentHead = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<style>
:root {
  color-scheme: light dark;
  --background: Canvas;
  --foreground: CanvasText;
  --card: Canvas;
  --card-foreground: CanvasText;
  --muted: color-mix(in srgb, CanvasText 7%, Canvas);
  --muted-foreground: color-mix(in srgb, CanvasText 70%, Canvas);
  --border: color-mix(in srgb, CanvasText 16%, Canvas);
  --font-size-base: 14px;
  --blue: #3973c4;
  --green: #34855d;
  --orange: #bd6227;
  --red: #c0444b;
  --purple: #8053b4;
  --yellow: #9b7823;
  --accent: var(--muted);
  --accent-foreground: CanvasText;
  --primary: CanvasText;
  --primary-foreground: Canvas;
  --viz-series-1: var(--blue);
  --viz-series-2: var(--orange);
  --viz-series-3: var(--green);
  --viz-series-4: var(--purple);
}
body { margin: 12px; font: var(--font-size-base)/1.5 system-ui, sans-serif; background: Canvas; color: CanvasText; }
h1, h2, h3, p { margin: 0; }
section + section { margin-block-start: 12px; }
.text-small { font-size: 12px; }
.text-muted { color: var(--muted-foreground); }
.tabular-nums { font-variant-numeric: tabular-nums; }
</style>`

func (s *Service) serve(w http.ResponseWriter, r *http.Request, path, typ string, download bool) {
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("ETag", ETag(st))
	h.Set("Cache-Control", "private, no-cache")
	if kept, _ := r.Context().Value(keptKey{}).(bool); kept {
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	}
	h.Set("Content-Security-Policy", sandbox)
	h.Set("Accept-Ranges", "bytes")
	sum, ok := s.knownSum(path, st)
	if !ok && st.Size() <= sumOnServe && r.Method == http.MethodGet && r.Header.Get("Range") == "" {
		sum, err = s.Sum(path)
		ok = err == nil
	}
	if ok {
		h.Set("X-Sha256", sum)
		if b, err := hexToBase64(sum); err == nil {
			h.Set("Repr-Digest", "sha-256=:"+b+":")
		}
	}
	serveContent(w, r, st.Name(), typ, st.ModTime(), f, download || !inline(typ))
}

// ServePathContent serves a regular file read by path (checked by the caller, local or remote):
// Range via http.ServeContent, no-store, same-origin CORP and a strict sandbox CSP. Only raster
// images and PDF show inline; everything else, and any with ?download, downloads as
// application/octet-stream.
func ServePathContent(w http.ResponseWriter, r *http.Request, name string, mtime time.Time, src io.ReadSeeker) {
	if HTMLPreview(r) {
		ServeHTMLPreview(w, r, name, src)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	typ := "application/octet-stream"
	if !r.URL.Query().Has("download") {
		switch candidate := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); candidate {
		case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/bmp", "application/pdf":
			typ = candidate
		}
	}
	serveContent(w, r, name, typ, mtime, src, typ == "application/octet-stream")
}

func serveContent(w http.ResponseWriter, r *http.Request, name, typ string, mtime time.Time, src io.ReadSeeker, download bool) {
	disp := "inline"
	if download {
		disp = "attachment"
	}
	h := w.Header()
	h.Set("Content-Type", typ)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": name}))
	http.ServeContent(w, r, name, mtime, src)
}

// keptKey marks a request whose answer may be kept for good (Thumb).
type keptKey struct{}

// ETag is a file's validator: its size and modification time.
func ETag(st os.FileInfo) string {
	return fmt.Sprintf(`"%s-%s"`, strconv.FormatInt(st.Size(), 36), strconv.FormatInt(st.ModTime().UnixNano(), 36))
}

func inline(typ string) bool {
	b := baseType(typ)
	switch {
	case strings.HasPrefix(b, "image/"), strings.HasPrefix(b, "video/"), strings.HasPrefix(b, "audio/"):
		return true
	case b == "application/pdf", b == "text/plain", b == "text/markdown", b == "application/json", b == "text/csv":
		return true
	}
	return false
}
