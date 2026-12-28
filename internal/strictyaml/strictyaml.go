// Package strictyaml decodes YAML that people write by hand, with every unknown key as an error.
package strictyaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"

	"go.yaml.in/yaml/v3"
)

var unknownField = regexp.MustCompile(`^line (\d+): field (.+) not found in type \S+$`)

// UnknownKeyError says that the YAML holds a key that the target has no field for.
// The decode still fills every other field.
type UnknownKeyError struct {
	Line string
	Key  string
}

// Error names the line and the key.
func (unknownKey *UnknownKeyError) Error() string {
	return fmt.Sprintf("line %s: unknown key %q", unknownKey.Line, unknownKey.Key)
}

// ErrSecondDocument says that content holds more than one YAML document.
var ErrSecondDocument = errors.New("a second YAML document (after a --- or ... line) is not allowed")

// Decode decodes content into target and returns one error for each problem, in orka's words.
// Empty content decodes to no fields and no error.
func Decode(content []byte, target any) []error {
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	decoder.KnownFields(true)
	err := decoder.Decode(target)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		var second yaml.Node
		if errors.Is(decoder.Decode(&second), io.EOF) {
			return nil
		}
		return []error{ErrSecondDocument}
	}
	var typeError *yaml.TypeError
	if !errors.As(err, &typeError) {
		return []error{err}
	}
	problems := make([]error, 0, len(typeError.Errors))
	for _, message := range typeError.Errors {
		if match := unknownField.FindStringSubmatch(message); match != nil {
			problems = append(problems, &UnknownKeyError{Line: match[1], Key: match[2]})
			continue
		}
		problems = append(problems, errors.New(message))
	}
	return problems
}
