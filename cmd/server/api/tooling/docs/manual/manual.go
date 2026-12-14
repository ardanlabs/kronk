// Package manual provides a documentation generator that converts MANUAL.md to React.
package manual

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type chapter struct {
	id       string
	title    string
	sections []section
}

type section struct {
	id    string
	title string
	level int
}

func Run() error {
	manualDir := ".manual"
	outputDir := "cmd/server/api/frontends/bui/src/components"

	content, err := loadManualContent(manualDir)
	if err != nil {
		return fmt.Errorf("reading manual chapters: %w", err)
	}

	tsx := generateManualTSX(content)

	outputPath := outputDir + "/DocsManual.tsx"
	if err := os.WriteFile(outputPath, []byte(tsx), 0644); err != nil {
		return fmt.Errorf("writing file: %w", err)
	}

	fmt.Printf("Generated %s\n", outputPath)
	return nil
}

func loadManualContent(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("reading directory %s: %w", dir, err)
	}

	var combined strings.Builder

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "chapter-") || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}

		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", entry.Name(), err)
		}

		normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
		combined.WriteString(processChapterFile(normalized))
		combined.WriteString("\n")
	}

	return combined.String(), nil
}

func processChapterFile(content string) string {
	lines := strings.Split(content, "\n")
	var result []string
	inTOC := false

	for _, line := range lines {
		if line == "## Table of Contents" {
			inTOC = true
			continue
		}
		if inTOC {
			if line == "---" {
				inTOC = false
			}
			continue
		}

		if strings.HasPrefix(line, "# Chapter ") {
			line = "#" + line
		}

		result = append(result, line)
	}

	return strings.Join(result, "\n")
}

func generateManualTSX(markdown string) string {
	var b strings.Builder

	chapters := parseChapters(markdown)
	htmlContent := markdownToJSX(markdown)

	b.WriteString(`import { useState, useEffect } from 'react';
import { useLocation } from 'react-router-dom';

export default function DocsManual() {
  const [activeSection, setActiveSection] = useState('');
  const location = useLocation();

  useEffect(() => {
    if (location.hash) {
      const id = location.hash.slice(1);
      const scrollToElement = () => {
        const element = document.getElementById(id);
        const container = document.querySelector('.main-content');
        if (element && container) {
          const containerRect = container.getBoundingClientRect();
          const elementRect = element.getBoundingClientRect();
          const offset = elementRect.top - containerRect.top + container.scrollTop;
          container.scrollTo({ top: offset - 20, behavior: 'smooth' });
        }
      };
      requestAnimationFrame(scrollToElement);
    }
  }, [location.key]);

  useEffect(() => {
    const container = document.querySelector('.main-content');
    if (!container) return;

    const handleScroll = () => {
      const sections = document.querySelectorAll('.manual-content h2, .manual-content h3');
      let current = '';
      sections.forEach((section) => {
        const rect = section.getBoundingClientRect();
        if (rect.top <= 100) {
          current = section.id;
        }
      });
      setActiveSection(current);
    };

    container.addEventListener('scroll', handleScroll);
    return () => container.removeEventListener('scroll', handleScroll);
  }, []);

  useEffect(() => {
    if (activeSection) {
      const activeLink = document.querySelector('.doc-sidebar a[href="#' + activeSection + '"]');
      if (activeLink) {
        const sidebar = document.querySelector('.doc-sidebar');
        if (sidebar) {
          const sidebarRect = sidebar.getBoundingClientRect();
          const linkRect = activeLink.getBoundingClientRect();
          const offset = linkRect.top - sidebarRect.top + sidebar.scrollTop - 20;
          sidebar.scrollTo({ top: offset, behavior: 'smooth' });
        }
      }
    }
  }, [activeSection]);

  return (
    <div>
      <div className="page-header">
        <h2>Kronk Manual</h2>
        <p>Complete documentation for the Kronk Model Server</p>
      </div>

      <div className="doc-layout">
        <div className="doc-content manual-content">
`)

	b.WriteString(htmlContent)

	b.WriteString(`
        </div>

        <nav className="doc-sidebar">
          <div className="doc-sidebar-content">
`)

	for _, ch := range chapters {
		b.WriteString("            <div className=\"doc-index-section\">\n")
		fmt.Fprintf(&b, "              <a href=\"#%s\" className={`doc-index-header ${activeSection === '%s' ? 'active' : ''}`}>%s</a>\n",
			ch.id, ch.id, escapeJSX(ch.title))

		if len(ch.sections) > 0 {
			b.WriteString("              <ul>\n")
			for _, sec := range ch.sections {
				fmt.Fprintf(&b, "                <li><a href=\"#%s\" className={activeSection === '%s' ? 'active' : ''}>%s</a></li>\n",
					sec.id, sec.id, escapeJSX(sec.title))
			}
			b.WriteString("              </ul>\n")
		}

		b.WriteString("            </div>\n")
	}

	b.WriteString(`          </div>
        </nav>
      </div>
    </div>
  );
}
`)

	return b.String()
}

func parseChapters(markdown string) []chapter {
	var chapters []chapter
	lines := strings.Split(markdown, "\n")

	var currentChapter *chapter

	reH2 := regexp.MustCompile(`^## (.+)`)
	reH3 := regexp.MustCompile(`^### (.+)`)

	for _, line := range lines {
		switch {
		case reH2.MatchString(line):
			if currentChapter != nil {
				chapters = append(chapters, *currentChapter)
			}
			title := renderInline(reH2.FindStringSubmatch(line)[1], true)
			currentChapter = &chapter{
				id:    toAnchor(title),
				title: title,
			}
		case reH3.MatchString(line) && currentChapter != nil:
			title := renderInline(reH3.FindStringSubmatch(line)[1], true)
			currentChapter.sections = append(currentChapter.sections, section{
				id:    toAnchor(title),
				title: title,
				level: 3,
			})
		}
	}

	if currentChapter != nil {
		chapters = append(chapters, *currentChapter)
	}

	return chapters
}

var reOrderedList = regexp.MustCompile(`^\d+\. (.+)`)
var reHeading = regexp.MustCompile(`^(#{1,5}) (.*)$`)

func markdownToJSX(markdown string) string {
	lines := strings.Split(markdown, "\n")
	var result []string
	inCodeBlock := false
	codeBlockLang := ""
	var codeLines []string
	inTable := false
	var tableLines []string
	inUL := false
	var ulItems []string
	inOL := false
	var olItems []string
	var olSubItems [][]string // Sub-items (nested UL) per OL item
	var paraLines []string

	flushParagraph := func() {
		if len(paraLines) > 0 {
			merged := strings.Join(paraLines, " ")
			result = append(result, fmt.Sprintf("          <p>%s</p>", convertInlineMarkdown(merged)))
			paraLines = nil
		}
	}

	// List items are accumulated as RAW markdown text (not yet
	// inline-converted) because a single `<li>` body can span multiple
	// source lines via list-continuation (an indented line under an OL
	// entry, or a wrapped UL entry). Inline parsers like the inline-code
	// regex `([^`]+)` only match within one line, so converting per-line
	// would leave a backtick-span that crosses lines unrecognised — and
	// any `<word>` inside it would then leak through as a (broken) JSX
	// tag. Converting once at flush time, after the continuation lines
	// have been joined, gives the inline parsers the complete span.
	flushUL := func() {
		flushParagraph()
		if len(ulItems) > 0 {
			result = append(result, "          <ul>")
			for _, item := range ulItems {
				result = append(result, fmt.Sprintf("            <li>%s</li>", convertInlineMarkdown(item)))
			}
			result = append(result, "          </ul>")
			ulItems = nil
		}
		inUL = false
	}

	flushOL := func() {
		flushParagraph()
		if len(olItems) > 0 {
			result = append(result, "          <ol>")
			for j, item := range olItems {
				switch {
				case j < len(olSubItems) && len(olSubItems[j]) > 0:
					result = append(result, fmt.Sprintf("            <li>%s", convertInlineMarkdown(item)))
					result = append(result, "              <ul>")
					for _, sub := range olSubItems[j] {
						result = append(result, fmt.Sprintf("                <li>%s</li>", convertInlineMarkdown(sub)))
					}
					result = append(result, "              </ul>")
					result = append(result, "            </li>")
				default:
					result = append(result, fmt.Sprintf("            <li>%s</li>", convertInlineMarkdown(item)))
				}
			}
			result = append(result, "          </ol>")
			olItems = nil
			olSubItems = nil
		}
		inOL = false
	}

	for i := range lines {
		line := lines[i]

		if strings.HasPrefix(line, "```") {
			flushParagraph()
			flushUL()
			flushOL()

			switch {
			case !inCodeBlock:
				inCodeBlock = true
				codeBlockLang = strings.TrimPrefix(line, "```")
				codeLines = nil
			default:
				code := escapeForTemplateLiteral(strings.Join(codeLines, "\n"))

				switch {
				case codeBlockLang != "":
					result = append(result, fmt.Sprintf("          <pre className=\"code-block\"><code className=\"language-%s\">{`%s`}</code></pre>", codeBlockLang, code))
				default:
					result = append(result, fmt.Sprintf("          <pre className=\"code-block\"><code>{`%s`}</code></pre>", code))
				}

				inCodeBlock = false
				codeBlockLang = ""
			}
			continue
		}

		if inCodeBlock {
			codeLines = append(codeLines, line)
			continue
		}

		switch {
		case strings.HasPrefix(line, "|") && strings.Contains(line, "|"):
			flushParagraph()
			flushUL()
			flushOL()
			if !inTable {
				inTable = true
				tableLines = nil
			}
			tableLines = append(tableLines, line)
			continue
		case inTable:
			result = append(result, convertTable(tableLines))
			inTable = false
			tableLines = nil
		}

		if inOL {
			trimmed := strings.TrimLeft(line, " \t")
			if item, ok := strings.CutPrefix(trimmed, "- "); ok && line != trimmed {
				if len(olSubItems) == 0 {
					olSubItems = make([][]string, len(olItems))
				}
				for len(olSubItems) < len(olItems) {
					olSubItems = append(olSubItems, nil)
				}
				olSubItems[len(olItems)-1] = append(olSubItems[len(olItems)-1], item)
				continue
			}
			// Continuation line: indented, non-empty, not a sub-item.
			if line != trimmed && trimmed != "" && len(olItems) > 0 {
				olItems[len(olItems)-1] += " " + trimmed
				continue
			}
			// Blank line between items — skip without flushing.
			if trimmed == "" {
				continue
			}
		}

		if inUL {
			trimmed := strings.TrimLeft(line, " \t")
			// Continuation line: indented, non-empty, not a nested bullet.
			if line != trimmed && trimmed != "" && !strings.HasPrefix(trimmed, "- ") && !strings.HasPrefix(trimmed, "* ") && len(ulItems) > 0 {
				ulItems[len(ulItems)-1] += " " + trimmed
				continue
			}
			// Blank line between items — skip without flushing.
			if trimmed == "" {
				continue
			}
		}

		switch {
		case strings.HasPrefix(line, "- "):
			flushOL()
			inUL = true
			ulItems = append(ulItems, strings.TrimPrefix(line, "- "))
			continue
		case strings.HasPrefix(line, "* "):
			flushOL()
			inUL = true
			ulItems = append(ulItems, strings.TrimPrefix(line, "* "))
			continue
		default:
			if inUL {
				flushUL()
			}
		}

		switch matches := reOrderedList.FindStringSubmatch(line); {
		case len(matches) > 1:
			flushUL()
			inOL = true
			olItems = append(olItems, matches[1])
			continue
		default:
			if inOL {
				flushOL()
			}
		}

		switch heading := reHeading.FindStringSubmatch(line); {
		case heading != nil:
			flushParagraph()
			level, title := len(heading[1]), heading[2]
			id := ""
			if level <= 4 {
				id = fmt.Sprintf(` id="%s"`, toAnchor(renderInline(title, true)))
			}
			result = append(result, fmt.Sprintf("          <h%d%s>%s</h%d>", level, id, convertInlineMarkdown(title), level))
		case strings.HasPrefix(line, "> "):
			flushParagraph()
			quote := strings.TrimPrefix(line, "> ")
			result = append(result, fmt.Sprintf("          <blockquote>%s</blockquote>", convertInlineMarkdown(quote)))
		case line == "---":
			flushParagraph()
			result = append(result, "          <hr />")
		case strings.TrimSpace(line) != "":
			paraLines = append(paraLines, strings.TrimSpace(line))
		default:
			flushParagraph()
		}
	}

	flushParagraph()
	flushUL()
	flushOL()

	if inTable {
		result = append(result, convertTable(tableLines))
	}

	return strings.Join(result, "\n")
}

func convertTable(lines []string) string {
	if len(lines) < 2 {
		return ""
	}

	var b strings.Builder
	b.WriteString("          <table className=\"flags-table\">\n")

	headerCells := parseTableRow(lines[0])
	b.WriteString("            <thead>\n              <tr>\n")
	for _, cell := range headerCells {
		fmt.Fprintf(&b, "                <th>%s</th>\n", convertInlineMarkdown(cell))
	}
	b.WriteString("              </tr>\n            </thead>\n")

	b.WriteString("            <tbody>\n")
	for i := 2; i < len(lines); i++ {
		cells := parseTableRow(lines[i])
		b.WriteString("              <tr>\n")
		for _, cell := range cells {
			fmt.Fprintf(&b, "                <td>%s</td>\n", convertInlineMarkdown(cell))
		}
		b.WriteString("              </tr>\n")
	}
	b.WriteString("            </tbody>\n")
	b.WriteString("          </table>")

	return b.String()
}

func parseTableRow(line string) []string {
	line = strings.Trim(line, "|")
	parts := strings.Split(line, "|")
	var cells []string
	for _, p := range parts {
		cells = append(cells, strings.TrimSpace(p))
	}
	return cells
}

// Treat code and links as units when looking for the end of emphasis.
const inlineCode = "`[^`]+`"
const inlineLink = `!?\[[^\]]*\]\([^)]+\)`
const inlineAtom = inlineCode + `|` + inlineLink

var reInline = regexp.MustCompile(inlineAtom +
	`|</?picture>|<(?:source|img|br|hr|input|meta|link)(?:\s+[^<>{}]*)?/?>` +
	`|\*\*(?:` + inlineAtom + `|.)+?\*\*` +
	`|\*(?:` + inlineAtom + `|[^*])+\*` +
	`|\b_(?:` + inlineAtom + `|.)+?_\b`)

func convertInlineMarkdown(text string) string {
	return renderInline(text, false)
}

// renderInline parses only source Markdown, never the JSX it emits. Plain
// mode gives headings and sidebar links the same visible text without markup.
func renderInline(text string, plain bool) string {
	literal := escapeJSX
	if plain {
		literal = func(s string) string { return s }
	}

	var b strings.Builder
	start := 0
	for _, match := range reInline.FindAllStringIndex(text, -1) {
		b.WriteString(literal(text[start:match[0]]))
		token := text[match[0]:match[1]]
		start = match[1]

		switch token[0] {
		case '<':
			if !plain {
				b.WriteString(htmlToJSX(token))
			}

		case '`':
			code := literal(token[1 : len(token)-1])
			if !plain {
				code = "<code>" + code + "</code>"
			}
			b.WriteString(code)

		case '!', '[':
			link, image := strings.CutPrefix(token, "!")
			label, url, _ := strings.Cut(link[1:len(link)-1], "](")
			switch {
			case plain:
				b.WriteString(renderInline(label, true))
			case image:
				fmt.Fprintf(&b, `<img src="%s" alt="%s" />`, escapeAttribute(url), escapeAttribute(label))
			default:
				fmt.Fprintf(&b, `<a href="%s">%s</a>`, escapeAttribute(url), convertInlineMarkdown(label))
			}

		case '*', '_':
			tag, width := "em", 1
			if strings.HasPrefix(token, "**") {
				tag, width = "strong", 2
			}
			body := renderInline(token[width:len(token)-width], plain)
			if !plain {
				body = fmt.Sprintf("<%s>%s</%s>", tag, body, tag)
			}
			b.WriteString(body)
		}
	}
	b.WriteString(literal(text[start:]))
	return b.String()
}

func escapeAttribute(s string) string {
	return strings.ReplaceAll(escapeJSX(s), `"`, "&quot;")
}

func escapeJSX(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "{", "&#123;")
	s = strings.ReplaceAll(s, "}", "&#125;")
	return s
}

func escapeForTemplateLiteral(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "`", "\\`")
	s = strings.ReplaceAll(s, "${", "\\${")
	return s
}

// htmlToJSX rewrites raw HTML embedded in markdown so it parses as valid JSX.
// It renames HTML attributes that differ in JSX (e.g., srcset -> srcSet) and
// self-closes void elements (source, img, br, hr, input, meta, link) when they
// are written as <tag ...> instead of <tag ... />.
func htmlToJSX(s string) string {
	s = regexp.MustCompile(`\bsrcset=`).ReplaceAllString(s, "srcSet=")

	voidTags := []string{"source", "img", "br", "hr", "input", "meta", "link"}
	for _, tag := range voidTags {
		re := regexp.MustCompile(`<` + tag + `\b([^>]*[^/])?>`)
		s = re.ReplaceAllStringFunc(s, func(match string) string {
			inner := strings.TrimSuffix(match, ">")
			inner = strings.TrimRight(inner, " ")
			return inner + " />"
		})
	}
	return s
}

var reAnchorPunctuation = regexp.MustCompile("[.,'\"()&/:<>{}`*]")

func toAnchor(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, " ", "-")
	s = reAnchorPunctuation.ReplaceAllString(s, "")
	re := regexp.MustCompile(`-+`)
	s = re.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	return s
}
