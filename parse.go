package main

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"golang.org/x/net/html"
)

type Table struct {
	Headers []string   `json:"headers,omitempty"`
	Rows    [][]string `json:"rows"`
}

// Usage holds everything visible on the page: tables, and the text outside them.
type Usage struct {
	Title  string   `json:"title"`
	Text   []string `json:"text"`
	Tables []Table  `json:"tables"`
}

func ParseUsage(page []byte) (*Usage, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil, err
	}
	u := &Usage{Text: []string{}, Tables: []Table{}}
	var line strings.Builder
	flush := func() {
		if s := clean(line.String()); s != "" {
			u.Text = append(u.Text, s)
		}
		line.Reset()
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			line.WriteString(n.Data)
			return
		}
		block := false
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "template":
				return
			case "title":
				if u.Title == "" {
					u.Title = clean(text(n))
				}
				return
			case "table":
				flush()
				if t := parseTable(n); len(t.Headers)+len(t.Rows) > 0 {
					u.Tables = append(u.Tables, t)
				}
				return
			case "input":
				addInput(&line, n)
				return
			}
			block = !inline[n.Data]
		}
		if block {
			flush()
		}
		for c := range n.ChildNodes() {
			walk(c)
		}
		if block {
			flush()
		}
	}
	walk(doc)
	flush()
	return u, nil
}

var inline = map[string]bool{
	"a": true, "b": true, "em": true, "i": true, "label": true,
	"small": true, "span": true, "strong": true, "u": true, "font": true,
}

// addInput keeps values shown in text boxes, but never hidden or password fields.
func addInput(w *strings.Builder, n *html.Node) {
	switch attr(n, "type") {
	case "", "text", "number":
		if v := attr(n, "value"); v != "" {
			w.WriteString(" " + v + " ")
		}
	}
}

// parseTable treats the first row as headers when all its cells are <th>.
func parseTable(table *html.Node) Table {
	t := Table{Rows: [][]string{}}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "tr" {
			var cells []string
			allTH, filled := true, false
			for c := range n.ChildNodes() {
				if c.Type != html.ElementNode || (c.Data != "td" && c.Data != "th") {
					continue
				}
				s := clean(text(c))
				cells = append(cells, s)
				allTH = allTH && c.Data == "th"
				filled = filled || s != ""
			}
			switch {
			case !filled:
			case allTH && t.Headers == nil && len(t.Rows) == 0:
				t.Headers = cells
			default:
				t.Rows = append(t.Rows, cells)
			}
			return
		}
		for c := range n.ChildNodes() {
			walk(c)
		}
	}
	walk(table)
	return t
}

func (u *Usage) Print(w io.Writer) {
	for _, s := range u.Text {
		fmt.Fprintln(w, s)
	}
	for _, t := range u.Tables {
		fmt.Fprintln(w)
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		if t.Headers != nil {
			fmt.Fprintln(tw, strings.Join(t.Headers, "\t"))
		}
		for _, r := range t.Rows {
			fmt.Fprintln(tw, strings.Join(r, "\t"))
		}
		tw.Flush()
	}
}

// outline lists a page's title, links, forms and script URLs for troubleshooting.
// It leaves out field values, query strings and body text, which may be personal.
func outline(page []byte) string {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return ""
	}
	path := func(s string) string {
		if i := strings.IndexAny(s, "?#"); i >= 0 {
			return s[:i] + "..."
		}
		return s
	}
	var b strings.Builder
	fmt.Fprintf(&b, "page after login (%d bytes):", len(page))
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "title":
			fmt.Fprintf(&b, "\n  title %q", clean(text(n)))
		case "a":
			fmt.Fprintf(&b, "\n  link %s", path(attr(n, "href")))
		case "form":
			fmt.Fprintf(&b, "\n  form %s %s", strings.ToUpper(attr(n, "method")), path(attr(n, "action")))
		case "input", "select", "button":
			fmt.Fprintf(&b, "\n    %s type=%s name=%s", n.Data, attr(n, "type"), attr(n, "name"))
		case "script", "iframe":
			if src := attr(n, "src"); src != "" {
				fmt.Fprintf(&b, "\n  %s %s", n.Data, path(src))
			}
		case "meta":
			if strings.EqualFold(attr(n, "http-equiv"), "refresh") {
				fmt.Fprintf(&b, "\n  refresh %s", path(attr(n, "content")))
			}
		}
	}
	return b.String()
}

func isLoginPage(page []byte) bool {
	return bytes.Contains(page, []byte(`name="login-username"`))
}

// loginMessage returns the portal's error text, which sits between two
// <!--messages--> comments on the login page.
func loginMessage(page []byte) string {
	parts := bytes.Split(page, []byte("<!--messages-->"))
	if len(parts) < 3 {
		return ""
	}
	doc, err := html.Parse(bytes.NewReader(parts[1]))
	if err != nil {
		return ""
	}
	return clean(text(doc))
}

func text(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style":
				return
			case "input":
				addInput(&b, n)
			case "br", "p", "div", "li":
				b.WriteByte(' ')
			}
		}
		for c := range n.ChildNodes() {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
