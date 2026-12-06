package files

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/pathsafe"
)

func TestCodexVisualizationAttachment(t *testing.T) {
	r := newRig(t)
	const thread = "00000000-0000-7000-8000-000000000001"
	const html = "<h2>System diagram</h2><script>document.title = 'Diagram'</script>"
	home := filepath.Join(r.work, "codex")
	path := r.file("codex/visualizations/2020/01/02/"+thread+"/architecture.html", html)
	r.s.o.Guard = pathsafe.New(nil, []string{home}, nil)
	r.s.o.CodexThread = func(session string) (string, string) {
		if session == "s1" {
			return home, thread
		}
		return "", ""
	}
	marker := func(path string) string {
		b, _ := json.Marshal(map[string]string{"path": path, "title": "Architecture"})
		return visualizationMarker + string(b) + ""
	}
	plain := marker(path)
	if _, err := r.s.Link("s1", path); err == nil {
		t.Fatal("generic link unexpectedly allowed a file in Codex's home")
	}
	foreign := r.file("codex/visualizations/2020/01/02/00000000-0000-7000-8000-000000000002/architecture.html", html)
	outside := r.file("codex/architecture.html", html)
	for _, text := range []string{marker(foreign), marker(outside), "```\n" + plain + "\n```"} {
		if got := r.s.VisualizationText("s1", text); got != text {
			t.Fatalf("unavailable or quoted marker resolved: %q", got)
		}
	}
	if got := r.s.VisualizationText("s2", plain); got != plain {
		t.Fatal("a different session resolved the artifact")
	}
	blocks := []api.Block{{Kind: api.BlockKindAssistant, Text: "Diagram\n\n" + plain}}
	r.s.AnnotateBlocks("s1", "", blocks)
	if len(blocks[0].Files) != 1 || !strings.Contains(blocks[0].Text, "![Architecture](ir:") {
		t.Fatalf("expected inline attachment: %+v", blocks[0])
	}
	f := blocks[0].Files[0]
	if got := r.s.VisualizationText("s1", plain); !strings.Contains(got, f.Path) {
		t.Fatal("history read did not reuse the snapshot")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	attachment, err := r.s.Lookup("s1", f.Ref)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r.s.ServeFile(w, httptest.NewRequest("GET", "/x?preview=html", nil), attachment)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), html) ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox allow-scripts; default-src 'none'") {
		t.Fatalf("interactive preview: %d %s", w.Code, w.Header())
	}
	w = httptest.NewRecorder()
	r.s.ServeFile(w, httptest.NewRequest("GET", "/x?download&preview=html", nil), attachment)
	if w.Body.String() != html || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") ||
		strings.Contains(w.Header().Get("Content-Security-Policy"), "allow-scripts") {
		t.Fatalf("original download: %d %s", w.Code, w.Header())
	}
}

func TestHTMLPreviewPreservesFullDocument(t *testing.T) {
	const html = "<!doctype html><html><head><title>Archify</title></head><body>Graph</body></html>"
	r := httptest.NewRequest("GET", "/x?preview=html", nil)
	w := httptest.NewRecorder()
	ServePathContent(w, r, "architecture.html", time.Time{}, strings.NewReader(html))
	if w.Code != http.StatusOK || w.Body.String() != html || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("standalone preview: %d %s", w.Code, w.Header())
	}
	w = httptest.NewRecorder()
	ServeHTMLPreview(w, r, "diagram.svg", strings.NewReader(html))
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("non-HTML preview: %d", w.Code)
	}
}
