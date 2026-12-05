package jira

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// node is an Atlassian Document Format node.
type node struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Marks   []mark         `json:"marks"`
	Content []node         `json:"content"`
}

type mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs"`
}

// ADFToMarkdown converts an ADF document to Markdown. Unknown nodes degrade
// to their text content; content is never dropped silently.
func ADFToMarkdown(raw []byte) string {
	var doc node
	if err := json.Unmarshal(raw, &doc); err != nil {
		// Some fields are plain strings (older APIs / text fields).
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
		return ""
	}
	var b strings.Builder
	blocks(&b, doc.Content, "")
	return strings.TrimSpace(collapse(b.String())) + "\n"
}

func collapse(s string) string {
	for strings.Contains(s, "\n\n\n") {
		s = strings.ReplaceAll(s, "\n\n\n", "\n\n")
	}
	return s
}

func attr(n node, k string) string {
	if v, ok := n.Attrs[k]; ok {
		switch t := v.(type) {
		case string:
			return t
		case float64:
			return fmt.Sprint(int64(t))
		}
	}
	return ""
}

// blocks renders block nodes; indent prefixes continuation lines (lists, quotes).
func blocks(b *strings.Builder, ns []node, indent string) {
	for _, n := range ns {
		block(b, n, indent)
	}
}

func block(b *strings.Builder, n node, indent string) {
	switch n.Type {
	case "paragraph":
		b.WriteString(indent + inline(n.Content) + "\n\n")
	case "heading":
		level := 1
		if l, err := fmt.Sscan(attr(n, "level"), &level); l == 0 || err != nil {
			level = 2
		}
		b.WriteString(indent + strings.Repeat("#", min(max(level, 1), 6)) + " " + inline(n.Content) + "\n\n")
	case "bulletList", "orderedList":
		for i, item := range n.Content {
			bullet := "- "
			if n.Type == "orderedList" {
				bullet = fmt.Sprintf("%d. ", i+1)
			}
			var ib strings.Builder
			blocks(&ib, item.Content, "")
			lines := strings.Split(strings.TrimRight(collapse(ib.String()), "\n"), "\n")
			for j, l := range lines {
				if j == 0 {
					b.WriteString(indent + bullet + l + "\n")
				} else if l != "" {
					b.WriteString(indent + strings.Repeat(" ", len(bullet)) + l + "\n")
				}
			}
		}
		b.WriteString("\n")
	case "taskList":
		for _, item := range n.Content {
			box := "[ ]"
			if attr(item, "state") == "DONE" {
				box = "[x]"
			}
			b.WriteString(indent + "- " + box + " " + inline(item.Content) + "\n")
		}
		b.WriteString("\n")
	case "codeBlock":
		b.WriteString(indent + "```" + attr(n, "language") + "\n")
		for _, l := range strings.Split(plain(n.Content), "\n") {
			b.WriteString(indent + l + "\n")
		}
		b.WriteString(indent + "```\n\n")
	case "blockquote":
		var qb strings.Builder
		blocks(&qb, n.Content, "")
		for _, l := range strings.Split(strings.TrimRight(collapse(qb.String()), "\n"), "\n") {
			b.WriteString(indent + "> " + l + "\n")
		}
		b.WriteString("\n")
	case "panel":
		var qb strings.Builder
		blocks(&qb, n.Content, "")
		label := strings.ToUpper(attr(n, "panelType"))
		if label == "" {
			label = "NOTE"
		}
		b.WriteString(indent + "> **" + label + ":**\n")
		for _, l := range strings.Split(strings.TrimRight(collapse(qb.String()), "\n"), "\n") {
			b.WriteString(indent + "> " + l + "\n")
		}
		b.WriteString("\n")
	case "rule":
		b.WriteString(indent + "---\n\n")
	case "table":
		table(b, n, indent)
	case "mediaSingle", "mediaGroup", "media":
		b.WriteString(indent + "_[attachment]_\n\n")
	case "expand", "nestedExpand":
		if t := attr(n, "title"); t != "" {
			b.WriteString(indent + "**" + t + "**\n\n")
		}
		blocks(b, n.Content, indent)
	default:
		if len(n.Content) > 0 {
			if isInline(n.Content[0]) {
				b.WriteString(indent + inline(n.Content) + "\n\n")
			} else {
				blocks(b, n.Content, indent)
			}
		} else if t := inline([]node{n}); t != "" {
			b.WriteString(indent + t + "\n\n")
		}
	}
}

func isInline(n node) bool {
	switch n.Type {
	case "text", "hardBreak", "mention", "emoji", "inlineCard", "status", "date", "inlineExtension":
		return true
	}
	return false
}

func table(b *strings.Builder, n node, indent string) {
	for r, row := range n.Content {
		cells := make([]string, 0, len(row.Content))
		for _, cell := range row.Content {
			var cb strings.Builder
			blocks(&cb, cell.Content, "")
			txt := strings.ReplaceAll(strings.TrimSpace(collapse(cb.String())), "\n", " ")
			cells = append(cells, strings.ReplaceAll(txt, "|", `\|`))
		}
		b.WriteString(indent + "| " + strings.Join(cells, " | ") + " |\n")
		if r == 0 {
			b.WriteString(indent + "|" + strings.Repeat(" --- |", len(cells)) + "\n")
		}
	}
	b.WriteString("\n")
}

func plain(ns []node) string {
	var b strings.Builder
	for _, n := range ns {
		if n.Type == "hardBreak" {
			b.WriteString("\n")
		}
		b.WriteString(n.Text)
		b.WriteString(plain(n.Content))
	}
	return b.String()
}

func inline(ns []node) string {
	var b strings.Builder
	for _, n := range ns {
		switch n.Type {
		case "text":
			b.WriteString(marked(n.Text, n.Marks))
		case "hardBreak":
			b.WriteString("  \n")
		case "mention":
			t := attr(n, "text")
			if t == "" {
				t = "@user"
			}
			b.WriteString(t)
		case "emoji":
			if t := attr(n, "text"); t != "" {
				b.WriteString(t)
			} else {
				b.WriteString(attr(n, "shortName"))
			}
		case "inlineCard":
			u := attr(n, "url")
			b.WriteString("<" + u + ">")
		case "status":
			b.WriteString("`" + attr(n, "text") + "`")
		case "date":
			if ms, err := parseMillis(attr(n, "timestamp")); err == nil {
				b.WriteString(time.UnixMilli(ms).UTC().Format("2006-01-02"))
			}
		default:
			b.WriteString(n.Text)
			b.WriteString(inline(n.Content))
		}
	}
	return b.String()
}

func parseMillis(s string) (int64, error) {
	var ms int64
	_, err := fmt.Sscan(s, &ms)
	return ms, err
}

func marked(text string, marks []mark) string {
	if text == "" {
		return ""
	}
	var link string
	for _, m := range marks {
		switch m.Type {
		case "code":
			text = "`" + text + "`"
		case "strong":
			text = "**" + text + "**"
		case "em":
			text = "_" + text + "_"
		case "strike":
			text = "~~" + text + "~~"
		case "link":
			if h, ok := m.Attrs["href"].(string); ok {
				link = h
			}
		}
	}
	if link != "" {
		return "[" + text + "](" + link + ")"
	}
	return text
}
