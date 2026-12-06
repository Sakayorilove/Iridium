package files

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const visualizationMarker = "visualize"

var (
	visualizationLine = regexp.MustCompile(`(?m)^[\t ]*` + visualizationMarker + `(\{[^\r\n]*\})[\t ]*\r?$`)
	visualizationPath = regexp.MustCompile(`^\d{4}/\d{2}/\d{2}/([0-9a-fA-F-]{36})/[^/\\:]+(?i:\.html?)$`)
)

// VisualizationText gives native Codex visualization references as ordinary inline attachments.
// The original transcript remains unchanged. A marker may only name this thread's artifact.
func (s *Service) VisualizationText(session, text string) string {
	if s.o.CodexThread == nil || !strings.Contains(text, visualizationMarker) {
		return text
	}
	home, thread := s.o.CodexThread(session)
	if home == "" || thread == "" {
		return text
	}
	replace := func(prose string) string {
		return visualizationLine.ReplaceAllStringFunc(prose, func(line string) string {
			var ref struct{ Path, Title string }
			if len(line) > 4096 || json.Unmarshal([]byte(visualizationLine.FindStringSubmatch(line)[1]), &ref) != nil {
				return line
			}
			l, err := s.linkVisualization(session, home, thread, ref.Path)
			if err != nil {
				return line
			}
			title := strings.Join(strings.Fields(ref.Title), " ")
			if title == "" {
				title = strings.TrimSuffix(l.Name, filepath.Ext(l.Name))
			}
			title = strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`).Replace(title)
			return "\n![" + title + "](ir:" + l.ID + ")\n"
		})
	}
	var out strings.Builder
	at := 0
	for _, span := range fence.FindAllStringIndex(text, -1) {
		out.WriteString(replace(text[at:span[0]]))
		out.WriteString(text[span[0]:span[1]])
		at = span[1]
	}
	out.WriteString(replace(text[at:]))
	return out.String()
}

func (s *Service) linkVisualization(session, home, thread, path string) (link, error) {
	if !filepath.IsAbs(path) {
		return link{}, ErrBad
	}
	root := filepath.Join(home, "visualizations")
	path = filepath.Clean(path)
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return link{}, err
	}
	match := visualizationPath.FindStringSubmatch(filepath.ToSlash(rel))
	if match == nil || !strings.EqualFold(match[1], thread) {
		return link{}, ErrNoRef
	}
	visualizations, err := os.OpenRoot(root)
	if err != nil {
		return link{}, err
	}
	defer visualizations.Close()
	dir := filepath.Dir(rel)
	// Reject symlinked date or thread directories, even if the target is another in-scope thread.
	for p := dir; p != "."; p = filepath.Dir(p) {
		info, err := visualizations.Lstat(p)
		if err != nil || !info.IsDir() {
			return link{}, ErrNoRef
		}
	}
	scope, err := visualizations.OpenRoot(dir)
	if err != nil {
		return link{}, err
	}
	defer scope.Close()
	name := filepath.Base(rel)
	info, err := scope.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return link{}, ErrNotFile
	}
	f, err := scope.Open(name)
	if err != nil {
		return link{}, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxHTMLPreview {
		return link{}, ErrNotFile
	}
	s.visualizations.Lock()
	defer s.visualizations.Unlock()
	if l, ok := s.sameLink(session, path, info); ok {
		return l, nil
	}
	return s.newLink(session, path, info, f)
}
