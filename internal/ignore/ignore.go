package ignore

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// DefaultPatterns are always applied unless disabled.
var DefaultPatterns = []string{
	".git/",
	".svn/",
	".hg/",
	"node_modules/",
	"bower_components/",
	"vendor/",
	".idea/",
	"__pycache__/",
	".pytest_cache/",
	".mypy_cache/",
	".ruff_cache/",
	".cache/",
	".venv/",
	".next/",
	".nuxt/",
	".turbo/",
	"coverage/",
	"dist/",
	"build/",
	"logs/",
	"log/",
	".DS_Store",
	"Thumbs.db",
	"*.log",
	"*.tmp",
	"*~",
	"*.swp",
	"*.swo",
	".#*",
	"\\#*#",
}

type rule struct {
	re      *regexp.Regexp
	negate  bool
	dirOnly bool
}

type layer struct {
	base  string
	rules []rule
}

// Matcher implements a practical subset of .gitignore semantics with nested
// ignore files. It is used by the walker and by the git status filter.
type Matcher struct {
	root     string
	layers   []layer
	cliRules []rule
}

func New(root string) *Matcher {
	return &Matcher{root: root}
}

// AddDefaults adds the built-in ignore patterns at the root.
func (m *Matcher) AddDefaults() {
	m.Push("", DefaultPatterns)
}

// AddCLI adds command line patterns at the root. They are evaluated after
// nested ignore files so that they act as the final word.
func (m *Matcher) AddCLI(patterns []string) {
	for _, p := range patterns {
		if r, ok := parseRule(p); ok {
			m.cliRules = append(m.cliRules, r)
		}
	}
}

// Push adds a set of patterns rooted at relDir.
func (m *Matcher) Push(relDir string, patterns []string) {
	l := layer{base: cleanRel(relDir)}
	for _, p := range patterns {
		if r, ok := parseRule(p); ok {
			l.rules = append(l.rules, r)
		}
	}
	m.layers = append(m.layers, l)
}

// Pop removes the last layer.
func (m *Matcher) Pop() {
	if len(m.layers) > 0 {
		m.layers = m.layers[:len(m.layers)-1]
	}
}

// LoadDir reads .gitignore and .nowdiffignore from absDir, pushes a layer for
// relDir, and returns a function that pops it.
func (m *Matcher) LoadDir(absDir, relDir string) func() {
	var patterns []string
	for _, name := range []string{".gitignore", ".nowdiffignore"} {
		patterns = append(patterns, readPatterns(filepath.Join(absDir, name))...)
	}
	m.Push(relDir, patterns)
	return m.Pop
}

// Match reports whether rel (slash-separated, relative to the root) is
// ignored. isDir must be true for directories.
func (m *Matcher) Match(rel string, isDir bool) bool {
	rel = cleanRel(rel)
	if rel == "." || rel == "" {
		return false
	}
	ignored := false
	for _, l := range m.layers {
		sub, ok := layerSubpath(l.base, rel)
		if !ok {
			continue
		}
		for _, r := range l.rules {
			if matchRule(r, sub, isDir) {
				ignored = !r.negate
			}
		}
	}
	for _, r := range m.cliRules {
		if matchRule(r, rel, isDir) {
			ignored = !r.negate
		}
	}
	return ignored
}

// matchRule checks the path itself and its ancestors against the compiled
// pattern. This makes a directory rule apply to everything below it, while
// still allowing a file named exactly like a directory-only pattern.
func matchRule(r rule, sub string, isDir bool) bool {
	if r.re.MatchString(sub) && (!r.dirOnly || isDir) {
		return true
	}
	for i := strings.LastIndexByte(sub, '/'); i >= 0; i = strings.LastIndexByte(sub[:i], '/') {
		if r.re.MatchString(sub[:i]) {
			return true
		}
	}
	return false
}

func layerSubpath(base, rel string) (string, bool) {
	if base == "" {
		return rel, true
	}
	if rel == base {
		return "", false
	}
	if strings.HasPrefix(rel, base+"/") {
		return rel[len(base)+1:], true
	}
	return "", false
}

func cleanRel(p string) string {
	p = filepath.ToSlash(p)
	p = strings.TrimPrefix(p, "./")
	p = strings.Trim(p, "/")
	if p == "" {
		return ""
	}
	return path.Clean(p)
}

func readPatterns(name string) []string {
	f, err := os.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	// Ignore files can contain long generated patterns.
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if strings.HasPrefix(line, "\\#") {
			line = line[1:]
		} else if strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}

func parseRule(line string) (rule, bool) {
	line = strings.TrimSuffix(line, "\r")
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return rule{}, false
	}
	var r rule
	if strings.HasPrefix(line, "!") {
		r.negate = true
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		r.dirOnly = true
		line = strings.TrimSuffix(line, "/")
	}
	anchored := strings.HasPrefix(line, "/")
	line = strings.TrimPrefix(line, "/")
	if line == "" {
		return rule{}, false
	}
	hasSlash := strings.Contains(line, "/")
	body := globToRegexp(line)
	var expr string
	if anchored || hasSlash {
		expr = "^" + body + "$"
	} else {
		// A pattern without a slash matches at any level.
		expr = "(?:^|/)" + body + "$"
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return rule{}, false
	}
	r.re = re
	return r, true
}

func globToRegexp(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch c {
		case '*':
			if i+1 < len(p) && p[i+1] == '*' {
				// Collapse consecutive stars.
				for i+1 < len(p) && p[i+1] == '*' {
					i++
				}
				if i+1 < len(p) && p[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '[':
			// Copy a character class as-is, translating a leading ! to ^.
			j := i + 1
			if j < len(p) && (p[j] == '!' || p[j] == '^') {
				j++
			}
			if j < len(p) && p[j] == ']' {
				j++
			}
			for j < len(p) && p[j] != ']' {
				j++
			}
			if j < len(p) {
				class := p[i : j+1]
				class = strings.Replace(class, "[!", "[^", 1)
				b.WriteString(class)
				i = j
			} else {
				b.WriteString(`\[`)
			}
		case '\\':
			if i+1 < len(p) {
				i++
				b.WriteString(regexp.QuoteMeta(string(p[i])))
			}
		default:
			if strings.ContainsRune(`.+()|{}^$`, rune(c)) {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		}
	}
	return b.String()
}
