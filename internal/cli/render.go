package cli

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/obra/edition/internal/model"
	xhtml "golang.org/x/net/html"
)

// renderHuman produces crisp aligned plain-text output for TTY terminals.
func renderHuman(value any) (string, error) {
	var buffer strings.Builder
	switch v := value.(type) {
	case []any:
		renderMapList(&buffer, v)
	case map[string]any:
		if items, ok := v["items"].([]any); ok {
			renderMapList(&buffer, items)
			return buffer.String(), nil
		}
		if edition, ok := v["edition"].(map[string]any); ok {
			renderKeyValues(&buffer, edition)
			return buffer.String(), nil
		}
		renderKeyValues(&buffer, v)
	default:
		fmt.Fprintf(&buffer, "%v\n", v)
	}
	return buffer.String(), nil
}

func renderMapList(w *strings.Builder, items []any) {
	if len(items) == 0 {
		w.WriteString("(no results)\n")
		return
	}
	// Search hits nest their article under "article".
	allSearch := true
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			allSearch = false
			break
		}
		if _, ok := m["match_type"]; !ok {
			allSearch = false
			break
		}
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	if allSearch {
		fmt.Fprintln(tw, "SCORE\tMATCH\tID\tTITLE\tFEED")
		for _, item := range items {
			m := item.(map[string]any)
			article, _ := m["article"].(map[string]any)
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
				formatScore(m["score"]), stringField(m, "match_type"),
				valueString(article["id"]), stringField(article, "title"), stringField(article, "feed_title"))
		}
		_ = tw.Flush()
		return
	}

	allStream := true
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			allStream = false
			break
		}
		if _, ok := m["headline"]; !ok {
			allStream = false
			break
		}
	}
	if allStream {
		fmt.Fprintln(tw, "ID\tKIND\tSTATE\tHEADLINE\tFEED")
		for _, item := range items {
			m := item.(map[string]any)
			state := "unread"
			if b, _ := m["is_read"].(bool); b {
				state = "read"
			}
			if b, _ := m["is_saved"].(bool); b {
				state += ",saved"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
				valueString(m["id"]), stringField(m, "kind"), state,
				stringField(m, "headline"), stringField(m, "feed_title"))
		}
		_ = tw.Flush()
		return
	}

	// Generic list: pick a stable set of useful columns.
	preferred := []string{"id", "kind", "name", "title", "headline", "url", "feed_title", "published_at", "is_read", "is_saved", "unread_count", "paused"}
	columns := make([]string, 0, len(preferred))
	for _, key := range preferred {
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				if _, exists := m[key]; exists {
					columns = append(columns, key)
					break
				}
			}
		}
	}
	if len(columns) == 0 {
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				keys := sortedMapKeys(m)
				if len(keys) > 0 {
					columns = append(columns, keys[0])
				}
				break
			}
		}
	}
	if len(columns) == 0 {
		fmt.Fprintf(w, "%v\n", items)
		return
	}
	for i, col := range columns {
		if i > 0 {
			fmt.Fprint(tw, "\t")
		}
		fmt.Fprint(tw, strings.ToUpper(col))
	}
	fmt.Fprintln(tw)
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			fmt.Fprintf(tw, "%v\n", item)
			continue
		}
		for i, col := range columns {
			if i > 0 {
				fmt.Fprint(tw, "\t")
			}
			fmt.Fprint(tw, valueString(m[col]))
		}
		fmt.Fprintln(tw)
	}
	_ = tw.Flush()
}

func renderKeyValues(w *strings.Builder, m map[string]any) {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	for _, key := range sortedMapKeys(m) {
		value := m[key]
		switch v := value.(type) {
		case map[string]any, []any:
			if key == "sidebar" || key == "config" || key == "article" {
				encoded := compactString(v)
				fmt.Fprintf(tw, "%s:\t%s\n", key, encoded)
			} else {
				fmt.Fprintf(tw, "%s:\t%s\n", key, compactString(v))
			}
		default:
			fmt.Fprintf(tw, "%s:\t%s\n", key, valueString(v))
		}
	}
	_ = tw.Flush()
}

func valueString(v any) string {
	switch value := v.(type) {
	case nil:
		return ""
	case string:
		return value
	case float64:
		if value == float64(int64(value)) {
			return strconv.FormatInt(int64(value), 10)
		}
		return strconv.FormatFloat(value, 'f', 3, 64)
	case bool:
		if value {
			return "true"
		}
		return "false"
	default:
		return compactString(value)
	}
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if value, ok := m[key].(string); ok {
		return value
	}
	return valueString(m[key])
}

func formatScore(v any) string {
	if f, ok := v.(float64); ok {
		return fmt.Sprintf("%.4f", f)
	}
	return valueString(v)
}

func compactString(v any) string {
	encoded, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(encoded)
}

// articleBodyText picks the best readable HTML and text bodies for rendering.
func articleBodyParts(article model.Article) (htmlBody, textBody string) {
	htmlBody = strings.TrimSpace(article.ExtractedHTML)
	if htmlBody == "" {
		htmlBody = strings.TrimSpace(article.ContentHTML)
	}
	textBody = strings.TrimSpace(article.ExtractedText)
	if textBody == "" {
		textBody = strings.TrimSpace(article.ContentText)
	}
	return htmlBody, textBody
}

func renderArticleMarkdown(article model.Article) string {
	var b strings.Builder
	if title := strings.TrimSpace(article.Title); title != "" {
		fmt.Fprintf(&b, "# %s\n\n", title)
	}
	if meta := articleMetaLine(article); meta != "" {
		b.WriteString(meta)
		b.WriteString("\n\n")
	}
	htmlBody, textBody := articleBodyParts(article)
	body := ""
	if htmlBody != "" {
		body = htmlToMarkdown(htmlBody)
	} else {
		body = textBody
	}
	body = strings.TrimSpace(body)
	if body != "" {
		b.WriteString(body)
		b.WriteString("\n")
	}
	return b.String()
}

func renderArticleText(article model.Article) string {
	var b strings.Builder
	if title := strings.TrimSpace(article.Title); title != "" {
		b.WriteString(title)
		b.WriteString("\n\n")
	}
	if meta := articleMetaLine(article); meta != "" {
		b.WriteString(meta)
		b.WriteString("\n\n")
	}
	htmlBody, textBody := articleBodyParts(article)
	body := ""
	if htmlBody != "" {
		body = htmlToText(htmlBody)
	} else {
		body = textBody
	}
	body = strings.TrimSpace(body)
	if body != "" {
		b.WriteString(body)
		b.WriteString("\n")
	}
	return b.String()
}

func renderArticleHTML(article model.Article) string {
	htmlBody, textBody := articleBodyParts(article)
	if htmlBody != "" {
		return htmlBody
	}
	if textBody != "" {
		return "<p>" + html.EscapeString(textBody) + "</p>"
	}
	return ""
}

func articleMetaLine(article model.Article) string {
	parts := make([]string, 0, 4)
	if feed := strings.TrimSpace(article.FeedTitle); feed != "" {
		parts = append(parts, feed)
	}
	if author := strings.TrimSpace(article.Author); author != "" {
		parts = append(parts, author)
	}
	if !article.PublishedAt.IsZero() {
		parts = append(parts, article.PublishedAt.UTC().Format("2006-01-02"))
	}
	if link := strings.TrimSpace(article.URL); link != "" {
		parts = append(parts, link)
	}
	return strings.Join(parts, " · ")
}

// htmlToMarkdown converts article HTML into clean Markdown.
func htmlToMarkdown(raw string) string {
	return renderHTML(raw, true)
}

// htmlToText converts article HTML into clean plain text.
func htmlToText(raw string) string {
	return renderHTML(raw, false)
}

func renderHTML(raw string, markdown bool) string {
	doc, err := xhtml.Parse(strings.NewReader(raw))
	if err != nil {
		return strings.TrimSpace(raw)
	}
	r := &htmlRenderer{markdown: markdown}
	r.renderChildren(doc)
	return cleanupRendered(r.b.String())
}

type htmlRenderer struct {
	markdown  bool
	b         strings.Builder
	listStack []string
	pre       bool
}

func (r *htmlRenderer) renderChildren(n *xhtml.Node) {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		r.renderNode(child)
	}
}

func (r *htmlRenderer) renderNode(n *xhtml.Node) {
	switch n.Type {
	case xhtml.TextNode:
		text := n.Data
		if !r.pre {
			text = collapseWhitespace(text)
		}
		r.b.WriteString(text)
		return
	case xhtml.DocumentNode:
		r.renderChildren(n)
		return
	case xhtml.ElementNode:
	default:
		return
	}

	tag := strings.ToLower(n.Data)
	switch tag {
	case "script", "style", "noscript", "head", "title", "meta", "link":
		return
	case "br":
		r.b.WriteString("\n")
	case "hr":
		r.blockStart()
		if r.markdown {
			r.b.WriteString("---")
		}
		r.blockEnd()
	case "h1", "h2", "h3", "h4", "h5", "h6":
		r.blockStart()
		level := int(tag[1] - '0')
		if r.markdown {
			r.b.WriteString(strings.Repeat("#", level))
			r.b.WriteString(" ")
		}
		r.renderChildren(n)
		r.blockEnd()
	case "p", "div", "section", "article", "main", "header", "footer", "aside", "figure", "figcaption":
		r.blockStart()
		r.renderChildren(n)
		r.blockEnd()
	case "strong", "b":
		if r.markdown {
			r.b.WriteString("**")
		}
		r.renderChildren(n)
		if r.markdown {
			r.b.WriteString("**")
		}
	case "em", "i":
		if r.markdown {
			r.b.WriteString("*")
		}
		r.renderChildren(n)
		if r.markdown {
			r.b.WriteString("*")
		}
	case "del", "s", "strike":
		if r.markdown {
			r.b.WriteString("~~")
		}
		r.renderChildren(n)
		if r.markdown {
			r.b.WriteString("~~")
		}
	case "code":
		if r.pre {
			r.renderChildren(n)
			return
		}
		if r.markdown {
			r.b.WriteString("`")
		}
		r.renderChildren(n)
		if r.markdown {
			r.b.WriteString("`")
		}
	case "pre":
		r.blockStart()
		r.pre = true
		if r.markdown {
			r.b.WriteString("```\n")
		}
		r.renderChildren(n)
		r.pre = false
		if r.markdown {
			r.ensureNewline()
			r.b.WriteString("```")
		}
		r.blockEnd()
	case "blockquote":
		inner := r.captureChildren(n)
		inner = strings.TrimSpace(inner)
		if inner == "" {
			return
		}
		r.blockStart()
		for _, line := range strings.Split(inner, "\n") {
			if r.markdown {
				r.b.WriteString("> ")
				r.b.WriteString(line)
			} else {
				r.b.WriteString(line)
			}
			r.b.WriteString("\n")
		}
		r.blockEnd()
	case "ul", "ol":
		r.blockStart()
		r.listStack = append(r.listStack, tag)
		r.renderChildren(n)
		r.listStack = r.listStack[:len(r.listStack)-1]
		r.blockEnd()
	case "li":
		r.ensureNewline()
		for i := 1; i < len(r.listStack); i++ {
			r.b.WriteString("  ")
		}
		if len(r.listStack) > 0 && r.listStack[len(r.listStack)-1] == "ol" {
			index := 1
			for prev := n.PrevSibling; prev != nil; prev = prev.PrevSibling {
				if prev.Type == xhtml.ElementNode && strings.ToLower(prev.Data) == "li" {
					index++
				}
			}
			fmt.Fprintf(&r.b, "%d. ", index)
		} else {
			r.b.WriteString("- ")
		}
		r.renderChildren(n)
		r.b.WriteString("\n")
	case "a":
		href := attrValue(n, "href")
		if r.markdown {
			r.b.WriteString("[")
			r.renderChildren(n)
			r.b.WriteString("](")
			r.b.WriteString(href)
			r.b.WriteString(")")
		} else {
			r.renderChildren(n)
			if href != "" {
				r.b.WriteString(" (")
				r.b.WriteString(href)
				r.b.WriteString(")")
			}
		}
	case "img":
		alt := attrValue(n, "alt")
		src := attrValue(n, "src")
		if r.markdown {
			r.b.WriteString("![")
			r.b.WriteString(alt)
			r.b.WriteString("](")
			r.b.WriteString(src)
			r.b.WriteString(")")
		} else if alt != "" {
			r.b.WriteString(alt)
		}
	case "tr":
		r.ensureNewline()
		r.renderChildren(n)
		r.b.WriteString("\n")
	case "td", "th":
		r.renderChildren(n)
		r.b.WriteString(" ")
	default:
		r.renderChildren(n)
	}
}

func (r *htmlRenderer) captureChildren(n *xhtml.Node) string {
	saved := r.b
	r.b = strings.Builder{}
	r.renderChildren(n)
	out := r.b.String()
	r.b = saved
	return out
}

func (r *htmlRenderer) ensureNewline() {
	s := r.b.String()
	if s == "" || strings.HasSuffix(s, "\n") {
		return
	}
	r.b.WriteString("\n")
}

func (r *htmlRenderer) blockStart() {
	s := r.b.String()
	if s == "" {
		return
	}
	if strings.HasSuffix(s, "\n\n") {
		return
	}
	if strings.HasSuffix(s, "\n") {
		r.b.WriteString("\n")
		return
	}
	r.b.WriteString("\n\n")
}

func (r *htmlRenderer) blockEnd() {
	r.b.WriteString("\n\n")
}

func attrValue(n *xhtml.Node, key string) string {
	for _, attr := range n.Attr {
		if strings.ToLower(attr.Key) == key {
			return attr.Val
		}
	}
	return ""
}

func collapseWhitespace(text string) string {
	var b strings.Builder
	prevSpace := false
	for _, r := range text {
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

func cleanupRendered(raw string) string {
	lines := strings.Split(raw, "\n")
	cleaned := make([]string, 0, len(lines))
	blankRun := 0
	for _, line := range lines {
		line = strings.TrimRightFunc(line, unicode.IsSpace)
		line = strings.TrimLeft(line, " ")
		if line == "" {
			blankRun++
			if blankRun > 2 {
				continue
			}
		} else {
			blankRun = 0
		}
		cleaned = append(cleaned, line)
	}
	return strings.TrimSpace(strings.Join(cleaned, "\n"))
}
