package workflow

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Install rules (ADR-0016): pure helpers for versioning, hashing and
// retention. The file I/O lives in adapters/fsstore, the orchestration in
// app/workflows.

// Install limits.
const (
	// KeepPrevious is how many replaced versions the history keeps besides
	// the installed one.
	KeepPrevious = 5
	// MaxNoteRunes bounds a change note.
	MaxNoteRunes = 200
	// DefaultNote is recorded when the caller gives no note.
	DefaultNote = "edited via workflow-creator"
	// InitialVersion is the version of a new workflow.
	InitialVersion = "1.0.0"
	// WorkflowFile is the workflow definition inside a folder.
	WorkflowFile = "workflow.yaml"
)

// File is one file of a workflow folder, path relative to the folder with
// forward slashes.
type File struct {
	Path string
	Data []byte
}

// Snapshot is the content of a workflow folder read once into memory,
// sorted by path. Install works from a snapshot, never from the live folder.
type Snapshot struct {
	Files []File
}

// NewSnapshot sorts files by path.
func NewSnapshot(files []File) Snapshot {
	out := append([]File(nil), files...)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return Snapshot{Files: out}
}

// File returns the bytes of path.
func (s Snapshot) File(path string) ([]byte, bool) {
	for _, f := range s.Files {
		if f.Path == path {
			return f.Data, true
		}
	}
	return nil, false
}

// With returns a copy of s where path holds data (added when missing).
func (s Snapshot) With(path string, data []byte) Snapshot {
	out := make([]File, 0, len(s.Files)+1)
	found := false
	for _, f := range s.Files {
		if f.Path == path {
			f.Data, found = data, true
		}
		out = append(out, f)
	}
	if !found {
		out = append(out, File{Path: path, Data: data})
	}
	return NewSnapshot(out)
}

// DraftIssue is one reason a draft is rejected.
type DraftIssue struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

func (d DraftIssue) String() string { return SafeText(d.Path) + ": " + SafeText(d.Reason) }

// SafeText escapes control characters (including ESC and newlines), format
// characters (zero-width and bidirectional controls such as U+202E, tag
// characters) and line or paragraph separators as \xNN, \uNNNN or
// \UNNNNNNNN, so text taken from an untrusted draft cannot move the cursor,
// redraw the screen, reorder what the developer reads or forge extra lines
// when it is printed. Invalid UTF-8 becomes \ufffd.
func SafeText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == utf8.RuneError:
			b.WriteString(`\ufffd`)
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r):
			switch {
			case r < 0x100:
				fmt.Fprintf(&b, `\x%02x`, r)
			case r < 0x10000:
				fmt.Fprintf(&b, `\u%04x`, r)
			default:
				fmt.Fprintf(&b, `\U%08x`, r)
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// HistoryEntry records one installed version. The first entry of an index is
// the installed version; the rest are previous versions kept in
// .history/<id>/<Version>/.
type HistoryEntry struct {
	Version string `yaml:"version"`
	Date    string `yaml:"date"` // UTC, RFC 3339
	Hash    string `yaml:"hash"`
	Note    string `yaml:"note"`
}

var versionLine = regexp.MustCompile(`(?m)^workflow_version:[^\r\n]*(\r?\n|$)`)

// StripVersion removes the top-level workflow_version line, so content can
// be hashed and compared without the number install stamps.
func StripVersion(b []byte) []byte { return versionLine.ReplaceAll(b, nil) }

// StampVersion sets the top-level workflow_version to v, replacing the
// existing line or adding one. Every other byte is kept.
func StampVersion(b []byte, v string) []byte {
	line := "workflow_version: " + v
	if loc := versionLine.FindIndex(b); loc != nil {
		old := b[loc[0]:loc[1]]
		nl := ""
		switch {
		case bytes.HasSuffix(old, []byte("\r\n")):
			nl = "\r\n"
		case bytes.HasSuffix(old, []byte("\n")):
			nl = "\n"
		}
		out := append([]byte(nil), b[:loc[0]]...)
		out = append(out, line+nl...)
		return append(out, b[loc[1]:]...)
	}
	out := append([]byte(nil), b...)
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return append(out, line+"\n"...)
}

// ContentHash is the sha256 over the snapshot's files (path and bytes, in
// path order) with workflow.yaml's workflow_version removed. It is the hash
// the developer approves and the history records.
func ContentHash(s Snapshot) string {
	h := sha256.New()
	for _, f := range NewSnapshot(s.Files).Files {
		data := f.Data
		if f.Path == WorkflowFile {
			data = StripVersion(data)
		}
		fmt.Fprintf(h, "%s\x00%d\x00", f.Path, len(data))
		h.Write(data)
		h.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// Semver is a plain major.minor.patch version.
type Semver struct{ Major, Minor, Patch int }

var semverPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

// ParseSemver parses strictly x.y.z (no prefix, no suffix, no leading zeros).
func ParseSemver(s string) (Semver, bool) {
	m := semverPattern.FindStringSubmatch(s)
	if m == nil {
		return Semver{}, false
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	return Semver{n(1), n(2), n(3)}, true
}

func (v Semver) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

func (v Semver) less(o Semver) bool {
	if v.Major != o.Major {
		return v.Major < o.Major
	}
	if v.Minor != o.Minor {
		return v.Minor < o.Minor
	}
	return v.Patch < o.Patch
}

// NextVersion picks the version of an install. A new workflow gets
// InitialVersion. Otherwise it is the first unused patch above the highest
// valid semver among installed and history (or InitialVersion when none is
// valid and that name is unused). Used lists every version name already
// taken (installed and history), valid or not.
func NextVersion(isNew bool, installed string, history []string) string {
	if isNew {
		return InitialVersion
	}
	used := map[string]bool{installed: true}
	var best Semver
	have := false
	for _, v := range append([]string{installed}, history...) {
		used[v] = true
		if sv, ok := ParseSemver(v); ok && (!have || best.less(sv)) {
			best, have = sv, true
		}
	}
	next := Semver{1, 0, 0}
	if have {
		next = Semver{best.Major, best.Minor, best.Patch + 1}
	}
	for used[next.String()] {
		next.Patch++
	}
	return next.String()
}

// CheckNote validates a change note and returns the note to record: the
// default when empty. A note is one line of at most MaxNoteRunes characters
// with no control characters.
func CheckNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return DefaultNote, nil
	}
	if utf8.RuneCountInString(note) > MaxNoteRunes {
		return "", fmt.Errorf("change note is longer than %d characters", MaxNoteRunes)
	}
	for _, r := range note {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("change note must be one line without control characters")
		}
	}
	return note, nil
}

// RestoreNote is the note of a restore.
func RestoreNote(version string) string { return "restored from " + version }

var safeDirName = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,63}$`)

// HistoryDirName is the folder name a version gets under .history/<id>/. A
// version that is not a plain semver (and so possibly not a safe single path
// element) is stored as legacy-<8 hex of its content hash>.
func HistoryDirName(version, contentHash string) string {
	if _, ok := ParseSemver(version); ok && safeDirName.MatchString(version) {
		return version
	}
	h := strings.TrimPrefix(contentHash, "sha256:")
	if len(h) > 8 {
		h = h[:8]
	}
	return "legacy-" + h
}

// PlanRetention splits an index (newest first; entry 0 is the installed
// version) into what is kept (the installed version plus KeepPrevious
// previous ones) and what is dropped (the oldest).
func PlanRetention(entries []HistoryEntry) (kept, dropped []HistoryEntry) {
	limit := 1 + KeepPrevious
	if len(entries) <= limit {
		return entries, nil
	}
	return entries[:limit], entries[limit:]
}

// ValidID reports whether id is a well-formed workflow id (lowercase
// kebab-case, not starting with "_"), so it is safe as one path element.
func ValidID(id string) bool { return idPattern.MatchString(id) }

var legacyDir = regexp.MustCompile(`^legacy-[0-9a-f]{1,8}$`)

// ValidHistoryDir reports whether name is a folder name HistoryDirName can
// produce: a plain semver or legacy-<hex>.
func ValidHistoryDir(name string) bool {
	if _, ok := ParseSemver(name); ok {
		return true
	}
	return legacyDir.MatchString(name)
}
