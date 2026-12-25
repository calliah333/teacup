package main

import (
	"slices"
	"strings"
)

// language is a format a paste can be highlighted as. The menus in the web
// UI and the viewer are both built from languages.
type language struct {
	Name  string // a highlight.js name or alias
	Label string
	// Exts are the file extensions that mean this language. The first names
	// pastes that were given a language but no filename.
	Exts []string
}

// ExtList is Exts for a data attribute.
func (l language) ExtList() string { return strings.Join(l.Exts, " ") }

const (
	plainText = "plaintext"
	markdown  = "markdown"
)

// languages holds what highlight.js's common build supports.
var languages = []language{
	{plainText, "Plain text", []string{"txt", "text", "log"}},
	{"bash", "Bash / Shell", []string{"sh", "bash", "zsh"}},
	{"c", "C", []string{"c", "h"}},
	{"cpp", "C++", []string{"cpp", "cc", "cxx", "c++", "hpp", "hh", "hxx", "h++"}},
	{"csharp", "C#", []string{"cs"}},
	{"css", "CSS", []string{"css"}},
	{"diff", "Diff", []string{"diff", "patch"}},
	{"go", "Go", []string{"go"}},
	{"graphql", "GraphQL", []string{"graphql", "gql"}},
	{"html", "HTML", []string{"html", "htm", "xhtml"}},
	{"ini", "INI", []string{"ini"}},
	{"java", "Java", []string{"java", "jsp"}},
	{"javascript", "JavaScript", []string{"js", "jsx", "mjs", "cjs"}},
	{"json", "JSON", []string{"json", "jsonc"}},
	{"kotlin", "Kotlin", []string{"kt", "kts"}},
	{"less", "Less", []string{"less"}},
	{"lua", "Lua", []string{"lua"}},
	{"makefile", "Makefile", []string{"mk", "mak"}},
	{markdown, "Markdown", []string{"md", "markdown", "mkd", "mkdown"}},
	{"objectivec", "Objective-C", []string{"m", "mm"}},
	{"perl", "Perl", []string{"pl", "pm"}},
	{"php", "PHP", []string{"php"}},
	{"python", "Python", []string{"py", "py3", "gyp"}},
	{"r", "R", []string{"r"}},
	{"ruby", "Ruby", []string{"rb", "gemspec", "podspec"}},
	{"rust", "Rust", []string{"rs"}},
	{"scss", "SCSS", []string{"scss"}},
	{"shell", "Shell session", []string{"console"}},
	{"sql", "SQL", []string{"sql"}},
	{"swift", "Swift", []string{"swift"}},
	{"toml", "TOML", []string{"toml"}},
	{"typescript", "TypeScript", []string{"ts", "tsx", "mts", "cts"}},
	{"vbnet", "Visual Basic", []string{"vb"}},
	{"xml", "XML", []string{"xml", "svg", "xsd", "xsl", "rss", "atom", "plist"}},
	{"yaml", "YAML", []string{"yaml", "yml"}},
}

// parseLanguage resolves a requested language: a name, label or extension
// from languages. Empty and "auto" give "", which leaves the choice to the
// viewer.
func parseLanguage(s string) (name string, ok bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "auto" {
		return "", true
	}
	// Names go first: "r" and "markdown" are extensions too.
	for _, l := range languages {
		if s == l.Name || s == strings.ToLower(l.Label) {
			return l.Name, true
		}
	}
	return languageForExt(s)
}

func languageForExt(ext string) (name string, ok bool) {
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	for _, l := range languages {
		if slices.Contains(l.Exts, ext) {
			return l.Name, true
		}
	}
	return "", false
}
