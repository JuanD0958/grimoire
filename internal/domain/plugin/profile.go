package plugin

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Signal kinds.
const (
	KindLanguage    = "language"
	KindFramework   = "framework"
	KindInfra       = "infra"
	KindCI          = "ci"
	KindTool        = "tool"
	KindIntegration = "integration"
)

// Signal is one thing detected about a project, with its evidence.
type Signal struct {
	Kind     string   `yaml:"kind" json:"kind"`
	Name     string   `yaml:"name" json:"name"`
	Evidence string   `yaml:"evidence" json:"evidence"`
	Tags     []string `yaml:"tags" json:"tags"`   // matched against plugin name parts
	Words    []string `yaml:"words" json:"words"` // matched against description words
}

// Profile is the detected project profile.
type Profile struct {
	ScannedAt time.Time `yaml:"scanned_at" json:"scanned_at"`
	Files     int       `yaml:"files" json:"files"`
	Signals   []Signal  `yaml:"signals" json:"signals"`
}

// Has reports whether a signal with name was detected.
func (p Profile) Has(name string) bool {
	for _, s := range p.Signals {
		if s.Name == name {
			return true
		}
	}
	return false
}

// RepoFacts is what a scanner collected: repo-relative slash paths, the
// contents of known manifests (keyed by relative path; nested ones too, for
// monorepos), and the git remote URLs.
type RepoFacts struct {
	Paths   []string
	Files   map[string]string
	Remotes []string
}

// MaxManifestDepth is how deep a scanner looks for manifests (0 = root).
const MaxManifestDepth = 2

// Manifests are the files a scanner should read for Detect.
var Manifests = []string{"package.json", "go.mod", "pyproject.toml", "requirements.txt", "Cargo.toml", "pom.xml", "build.gradle", "build.gradle.kts", "Gemfile", "composer.json"}

type langRule struct {
	name    string
	markers []string // base names
	exts    []string
	tags    []string
	words   []string
}

var langRules = []langRule{
	{"Go", []string{"go.mod"}, []string{".go"}, []string{"go", "golang", "gopls"}, []string{"golang"}},
	{"TypeScript", []string{"tsconfig.json"}, []string{".ts", ".tsx"}, []string{"typescript", "ts"}, []string{"typescript"}},
	{"JavaScript", []string{"package.json"}, []string{".js", ".jsx", ".mjs"}, []string{"javascript", "js", "node"}, []string{"javascript", "node.js"}},
	{"Python", []string{"pyproject.toml", "requirements.txt", "setup.py"}, []string{".py"}, []string{"python", "pyright", "py"}, []string{"python"}},
	{"Rust", []string{"Cargo.toml"}, []string{".rs"}, []string{"rust", "rust-analyzer", "cargo"}, []string{"rust"}},
	{"Java", []string{"pom.xml", "build.gradle"}, []string{".java"}, []string{"java", "jdtls"}, []string{"java"}},
	{"Kotlin", []string{"build.gradle.kts"}, []string{".kt", ".kts"}, []string{"kotlin"}, []string{"kotlin"}},
	{"C#", nil, []string{".cs", ".csproj"}, []string{"csharp", "dotnet"}, []string{"c#", ".net"}},
	{"Ruby", []string{"Gemfile"}, []string{".rb"}, []string{"ruby", "rails"}, []string{"ruby"}},
	{"PHP", []string{"composer.json"}, []string{".php"}, []string{"php"}, []string{"php"}},
	{"Swift", []string{"Package.swift"}, []string{".swift"}, []string{"swift"}, []string{"swift"}},
	{"C/C++", []string{"CMakeLists.txt"}, []string{".c", ".cc", ".cpp", ".h", ".hpp"}, []string{"clangd", "cpp", "c"}, []string{"c++"}},
	{"Lua", nil, []string{".lua"}, []string{"lua"}, []string{"lua"}},
}

type depRule struct {
	name   string
	deps   []string // dependency names (exact) or prefixes ending in "/"
	tags   []string
	words  []string
	kind   string
	source string // manifest
}

var depRules = []depRule{
	{"React", []string{"react"}, []string{"react"}, []string{"react"}, KindFramework, "package.json"},
	{"Next.js", []string{"next"}, []string{"nextjs", "next"}, []string{"next.js"}, KindFramework, "package.json"},
	{"Vue", []string{"vue"}, []string{"vue"}, []string{"vue"}, KindFramework, "package.json"},
	{"Angular", []string{"@angular/"}, []string{"angular"}, []string{"angular"}, KindFramework, "package.json"},
	{"Svelte", []string{"svelte"}, []string{"svelte"}, []string{"svelte"}, KindFramework, "package.json"},
	{"Playwright", []string{"@playwright/test", "playwright"}, []string{"playwright"}, []string{"playwright", "browser automation"}, KindTool, "package.json"},
	{"Supabase", []string{"@supabase/supabase-js"}, []string{"supabase"}, []string{"supabase"}, KindTool, "package.json"},
	{"Stripe", []string{"stripe"}, []string{"stripe"}, []string{"stripe"}, KindTool, "package.json"},
	{"Django", []string{"django"}, []string{"django"}, []string{"django"}, KindFramework, "python"},
	{"FastAPI", []string{"fastapi"}, []string{"fastapi"}, []string{"fastapi"}, KindFramework, "python"},
	{"Flask", []string{"flask"}, []string{"flask"}, []string{"flask"}, KindFramework, "python"},
}

// Detect builds a profile from repo facts. Deterministic: same facts, same
// profile.
func Detect(f RepoFacts) Profile {
	p := Profile{Files: len(f.Paths)}
	bases := map[string][]string{}
	exts := map[string]int{}
	dirs := map[string]bool{}
	for _, rel := range f.Paths {
		b := path.Base(rel)
		bases[b] = append(bases[b], rel)
		exts[strings.ToLower(path.Ext(rel))]++
		for d := path.Dir(rel); d != "." && d != "/"; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	add := func(kind, name, evidence string, tags, words []string) {
		p.Signals = append(p.Signals, Signal{Kind: kind, Name: name, Evidence: evidence, Tags: tags, Words: words})
	}

	for _, r := range langRules {
		var ev []string
		for _, m := range r.markers {
			if len(bases[m]) > 0 {
				ev = append(ev, m)
			}
		}
		n := 0
		for _, e := range r.exts {
			n += exts[e]
		}
		if n > 0 {
			ev = append(ev, fmt.Sprintf("%d %s file(s)", n, strings.Join(r.exts, "/")))
		}
		// A marker alone is enough, except package.json (any JS tooling has one).
		if n == 0 && (len(ev) == 0 || r.name == "JavaScript") {
			continue
		}
		add(KindLanguage, r.name, strings.Join(ev, ", "), r.tags, r.words)
	}
	if p.Has("TypeScript") {
		p.Signals = dropSignal(p.Signals, "JavaScript") // TS repos match JS tooling via TS plugins
	}

	deps := dependencies(f.Files)
	for _, r := range depRules {
		for _, d := range r.deps {
			if found, ok := deps.match(r.source, d); ok {
				add(r.kind, r.name, r.source+" depends on "+found, r.tags, r.words)
				break
			}
		}
	}

	if tf := exts[".tf"]; tf > 0 {
		add(KindInfra, "Terraform", fmt.Sprintf("%d *.tf file(s)", tf), []string{"terraform", "hashicorp"}, []string{"terraform"})
	}
	if docker := len(bases["Dockerfile"]) + count(bases, "docker-compose.yml", "docker-compose.yaml", "compose.yaml"); docker > 0 {
		add(KindInfra, "Docker", "Dockerfile/compose", []string{"docker"}, []string{"docker"})
	}
	if len(bases["Chart.yaml"]) > 0 || dirs["k8s"] || dirs["kubernetes"] || dirs["helm"] {
		add(KindInfra, "Kubernetes", "k8s/helm manifests", []string{"kubernetes", "k8s", "helm"}, []string{"kubernetes"})
	}
	if len(bases["serverless.yml"]) > 0 {
		add(KindInfra, "Serverless", "serverless.yml", []string{"serverless", "aws"}, []string{"serverless"})
	}
	if dirs[".github/workflows"] {
		add(KindCI, "GitHub Actions", ".github/workflows", []string{"github", "actions"}, []string{"github actions"})
	}
	if len(bases[".gitlab-ci.yml"]) > 0 {
		add(KindCI, "GitLab CI", ".gitlab-ci.yml", []string{"gitlab"}, []string{"gitlab"})
	}
	for _, r := range f.Remotes {
		if strings.Contains(r, "github.com") {
			add(KindIntegration, "GitHub", "git remote on github.com", []string{"github"}, []string{"github"})
			break
		}
	}
	sort.SliceStable(p.Signals, func(i, j int) bool { return kindOrder(p.Signals[i].Kind) < kindOrder(p.Signals[j].Kind) })
	return p
}

// WithIntegrations adds signals for configured trackers (jira/linear).
func (p Profile) WithIntegrations(kinds []string) Profile {
	for _, k := range kinds {
		switch k {
		case "jira":
			if !p.Has("Jira") {
				p.Signals = append(p.Signals, Signal{Kind: KindIntegration, Name: "Jira", Evidence: "tickets come from Jira", Tags: []string{"jira", "atlassian"}, Words: []string{"jira"}})
			}
		case "linear":
			if !p.Has("Linear") {
				p.Signals = append(p.Signals, Signal{Kind: KindIntegration, Name: "Linear", Evidence: "tickets come from Linear", Tags: []string{"linear"}, Words: []string{"linear"}})
			}
		}
	}
	return p
}

func kindOrder(k string) int {
	for i, x := range []string{KindLanguage, KindFramework, KindInfra, KindCI, KindTool, KindIntegration} {
		if x == k {
			return i
		}
	}
	return 99
}

func dropSignal(ss []Signal, name string) []Signal {
	out := ss[:0]
	for _, s := range ss {
		if s.Name != name {
			out = append(out, s)
		}
	}
	return out
}

func count(bases map[string][]string, names ...string) int {
	n := 0
	for _, b := range names {
		n += len(bases[b])
	}
	return n
}

type depSet map[string]map[string]bool // source → dependency names

func (d depSet) match(source, dep string) (string, bool) {
	for name := range d[source] {
		if name == dep || strings.HasSuffix(dep, "/") && strings.HasPrefix(name, dep) {
			return name, true
		}
	}
	return "", false
}

var pyDep = regexp.MustCompile(`(?m)^\s*"?([A-Za-z0-9_.\-]+)`)

func dependencies(files map[string]string) depSet {
	d := depSet{"package.json": {}, "python": {}}
	for rel, s := range files {
		switch path.Base(rel) {
		case "package.json":
			var pkg struct {
				Dependencies    map[string]any `json:"dependencies"`
				DevDependencies map[string]any `json:"devDependencies"`
			}
			if json.Unmarshal([]byte(s), &pkg) == nil {
				for k := range pkg.Dependencies {
					d["package.json"][k] = true
				}
				for k := range pkg.DevDependencies {
					d["package.json"][k] = true
				}
			}
		case "requirements.txt", "pyproject.toml":
			for _, m := range pyDep.FindAllStringSubmatch(s, -1) {
				d["python"][strings.ToLower(m[1])] = true
			}
		}
	}
	return d
}
