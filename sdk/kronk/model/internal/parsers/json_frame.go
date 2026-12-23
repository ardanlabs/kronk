package parsers

// JSONFrame tracks the first object or array in a growing buffer. It only
// identifies a possible boundary; the family decoder still validates JSON.
type JSONFrame struct {
	pos, depth            int
	quoted, escaped, done bool
}

// End returns the exclusive end once, on the first balanced close. Pass the
// whole buffer starting at '{' or '[', and use a fresh frame for each value.
func (f *JSONFrame) End(content string) int {
	if f.done {
		return 0
	}
	for f.pos < len(content) {
		c := content[f.pos]
		f.pos++
		switch {
		case f.escaped:
			f.escaped = false
		case f.quoted && c == '\\':
			f.escaped = true
		case c == '"':
			f.quoted = !f.quoted
		case f.quoted:
			continue
		case c == '{' || c == '[':
			f.depth++
		case c == '}' || c == ']':
			f.depth--
			if f.depth == 0 {
				f.done = true
				return f.pos
			}
		}
	}
	return 0
}
