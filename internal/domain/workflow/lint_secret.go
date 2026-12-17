package workflow

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type secretPattern struct {
	kind string
	re   *regexp.Regexp
}

// Obvious credential shapes. Best effort: a warning, never an error.
var secretPatterns = []secretPattern{
	{"private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"access key id", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"GitHub token", regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{30,}\b|\bgithub_pat_[A-Za-z0-9_]{30,}\b`)},
	{"Slack token", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`)},
	{"API key", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`)},
}

var secretAssign = regexp.MustCompile(`(?i)\b(?:password|passwd|secret|token|api[_-]?key)\b\s*[:=]\s*["']?([^\s"'<>$\x60]{8,})`)

var placeholderWords = []string{"example", "your", "xxxx", "placeholder", "changeme", "redacted", "..."}

// looksLikeSecretValue says whether v is a literal credential-like value, not
// a word, a file name or a placeholder.
func looksLikeSecretValue(v string) bool {
	lv := strings.ToLower(v)
	for _, w := range placeholderWords {
		if strings.Contains(lv, w) {
			return false
		}
	}
	var letter, digit bool
	for _, r := range v {
		letter = letter || unicode.IsLetter(r)
		digit = digit || unicode.IsDigit(r)
	}
	return letter && digit
}

// lintTextSecrets scans text line by line. The message names the file and
// line but never the matched text.
func lintTextSecrets(file, stage, text string) []Finding {
	var out []Finding
	for i, line := range strings.Split(text, "\n") {
		kind := ""
		for _, p := range secretPatterns {
			if p.re.MatchString(line) {
				kind = p.kind
				break
			}
		}
		if kind == "" {
			for _, m := range secretAssign.FindAllStringSubmatch(line, -1) {
				if looksLikeSecretValue(m[1]) {
					kind = "assigned secret value"
					break
				}
			}
		}
		if kind != "" {
			out = append(out, warnFinding("secret-like", stage, "%s line %d looks like a credential (%s); remove it and refer to a secret store instead", file, i+1, kind))
		}
	}
	return out
}

func lintStageSecrets(s Stage) []Finding {
	dir := "stages/" + s.ID + "/"
	out := lintTextSecrets(dir+"instructions.md", s.ID, s.Instructions)
	out = append(out, lintTextSecrets(dir+"template.md", s.ID, s.Template)...)
	out = append(out, lintTextSecrets(dir+"stage.yaml", s.ID, s.Description)...)
	return out
}

// lintOverrideSecrets scans the files an extending workflow brings itself.
func lintOverrideSecrets(l Loaded) []Finding {
	var out []Finding
	out = append(out, lintTextSecrets("workflow.yaml", "", l.Def.Description)...)
	o := l.Def.Overrides
	if o == nil {
		return out
	}
	ids := make([]string, 0, len(o.Stages))
	for id := range o.Stages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if ins := o.Stages[id].Instructions; ins != nil {
			out = append(out, lintTextSecrets(ins.File, id, ins.Text)...)
		}
	}
	for _, a := range o.AddStages {
		out = append(out, lintStageSecrets(a.Stage)...)
	}
	return out
}
