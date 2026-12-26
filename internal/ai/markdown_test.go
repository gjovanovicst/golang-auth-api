package ai

import (
	"strings"
	"testing"
)

func TestRenderMarkdownEscapesHTML(t *testing.T) {
	cases := []string{
		`<script>alert('xss')</script>`,
		`<img src=x onerror="alert(1)">`,
		`[click](javascript:alert(1))`,
		`[click](data:text/html;base64,PHNjcmlwdD4=)`,
		`<a href="javascript:alert(1)">x</a>`,
	}
	for _, input := range cases {
		output := RenderMarkdown(input)
		lower := strings.ToLower(output)
		for _, forbidden := range []string{"<script", "<img", `onerror="`, `href="javascript:`, `href="data:`} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("unsafe output for %q: %q contains %q", input, output, forbidden)
			}
		}
	}
}

func TestRenderMarkdownFormatsSafeContent(t *testing.T) {
	output := RenderMarkdown("# Title\n\nHello **bold** and *italic* and `code`.\n\n- one\n- two\n\n```go\nfmt.Println(\"hi\")\n```\n\n[OpenAI](https://example.com/?a=1&b=2)")
	for _, expected := range []string{
		"<h1>Title</h1>", "<strong>bold</strong>", "<em>italic</em>", "<code>code</code>",
		"<ul>", "<li>one</li>", `<pre><code class="language-go">`, `fmt.Println(&#34;hi&#34;)`,
		`<a href="https://example.com/?a=1&amp;b=2" target="_blank" rel="noopener noreferrer">OpenAI</a>`,
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output %q missing %q", output, expected)
		}
	}
}

func TestRenderMarkdownJavascriptLinksStayText(t *testing.T) {
	output := RenderMarkdown("[click](javascript:alert(1))")
	if strings.Contains(output, "<a ") {
		t.Fatalf("javascript link must not become an anchor: %q", output)
	}
	if !strings.Contains(output, "javascript:alert(1)") {
		t.Fatalf("expected escaped link text to remain: %q", output)
	}
}
