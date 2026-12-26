package ai

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
)

var (
	linkPattern    = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	boldPattern    = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	italicPattern  = regexp.MustCompile(`\*([^*\n]+)\*`)
	headingPattern = regexp.MustCompile(`^(#{1,4})\s+(.*)$`)
	ulPattern      = regexp.MustCompile(`^[-*]\s+(.*)$`)
	olPattern      = regexp.MustCompile(`^\d+\.\s+(.*)$`)
	codeLangSafe   = regexp.MustCompile(`[^a-zA-Z0-9_+-]`)
	tableSepCell   = regexp.MustCompile(`^:?-{3,}:?$`)
)

// RenderMarkdown renders the assistant's Markdown subset to HTML. It is HTML-escaping
// first: raw HTML, script tags, event-handler attributes and unsafe URL schemes never
// become markup. Supported syntax: headings, paragraphs, line breaks, unordered/ordered
// lists, GFM-style pipe tables, fenced code blocks, inline code, bold, italic and http(s)
// links.
func RenderMarkdown(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	var out strings.Builder
	var paragraph []string
	var listType string
	var codeLines []string
	inCode := false
	codeLang := ""
	codeFence := ""

	flushParagraph := func() {
		if len(paragraph) == 0 {
			return
		}
		out.WriteString("<p>")
		for i, line := range paragraph {
			if i > 0 {
				out.WriteString("<br>")
			}
			out.WriteString(renderInline(line))
		}
		out.WriteString("</p>")
		paragraph = nil
	}
	closeList := func() {
		if listType != "" {
			out.WriteString("</" + listType + ">")
			listType = ""
		}
	}
	flushCode := func() {
		out.WriteString("<pre><code")
		if codeLang != "" {
			out.WriteString(` class="language-` + codeLang + `"`)
		}
		out.WriteString(">")
		out.WriteString(html.EscapeString(strings.Join(codeLines, "\n")))
		out.WriteString("</code></pre>")
		codeLines = nil
		codeLang = ""
	}

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if inCode {
			if strings.HasPrefix(trimmed, "```") {
				flushCode()
				inCode = false
				codeFence = ""
				continue
			}
			codeLines = append(codeLines, line)
			continue
		}
		if strings.HasPrefix(trimmed, "```") {
			flushParagraph()
			closeList()
			inCode = true
			codeFence = "```"
			codeLang = codeLangSafe.ReplaceAllString(strings.TrimSpace(strings.TrimPrefix(trimmed, "```")), "")
			continue
		}
		if trimmed == "" {
			flushParagraph()
			closeList()
			continue
		}
		if strings.Contains(line, "|") && i+1 < len(lines) {
			header := splitTableRow(line)
			separator := splitTableRow(lines[i+1])
			if len(header) > 0 && len(separator) == len(header) && isTableSeparator(separator) {
				flushParagraph()
				closeList()
				var rows [][]string
				next := i + 2
				for next < len(lines) && strings.TrimSpace(lines[next]) != "" && strings.Contains(lines[next], "|") {
					rows = append(rows, splitTableRow(lines[next]))
					next++
				}
				writeTable(&out, header, separator, rows)
				i = next - 1
				continue
			}
		}
		if match := headingPattern.FindStringSubmatch(trimmed); match != nil {
			flushParagraph()
			closeList()
			level := len(match[1])
			fmt.Fprintf(&out, "<h%d>%s</h%d>", level, renderInline(match[2]), level)
			continue
		}
		if match := ulPattern.FindStringSubmatch(trimmed); match != nil {
			flushParagraph()
			if listType != "ul" {
				closeList()
				out.WriteString("<ul>")
				listType = "ul"
			}
			out.WriteString("<li>" + renderInline(match[1]) + "</li>")
			continue
		}
		if match := olPattern.FindStringSubmatch(trimmed); match != nil {
			flushParagraph()
			if listType != "ol" {
				closeList()
				out.WriteString("<ol>")
				listType = "ol"
			}
			out.WriteString("<li>" + renderInline(match[1]) + "</li>")
			continue
		}
		closeList()
		paragraph = append(paragraph, line)
	}
	if inCode {
		// Unterminated fence: render what was collected as code rather than dropping it.
		_ = codeFence
		flushCode()
	}
	flushParagraph()
	closeList()
	return out.String()
}

func splitTableRow(line string) []string {
	value := strings.TrimSpace(line)
	value = strings.TrimPrefix(value, "|")
	value = strings.TrimSuffix(value, "|")
	if value == "" {
		return nil
	}
	parts := strings.Split(value, "|")
	cells := make([]string, len(parts))
	for i, part := range parts {
		cells[i] = strings.TrimSpace(part)
	}
	return cells
}

func isTableSeparator(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, cell := range cells {
		if !tableSepCell.MatchString(cell) {
			return false
		}
	}
	return true
}

func tableAlignments(separator []string) []string {
	alignments := make([]string, len(separator))
	for i, cell := range separator {
		left := strings.HasPrefix(cell, ":")
		right := strings.HasSuffix(cell, ":")
		switch {
		case left && right:
			alignments[i] = "center"
		case right:
			alignments[i] = "right"
		default:
			alignments[i] = "left"
		}
	}
	return alignments
}

func writeTable(out *strings.Builder, header, separator []string, rows [][]string) {
	alignments := tableAlignments(separator)
	out.WriteString(`<div class="assistant-table-wrap"><table class="assistant-table"><thead><tr>`)
	for i, cell := range header {
		out.WriteString(`<th style="text-align:` + alignments[i] + `">` + renderInline(cell) + `</th>`)
	}
	out.WriteString(`</tr></thead><tbody>`)
	for _, row := range rows {
		out.WriteString("<tr>")
		for i := range header {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			out.WriteString(`<td style="text-align:` + alignments[i] + `">` + renderInline(cell) + `</td>`)
		}
		out.WriteString("</tr>")
	}
	out.WriteString("</tbody></table></div>")
}

func renderInline(raw string) string {
	// Protect inline code spans before formatting/link replacements.
	parts := strings.Split(raw, "`")
	var codeSpans []string
	var escaped strings.Builder
	for i, part := range parts {
		if i%2 == 1 && len(parts) > 1 {
			codeSpans = append(codeSpans, html.EscapeString(part))
			fmt.Fprintf(&escaped, "\x00CODE%d\x00", len(codeSpans)-1)
		} else {
			escaped.WriteString(html.EscapeString(part))
		}
	}
	result := escaped.String()
	result = linkPattern.ReplaceAllStringFunc(result, func(match string) string {
		sub := linkPattern.FindStringSubmatch(match)
		if len(sub) != 3 {
			return match
		}
		rawURL := html.UnescapeString(sub[2])
		parsed, err := url.Parse(rawURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return match
		}
		return `<a href="` + html.EscapeString(rawURL) + `" target="_blank" rel="noopener noreferrer">` + sub[1] + `</a>`
	})
	result = boldPattern.ReplaceAllString(result, `<strong>$1</strong>`)
	result = italicPattern.ReplaceAllString(result, `<em>$1</em>`)
	for i, code := range codeSpans {
		result = strings.ReplaceAll(result, fmt.Sprintf("\x00CODE%d\x00", i), "<code>"+code+"</code>")
	}
	return result
}
