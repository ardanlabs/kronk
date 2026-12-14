package mcpapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FuzzyEditInput defines the input parameters for the fuzzy_edit tool.
type FuzzyEditInput struct {
	FilePath  string `json:"file_path" jsonschema:"Absolute path to the file to edit"`
	OldString string `json:"old_string" jsonschema:"The text to find in the file (fuzzy whitespace matching is applied)"`
	NewString string `json:"new_string" jsonschema:"The replacement text"`
}

func (a *App) fuzzyEdit(ctx context.Context, req *mcp.CallToolRequest, input FuzzyEditInput) (*mcp.CallToolResult, any, error) {
	a.log.Info(ctx, "fuzzy_edit", "status", "request", "file", input.FilePath)

	if input.FilePath == "" {
		return errorResult("file_path is required"), nil, nil
	}

	if input.OldString == "" {
		return errorResult("old_string is required"), nil, nil
	}

	content, err := os.ReadFile(input.FilePath)
	if err != nil {
		a.log.Error(ctx, "fuzzy_edit", "status", "read error", "err", err)
		return errorResult(fmt.Sprintf("failed to read file: %v", err)), nil, nil
	}

	replaced, err := tieredReplace(string(content), input.OldString, input.NewString)
	if err != nil {
		a.log.Info(ctx, "fuzzy_edit", "status", err.Error(), "file", input.FilePath)
		return errorResult(err.Error()), nil, nil
	}

	if err := os.WriteFile(input.FilePath, []byte(replaced), 0644); err != nil {
		a.log.Error(ctx, "fuzzy_edit", "status", "write error", "err", err)
		return errorResult(fmt.Sprintf("failed to write file: %v", err)), nil, nil
	}

	a.log.Info(ctx, "fuzzy_edit", "status", "completed", "file", input.FilePath)

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: fmt.Sprintf("Successfully edited %s", input.FilePath)},
		},
	}, nil, nil
}

// =============================================================================
// Tiered Replace
// =============================================================================

var (
	errAmbiguous = errors.New("old_string is ambiguous; include more surrounding text")
	errNotFound  = errors.New("old_string not found in file (even with fuzzy matching)")
)

// tieredReplace uses the first unique match. Comparing first and last
// positions also catches overlapping occurrences.
func tieredReplace(content, oldStr, newStr string) (string, error) {
	exact := strings.Index(content, oldStr)
	if exact >= 0 && exact == strings.LastIndex(content, oldStr) {
		return content[:exact] + newStr + content[exact+len(oldStr):], nil
	}

	normContent := strings.ReplaceAll(content, "\r\n", "\n")
	normOld := strings.ReplaceAll(oldStr, "\r\n", "\n")
	norm := strings.Index(normContent, normOld)
	if norm >= 0 && norm == strings.LastIndex(normContent, normOld) {
		start := originalOffset(content, norm)
		end := start + originalOffset(content[start:], len(normOld))
		if strings.Contains(content[start:end], "\r\n") && !strings.Contains(newStr, "\r\n") {
			newStr = strings.ReplaceAll(newStr, "\n", "\r\n")
		}
		return content[:start] + newStr + content[end:], nil
	}

	// An ambiguous substring can still identify a unique whole line.
	result, err := indentInsensitiveReplace(content, oldStr, newStr)
	if err != nil && (exact >= 0 || norm >= 0) {
		return "", errAmbiguous
	}

	return result, err
}

// originalOffset counts each CRLF as one byte, just as normalization does.
func originalOffset(content string, normalized int) int {
	var offset int
	for range normalized {
		if strings.HasPrefix(content[offset:], "\r\n") {
			offset++
		}
		offset++
	}
	return offset
}

// indentInsensitiveReplace compares whole lines without surrounding whitespace.
func indentInsensitiveReplace(content, oldStr, newStr string) (string, error) {
	contentLines := slices.Collect(strings.Lines(content))
	oldLines := strings.Split(oldStr, "\n")

	// Remove trailing empty line from oldLines if it exists (artifact of
	// trailing newline in the search string).
	if len(oldLines) > 0 && strings.TrimSpace(oldLines[len(oldLines)-1]) == "" {
		oldLines = oldLines[:len(oldLines)-1]
	}

	if len(oldLines) == 0 {
		return "", errNotFound
	}

	// Build trimmed versions of old lines for comparison.
	trimmedOld := make([]string, len(oldLines))
	for i, line := range oldLines {
		trimmedOld[i] = strings.TrimSpace(line)
	}

	// Slide over content lines looking for a match.
	idx := -1
	for i := range len(contentLines) - len(oldLines) + 1 {
		if !matchesAt(contentLines, i, trimmedOld) {
			continue
		}
		if idx >= 0 {
			return "", errAmbiguous
		}
		idx = i
	}
	if idx < 0 {
		return "", errNotFound
	}

	var start int
	for _, line := range contentLines[:idx] {
		start += len(line)
	}
	end := start
	for _, line := range contentLines[idx : idx+len(oldLines)] {
		end += len(line)
	}

	// Retain the original terminator unless the replacement supplies one.
	if !strings.HasSuffix(newStr, "\n") {
		switch {
		case strings.HasSuffix(content[:end], "\r\n"):
			end -= 2
		case strings.HasSuffix(content[:end], "\n"):
			end--
		}
	}

	return content[:start] + newStr + content[end:], nil
}

// matchesAt reports whether trimmedOld matches contentLines starting at
// position start, comparing with leading/trailing whitespace stripped.
func matchesAt(contentLines []string, start int, trimmedOld []string) bool {
	for j, trimmed := range trimmedOld {
		if strings.TrimSpace(contentLines[start+j]) != trimmed {
			return false
		}
	}

	return true
}

// =============================================================================

func errorResult(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: fmt.Sprintf("error: %s", msg)},
		},
		IsError: true,
	}
}
