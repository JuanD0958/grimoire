package plugin

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Scores (plugin-intelligence.md § Matching).
const (
	scoreName    = 10 // a signal tag is a part of the plugin's name (rest generic)
	scorePartial = 5  // the name also has specific parts (e.g. ui5-typescript-conversion)
	scoreWord    = 4  // a signal word appears in the description
	maxWordScore = 8  // per signal
	overlap      = 6  // penalty: an installed plugin already covers the signal
	threshold    = 8
)

// Rec is one explained recommendation.
type Rec struct {
	Plugin  Plugin   `yaml:"plugin" json:"plugin"`
	Score   int      `yaml:"score" json:"score"`
	Reasons []string `yaml:"reasons" json:"reasons"`
}

var wordSplit = regexp.MustCompile(`[^a-z0-9#+.]+`)

func nameParts(name string) map[string]bool {
	out := map[string]bool{}
	for _, p := range strings.Split(strings.ToLower(name), "-") {
		out[p] = true
	}
	return out
}

func descHas(desc, word string) bool {
	d := " " + strings.Join(wordSplit.Split(strings.ToLower(desc), -1), " ") + " "
	w := " " + strings.Join(wordSplit.Split(strings.ToLower(word), -1), " ") + " "
	return strings.Contains(d, w)
}

// generic name parts don't make a plugin more specific than its tag.
var generic = map[string]bool{"lsp": true, "mcp": true, "cli": true, "plugin": true, "plugins": true, "skills": true,
	"skill": true, "tools": true, "server": true, "official": true, "sdk": true, "integration": true, "dev": true, "code": true}

// covers reports how a plugin relates to a signal: name match (full when the
// rest of the name is generic) and/or description words.
func covers(pl Plugin, s Signal) (name, full bool, words []string) {
	parts := nameParts(pl.Name)
	matched := map[string]bool{}
	for _, t := range s.Tags {
		if parts[t] {
			name, matched[t] = true, true
		}
	}
	if name {
		full = true
		for part := range parts {
			if !matched[part] && !generic[part] {
				full = false
			}
		}
	}
	for _, w := range s.Words {
		if descHas(pl.Description, w) {
			words = append(words, w)
		}
	}
	return name, full, words
}

// Match scores the not-installed plugins against the profile and returns
// those above the threshold, best first, each with its reasons. Installed
// plugins lower the score of others covering the same signal.
func Match(p Profile, plugins []Plugin) []Rec {
	coveredBy := map[string]string{} // signal → installed plugin
	for _, pl := range plugins {
		if !pl.Installed {
			continue
		}
		for _, s := range p.Signals {
			if n, _, w := covers(pl, s); n || len(w) > 0 {
				coveredBy[s.Name] = pl.Name
			}
		}
	}
	var recs []Rec
	for _, pl := range plugins {
		if pl.Installed {
			continue
		}
		r := Rec{Plugin: pl}
		for _, s := range p.Signals {
			name, full, words := covers(pl, s)
			gain := 0
			var why string
			switch {
			case name && !full:
				gain = scorePartial + min(len(words), 1)*2 // needs another signal to qualify
				why = fmt.Sprintf("Repo uses %s (%s); the plugin's name mentions it", s.Name, s.Evidence)
			case name:
				gain = scoreName
				why = fmt.Sprintf("Repo uses %s (%s); the plugin is built for it", s.Name, s.Evidence)
				if s.Kind == KindIntegration {
					why = fmt.Sprintf("%s: %s; the plugin connects to it", s.Name, s.Evidence)
				}
			case len(words) > 0:
				gain = min(scoreWord*len(words), maxWordScore)
				why = fmt.Sprintf("Repo uses %s (%s); the description mentions %s", s.Name, s.Evidence, strings.Join(words, ", "))
			}
			if gain == 0 {
				continue
			}
			if other, ok := coveredBy[s.Name]; ok {
				gain -= overlap
				why += fmt.Sprintf(" (you already have %s for %s)", other, s.Name)
			}
			r.Score += gain
			r.Reasons = append(r.Reasons, why)
		}
		if r.Score >= threshold {
			recs = append(recs, r)
		}
	}
	sort.SliceStable(recs, func(i, j int) bool {
		if recs[i].Score != recs[j].Score {
			return recs[i].Score > recs[j].Score
		}
		if recs[i].Plugin.InstallCount != recs[j].Plugin.InstallCount {
			return recs[i].Plugin.InstallCount > recs[j].Plugin.InstallCount
		}
		return recs[i].Plugin.Name < recs[j].Plugin.Name
	})
	return recs
}

// Analysis is one environment's analysis result (recommendations.yaml).
type Analysis struct {
	EnvID     string    `yaml:"env_id" json:"env_id"`
	At        time.Time `yaml:"at" json:"at"`
	Profile   Profile   `yaml:"profile" json:"profile"`
	Recs      []Rec     `yaml:"recommendations" json:"recommendations"`
	Installed []Plugin  `yaml:"installed" json:"installed"`
}
