package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/jbltx/master-server/config"
)

// docLink is one link target found in a Markdown file.
type docLink struct {
	line   int
	target string
}

var (
	docInlineLinkRe = regexp.MustCompile(`!?\[[^\]]*\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
	docRefDefRe     = regexp.MustCompile(`^\s{0,3}\[[^\]]+\]:\s*<?(\S+?)>?(?:\s+.*)?$`)
	docHeadingRe    = regexp.MustCompile(`^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$`)
	docFenceRe      = regexp.MustCompile("^\\s{0,3}(```+|~~~+)")
	docCodeSpanRe   = regexp.MustCompile("`+[^`]*`+")
	docSchemeRe     = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
)

// docVisibleLines returns the file's lines with fenced code blocks blanked
// out, so line numbers stay correct.
func docVisibleLines(content string) []string {
	lines := strings.Split(content, "\n")
	out := make([]string, len(lines))
	fence := ""
	for i, l := range lines {
		if m := docFenceRe.FindStringSubmatch(l); m != nil {
			marker := m[1]
			if fence == "" {
				fence = marker
				continue
			}
			if marker[0] == fence[0] && len(marker) >= len(fence) {
				fence = ""
				continue
			}
		}
		if fence == "" {
			out[i] = l
		}
	}
	return out
}

// docExtractLinks finds inline links, images and reference definitions outside
// code blocks and code spans.
func docExtractLinks(content string) []docLink {
	var links []docLink
	for i, l := range docVisibleLines(content) {
		if l == "" {
			continue
		}
		l = docCodeSpanRe.ReplaceAllString(l, "")
		for _, m := range docInlineLinkRe.FindAllStringSubmatch(l, -1) {
			links = append(links, docLink{i + 1, m[1]})
		}
		if m := docRefDefRe.FindStringSubmatch(l); m != nil {
			links = append(links, docLink{i + 1, m[1]})
		}
	}
	return links
}

// docAnchor returns GitHub's anchor for a heading text, without the
// duplicate suffix.
func docAnchor(heading string) string {
	// [text](url) -> text, then drop formatting characters.
	heading = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`).ReplaceAllString(heading, "$1")
	heading = strings.ToLower(heading)
	var b strings.Builder
	for _, r := range heading {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	return b.String()
}

// docAnchors returns the set of anchors of every heading in a Markdown file.
func docAnchors(content string) map[string]bool {
	anchors := map[string]bool{}
	seen := map[string]int{}
	for _, l := range docVisibleLines(content) {
		m := docHeadingRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		a := docAnchor(m[2])
		if n := seen[a]; n > 0 {
			anchors[fmt.Sprintf("%s-%d", a, n)] = true
		} else {
			anchors[a] = true
		}
		seen[a]++
	}
	return anchors
}

// docCheckLinks checks every relative link in files (paths relative to root)
// and returns one message per problem.
func docCheckLinks(root string, files []string) []string {
	var problems []string
	absRoot, _ := filepath.Abs(root)
	anchorCache := map[string]map[string]bool{}
	anchorsOf := func(path string) map[string]bool {
		if a, ok := anchorCache[path]; ok {
			return a
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		a := docAnchors(string(data))
		anchorCache[path] = a
		return a
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", f, err))
			continue
		}
		for _, l := range docExtractLinks(string(data)) {
			if docSchemeRe.MatchString(l.target) {
				continue
			}
			where := fmt.Sprintf("%s:%d: link %q", f, l.line, l.target)
			path, frag, _ := strings.Cut(l.target, "#")
			var full string
			if path == "" {
				full = filepath.Join(absRoot, f)
			} else {
				full = filepath.Join(absRoot, filepath.Dir(f), filepath.FromSlash(path))
				rel, err := filepath.Rel(absRoot, full)
				if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					problems = append(problems, where+" escapes the repository")
					continue
				}
				if _, err := os.Stat(full); err != nil {
					problems = append(problems, where+" points to a missing file")
					continue
				}
			}
			if frag != "" && strings.HasSuffix(strings.ToLower(full), ".md") {
				if !anchorsOf(full)[frag] {
					problems = append(problems, fmt.Sprintf("%s has no heading for #%s", where, frag))
				}
			}
		}
	}
	return problems
}

// docManualFiles lists README.md, CHANGELOG.md and docs/*.md.
func docManualFiles(t *testing.T) []string {
	t.Helper()
	pages, err := filepath.Glob(filepath.Join("docs", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(pages)
	return append([]string{"README.md", "CHANGELOG.md"}, pages...)
}

func TestDocLinks(t *testing.T) {
	for _, p := range docCheckLinks(".", docManualFiles(t)) {
		t.Error(p)
	}
}

func TestDocLinksDetectsBreakage(t *testing.T) {
	dir := t.TempDir()
	md := "# Title\n\n## Some `code` here\n\n" +
		"[ok](#some-code-here) [ok file](other.md#part)\n" +
		"[bad file](missing.md)\n" +
		"[bad anchor](#nope)\n" +
		"[bad other](other.md#nope)\n" +
		"[escape](../outside.md)\n" +
		"`[ignored](missing.md)`\n" +
		"```\n[ignored](missing.md)\n```\n" +
		"[ref]: missing-ref.md\n"
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte(md), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.md"), []byte("## Part\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := docCheckLinks(dir, []string{"a.md"})
	want := []string{
		`a.md:6: link "missing.md" points to a missing file`,
		`a.md:7: link "#nope" has no heading for #nope`,
		`a.md:8: link "other.md#nope" has no heading for #nope`,
		`a.md:9: link "../outside.md" escapes the repository`,
		`a.md:14: link "missing-ref.md" points to a missing file`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDocAnchor(t *testing.T) {
	cases := []struct{ heading, want string }{
		{"Getting started", "getting-started"},
		{"The `-config` flag", "the--config-flag"},
		{"What's new? (v0.1.1)", "whats-new-v011"},
		{"Rate limit & burst", "rate-limit--burst"},
		{"See [the docs](docs/README.md)", "see-the-docs"},
		{"snake_case **bold**", "snake_case-bold"},
	}
	for _, c := range cases {
		if got := docAnchor(c.heading); got != c.want {
			t.Errorf("docAnchor(%q) = %q, want %q", c.heading, got, c.want)
		}
	}
	a := docAnchors("# Usage\n## Usage\n## Usage\n```\n# Usage\n```\n")
	for _, w := range []string{"usage", "usage-1", "usage-2"} {
		if !a[w] {
			t.Errorf("missing anchor %q in %v", w, a)
		}
	}
	if a["usage-3"] {
		t.Error("heading inside a code fence counted")
	}
}

func TestDocPagesAreIndexed(t *testing.T) {
	linked := func(file string) map[string]bool {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		set := map[string]bool{}
		for _, l := range docExtractLinks(string(data)) {
			path, _, _ := strings.Cut(l.target, "#")
			if path != "" && !docSchemeRe.MatchString(path) {
				set[filepath.Clean(filepath.Join(filepath.Dir(file), path))] = true
			}
		}
		return set
	}
	index, root := linked(filepath.Join("docs", "README.md")), linked("README.md")
	for _, page := range docManualFiles(t)[2:] {
		if page == filepath.Join("docs", "README.md") {
			continue
		}
		if !index[page] {
			t.Errorf("%s is not linked from docs/README.md", page)
		}
		if !root[page] {
			t.Errorf("%s is not linked from README.md", page)
		}
	}
}

func docFlattenKeys(prefix string, v any, out *[]string) {
	m, ok := v.(map[string]any)
	if !ok {
		*out = append(*out, prefix)
		return
	}
	for k, child := range m {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		docFlattenKeys(key, child, out)
	}
}

func TestDocConfigKeys(t *testing.T) {
	raw, err := yaml.Marshal(config.NewDefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	var tree map[string]any
	if err := yaml.Unmarshal(raw, &tree); err != nil {
		t.Fatal(err)
	}
	var keys []string
	docFlattenKeys("", tree, &keys)
	sort.Strings(keys)
	data, err := os.ReadFile(filepath.Join("docs", "configuration.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	for _, k := range keys {
		if !strings.Contains(doc, "`"+k+"`") {
			t.Errorf("docs/configuration.md: key `%s` is not documented", k)
		}
		env := "MASTERSERVER_" + strings.ToUpper(strings.ReplaceAll(k, ".", "_"))
		if !strings.Contains(doc, "`"+env+"`") {
			t.Errorf("docs/configuration.md: environment variable `%s` is not documented", env)
		}
	}
}
