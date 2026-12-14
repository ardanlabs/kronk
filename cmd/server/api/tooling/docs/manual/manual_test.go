package manual

import (
	"strings"
	"testing"
)

func TestInlineMarkdown(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"next chapter", `_Next: [Security & Authentication](#security)_`, `<em>Next: <a href="#security">Security &amp; Authentication</a></em>`},
		{"formatted link", "*[Use `model_id`](#model_id)*", `<em><a href="#model_id">Use <code>model_id</code></a></em>`},
		{"bold code", "**`none` does not force scaling off.**", `<strong><code>none</code> does not force scaling off.</strong>`},
		{"literal code", "`go_*` and `process_*` and `[x](url) <tag>{a&b}`", `<code>go_*</code> and <code>process_*</code> and <code>[x](url) &lt;tag&gt;&#123;a&amp;b&#125;</code>`},
		{"literal text", `<tag> **{a & b}** &lt;`, `&lt;tag&gt; <strong>&#123;a &amp; b&#125;</strong> &amp;lt;`},
		{"attributes", `[x](a"&b) !["<alt>"](a&b)`, `<a href="a&quot;&amp;b">x</a> <img src="a&amp;b" alt="&quot;&lt;alt&gt;&quot;" />`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := convertInlineMarkdown(tt.input); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormattedHeadings(t *testing.T) {
	got := generateManualTSX("## Chapter 1: `API` & **CLI**\n### 1.1 [Use `model_id`](#example)\n#### *Example*\n##### `x`\n")
	for _, want := range []string{
		`<h2 id="chapter-1-api-cli">Chapter 1: <code>API</code> &amp; <strong>CLI</strong></h2>`,
		`<h3 id="11-use-model_id">1.1 <a href="#example">Use <code>model_id</code></a></h3>`,
		`<h4 id="example"><em>Example</em></h4>`,
		`<h5><code>x</code></h5>`,
		`href="#chapter-1-api-cli"`, `>Chapter 1: API &amp; CLI</a>`,
		`href="#11-use-model_id"`, `>1.1 Use model_id</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing generated fragment %q", want)
		}
	}
}
