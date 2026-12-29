// Package frontmatter reads and changes the YAML header between the first two --- lines of a Markdown file.
package frontmatter

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const byteOrderMark = "\ufeff"

var (
	errNoFrontmatter = errors.New("no frontmatter: start the file with a --- line")
	errNotClosed     = errors.New("no closing --- line after the frontmatter")
	// orka writes Task States and Not Done Reasons, which can be Outcome names such as changes-needed.
	// A value that starts with a letter and holds no colon or other mark stays as it is in a plain YAML scalar.
	safeValue = regexp.MustCompile(`^[a-z][a-z0-9 -]*[a-z0-9]$`)
)

// Field is one key and the value that SetFields gives it.
type Field struct {
	Key   string
	Value string
}

// Split returns the YAML between the first two --- lines, and the text after them.
// It finds the lines as SetFields does, then turns CR and CRLF into LF, so a file saved on Windows or an old Mac still reads.
func Split(content string) (header, body string, err error) {
	lines := splitLines(strings.TrimPrefix(content, byteOrderMark))
	if len(lines) == 0 || !isDashLine(lines[0]) {
		return "", "", errNoFrontmatter
	}
	closing := closingLine(lines)
	if closing < 0 {
		return "", "", errNotClosed
	}
	return toLF(strings.Join(lines[1:closing], "")), toLF(strings.Join(lines[closing+1:], "")), nil
}

// toLF turns CRLF and CR line breaks into LF.
func toLF(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

// SetFields gives each key its value in the frontmatter of content, and adds a key that is missing at the end.
// It changes only the bytes of those values, so the line breaks, comments and quotes of the rest stay the same.
// It refuses a value that is not written on one line as a plain or quoted scalar, because it cannot change that safely.
func SetFields(content []byte, fields []Field) ([]byte, error) {
	text := string(content)
	bom := ""
	if strings.HasPrefix(text, byteOrderMark) {
		bom, text = byteOrderMark, text[len(byteOrderMark):]
	}
	lines := splitLines(text)
	if len(lines) == 0 || !isDashLine(lines[0]) {
		return nil, errNoFrontmatter
	}
	closing := closingLine(lines)
	if closing < 0 {
		return nil, errNotClosed
	}
	headerLines := slices.Clone(lines[1:closing])

	top, err := topMap(strings.Join(headerLines, ""))
	if err != nil {
		return nil, err
	}
	lineBreak := breakOf(lines[0])
	indent := ""
	if top != nil && len(top.Content) > 0 {
		indent = strings.Repeat(" ", top.Content[0].Column-1)
	}
	for _, field := range fields {
		if !safeValue.MatchString(field.Value) {
			return nil, fmt.Errorf("orka cannot write %q as the value of %s", field.Value, field.Key)
		}
		keyNode, valueNode := find(top, field.Key)
		if keyNode == nil {
			headerLines = append(headerLines, indent+field.Key+": "+field.Value+lineBreak)
			continue
		}
		cannotChange := fmt.Errorf("line %d: orka cannot change %s here: write it as %s: <value> on one line", keyNode.Line+1, field.Key, field.Key)
		if !isOneLineScalar(keyNode, valueNode) || keyNode.Line > len(headerLines) {
			return nil, cannotChange
		}
		edited, ok := replaceValue(headerLines[keyNode.Line-1], keyNode.Column-1, field.Key, field.Value)
		if !ok {
			return nil, cannotChange
		}
		headerLines[keyNode.Line-1] = edited
	}

	var result strings.Builder
	result.WriteString(bom)
	result.WriteString(lines[0])
	for _, line := range headerLines {
		result.WriteString(line)
	}
	for _, line := range lines[closing:] {
		result.WriteString(line)
	}
	return []byte(result.String()), nil
}

// splitLines splits text after each line break that YAML knows, so its line numbers match the parts.
func splitLines(text string) []string {
	var lines []string
	start := 0
	for index := 0; index < len(text); {
		width := breakWidth(text[index:])
		if width == 0 {
			index++
			continue
		}
		index += width
		lines = append(lines, text[start:index])
		start = index
	}
	if start < len(text) {
		lines = append(lines, text[start:])
	}
	return lines
}

// breakWidth gives the length of the line break at the start of text, or 0 if there is none.
// YAML 1.1 counts NEL, LS and PS as line breaks too.
func breakWidth(text string) int {
	switch {
	case strings.HasPrefix(text, "\r\n"):
		return 2
	case text[0] == '\r' || text[0] == '\n':
		return 1
	case strings.HasPrefix(text, "\u0085"):
		return len("\u0085")
	case strings.HasPrefix(text, "\u2028"), strings.HasPrefix(text, "\u2029"):
		return len("\u2028")
	}
	return 0
}

// breakOf gives the line break at the end of line, or "\n" if it has none.
func breakOf(line string) string {
	content := strings.TrimRight(line, "\r\n")
	if content == line {
		return "\n"
	}
	return line[len(content):]
}

// closingLine gives the index of the first --- line after the opening one, or -1.
func closingLine(lines []string) int {
	for index := 1; index < len(lines); index++ {
		if isDashLine(lines[index]) {
			return index
		}
	}
	return -1
}

// topMap parses header and returns its top map, or nil if the header holds no fields.
func topMap(header string) (*yaml.Node, error) {
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(header), &document); err != nil {
		return nil, err
	}
	if len(document.Content) == 0 || document.Content[0].ShortTag() == "!!null" {
		return nil, nil
	}
	top := document.Content[0]
	if top.Kind != yaml.MappingNode || top.Style&yaml.FlowStyle != 0 {
		return nil, errors.New("orka can change only a frontmatter of key: value lines")
	}
	return top, nil
}

// find returns the key and value nodes of key in the top map, or nil.
func find(top *yaml.Node, key string) (keyNode, valueNode *yaml.Node) {
	if top == nil {
		return nil, nil
	}
	for index := 0; index+1 < len(top.Content); index += 2 {
		if top.Content[index].Value == key {
			return top.Content[index], top.Content[index+1]
		}
	}
	return nil, nil
}

// isOneLineScalar reports whether the value is a plain or quoted scalar on the line of its key.
func isOneLineScalar(keyNode, valueNode *yaml.Node) bool {
	if valueNode.Kind != yaml.ScalarNode || valueNode.Line != keyNode.Line {
		return false
	}
	switch valueNode.Style {
	case 0, yaml.DoubleQuotedStyle, yaml.SingleQuotedStyle:
		return true
	}
	return false
}

// replaceValue puts value in place of the scalar after "key:" on line. It reports false if the line is not in that form.
func replaceValue(line string, indent int, key, value string) (string, bool) {
	if indent > len(line) || strings.TrimLeft(line[:indent], " ") != "" || !strings.HasPrefix(line[indent:], key) {
		return "", false
	}
	position := skipBlanks(line, indent+len(key))
	if position >= len(line) || line[position] != ':' {
		return "", false
	}
	tokenStart := skipBlanks(line, position+1)
	tokenEnd, ok := scalarEnd(line, tokenStart)
	if !ok || !restIsComment(line, tokenEnd) {
		return "", false
	}
	if tokenStart == position+1 {
		value = " " + value
	}
	return line[:tokenStart] + value + line[tokenEnd:], true
}

// scalarEnd gives the end of the plain or quoted scalar that starts at start.
func scalarEnd(line string, start int) (int, bool) {
	if start >= len(line) {
		return start, true
	}
	switch line[start] {
	case '"':
		for index := start + 1; index < len(line); index++ {
			switch line[index] {
			case '\\':
				index++
			case '"':
				return index + 1, true
			}
		}
		return 0, false
	case '\'':
		for index := start + 1; index < len(line); index++ {
			if line[index] != '\'' {
				continue
			}
			if index+1 < len(line) && line[index+1] == '\'' {
				index++
				continue
			}
			return index + 1, true
		}
		return 0, false
	case '!', '&', '*', '|', '>', '[', '{', '#':
		return 0, false
	}
	end := start
	for index := start; index < len(line) && breakWidth(line[index:]) == 0; index++ {
		if line[index] == '#' && (line[index-1] == ' ' || line[index-1] == '\t') {
			break
		}
		if line[index] != ' ' && line[index] != '\t' {
			end = index + 1
		}
	}
	return end, true
}

// restIsComment reports whether line after position holds only blanks, a comment and the line break.
func restIsComment(line string, position int) bool {
	position = skipBlanks(line, position)
	return position >= len(line) || line[position] == '#' || breakWidth(line[position:]) == len(line)-position
}

// skipBlanks gives the first position at or after position that is not a space or a tab.
func skipBlanks(line string, position int) int {
	for position < len(line) && (line[position] == ' ' || line[position] == '\t') {
		position++
	}
	return position
}

func isDashLine(line string) bool {
	return strings.TrimRight(line, "\r\n") == "---"
}
