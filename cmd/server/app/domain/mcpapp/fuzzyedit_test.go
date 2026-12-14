package mcpapp

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestFuzzyEdit(t *testing.T) {
	a := App{log: logger.New(io.Discard, logger.LevelInfo, "test", nil)}
	tests := []struct {
		name, content, old, replacement, want, wantErr string
	}{
		{"mixed endings", "p\r\nq\na\r\nb\nc\r\n", "a\nb", "x\ny", "p\r\nq\nx\r\ny\nc\r\n", ""},
		{"LF block", "p\r\na\nb\nc\r\n", "a\r\nb", "x\ny", "p\r\nx\ny\nc\r\n", ""},
		{"whole line fallback", "redder\nred\r\nend", "red", "blue", "redder\nblue\r\nend", ""},
		{"unterminated line", "p\r\n  red", " red ", "blue", "p\r\nblue", ""},
		{"repeated blocks", "a\nb\na\nb\n", "a\nb", "x", "", "ambiguous"},
		{"repeated substrings", "redder red", "red", "x", "", "ambiguous"},
		{"overlapping", "banana", "ana", "x", "", "ambiguous"},
		{"trimmed matches", " red\n\tred", "   red", "x", "", "ambiguous"},
		{"missing", "red\n", "green", "x", "", "not found"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "file.txt")
			if err := os.WriteFile(path, []byte(tt.content), 0600); err != nil {
				t.Fatal(err)
			}

			result, _, err := a.fuzzyEdit(t.Context(), nil, FuzzyEditInput{FilePath: path, OldString: tt.old, NewString: tt.replacement})
			if err != nil {
				t.Fatal(err)
			}
			msg := result.Content[0].(*mcp.TextContent).Text
			if result.IsError != (tt.wantErr != "") || !strings.Contains(msg, tt.wantErr) {
				t.Errorf("got %q, want error containing %q", msg, tt.wantErr)
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := tt.want
			if tt.wantErr != "" {
				want = tt.content
			}
			if string(got) != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

func TestTieredReplace_ExactMatch(t *testing.T) {
	content := "func main() {\n\tfmt.Println(\"hello\")\n}\n"
	oldStr := "func main() {\n\tfmt.Println(\"hello\")\n}"
	newStr := "func main() {\n\tfmt.Println(\"world\")\n}"

	result, err := tieredReplace(content, oldStr, newStr)
	if err != nil {
		t.Fatal(err)
	}

	expected := "func main() {\n\tfmt.Println(\"world\")\n}\n"
	if result != expected {
		t.Errorf("got:\n%q\nwant:\n%q", result, expected)
	}
}

func TestTieredReplace_LineEndingNormalization(t *testing.T) {
	content := "line1\r\nline2\r\nline3\r\n"
	oldStr := "line1\nline2\nline3"
	newStr := "replaced"

	result, err := tieredReplace(content, oldStr, newStr)
	if err != nil {
		t.Fatal(err)
	}

	if result != "replaced\r\n" {
		t.Errorf("got: %q", result)
	}
}

func TestTieredReplace_IndentInsensitive(t *testing.T) {
	content := "package main\n\n\tfunc hello() {\n\t\tfmt.Println(\"hi\")\n\t}\n"
	oldStr := "func hello() {\n    fmt.Println(\"hi\")\n}"
	newStr := "func hello() {\n\tfmt.Println(\"bye\")\n}"

	result, err := tieredReplace(content, oldStr, newStr)
	if err != nil {
		t.Fatal(err)
	}

	if result != "package main\n\nfunc hello() {\n\tfmt.Println(\"bye\")\n}\n" {
		t.Errorf("got:\n%q", result)
	}
}

func TestTieredReplace_NoMatch(t *testing.T) {
	content := "func main() {\n\tfmt.Println(\"hello\")\n}\n"
	oldStr := "func doesNotExist() {}"
	newStr := "replaced"

	_, err := tieredReplace(content, oldStr, newStr)
	if !errors.Is(err, errNotFound) {
		t.Fatalf("got %v, want %v", err, errNotFound)
	}
}

func TestTieredReplace_AmbiguousMatch(t *testing.T) {
	content := "fmt.Println(\"a\")\nfmt.Println(\"a\")\n"
	oldStr := "fmt.Println(\"a\")"
	newStr := "fmt.Println(\"b\")"

	_, err := tieredReplace(content, oldStr, newStr)
	if !errors.Is(err, errAmbiguous) {
		t.Fatalf("got %v, want %v", err, errAmbiguous)
	}
}

func TestTieredReplace_IndentInsensitive_Ambiguous(t *testing.T) {
	content := "\tfmt.Println(\"a\")\n    fmt.Println(\"a\")\n"
	oldStr := "fmt.Println(\"a\")"
	newStr := "fmt.Println(\"b\")"

	_, err := tieredReplace(content, oldStr, newStr)
	if !errors.Is(err, errAmbiguous) {
		t.Fatalf("got %v, want %v", err, errAmbiguous)
	}
}
