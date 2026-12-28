package settings_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/settings"
)

// publishedSchema gives the schema as an editor reads it.
func publishedSchema(t *testing.T) map[string]any {
	t.Helper()
	var schema map[string]any
	if err := json.Unmarshal(settings.Schema(), &schema); err != nil {
		t.Fatal(err)
	}
	return schema
}

// child gives the part of a schema at key, and fails the test if it is not a schema.
func child(t *testing.T, schema map[string]any, path, key string) map[string]any {
	t.Helper()
	part, isSchema := schema[key].(map[string]any)
	if !isSchema {
		t.Fatalf("%s: the schema has no %s", path, key)
	}
	return part
}

// yamlKeys gives the YAML key of each field of a struct that the settings read.
func yamlKeys(structType reflect.Type) map[string]reflect.Type {
	keys := map[string]reflect.Type{}
	for field := range structType.Fields() {
		if key := field.Tag.Get("yaml"); key != "-" {
			keys[key] = field.Type
		}
	}
	return keys
}

// assertSchemaMatchesType fails the test where the schema and the settings type at path have different keys or types.
func assertSchemaMatchesType(t *testing.T, path string, schema map[string]any, goType reflect.Type) {
	t.Helper()
	switch goType.Kind() {
	case reflect.Pointer:
		assertSchemaMatchesType(t, path, schema, goType.Elem())
	case reflect.Struct:
		if schema["additionalProperties"] != false {
			t.Errorf("%s: the schema lets keys through that the settings refuse", path)
		}
		properties := child(t, schema, path, "properties")
		keys := yamlKeys(goType)
		schemaKeys := slices.Sorted(maps.Keys(properties))
		ruleKeys := slices.Sorted(maps.Keys(keys))
		if !slices.Equal(schemaKeys, ruleKeys) {
			t.Errorf("%s: the schema has keys %v, the settings have keys %v", path, schemaKeys, ruleKeys)
			return
		}
		for key, fieldType := range keys {
			assertSchemaMatchesType(t, path+"."+key, child(t, properties, path, key), fieldType)
		}
	case reflect.Map:
		assertSchemaMatchesType(t, path+".*", child(t, schema, path, "additionalProperties"), goType.Elem())
	case reflect.Slice:
		assertSchemaMatchesType(t, path+"[]", child(t, schema, path, "items"), goType.Elem())
	case reflect.String:
		if schema["type"] != "string" {
			t.Errorf("%s: the schema type is %v, the settings read a string", path, schema["type"])
		}
	case reflect.Bool:
		if schema["type"] != "boolean" {
			t.Errorf("%s: the schema type is %v, the settings read true or false", path, schema["type"])
		}
	}
}

// enumValues gives the values that the schema allows at a path of property names.
func enumValues(t *testing.T, path ...string) []string {
	t.Helper()
	schema := publishedSchema(t)
	for _, key := range path {
		switch key {
		case "*":
			schema = child(t, schema, strings.Join(path, "."), "additionalProperties")
		case "[]":
			schema = child(t, schema, strings.Join(path, "."), "items")
		default:
			schema = child(t, child(t, schema, strings.Join(path, "."), "properties"), strings.Join(path, "."), key)
		}
	}
	rawValues, isList := schema["enum"].([]any)
	if !isList || len(rawValues) == 0 {
		t.Fatalf("%s: the schema has no enum", strings.Join(path, "."))
	}
	values := make([]string, 0, len(rawValues))
	for _, rawValue := range rawValues {
		values = append(values, rawValue.(string))
	}
	return values
}

// assertLoads fails the test if the settings text does not pass the start-up check.
func assertLoads(t *testing.T, text string) {
	t.Helper()
	if _, err := settings.Load(projectWithSettings(t, text)); err != nil {
		t.Errorf("%v\nfor settings:\n%s", err, text)
	}
}

// TestTheSchemaHasTheSameKeysAndTypesAsTheSettings proves that the schema allows each key that the settings read, and no other key.
func TestTheSchemaHasTheSameKeysAndTypesAsTheSettings(t *testing.T) {
	assertSchemaMatchesType(t, "settings", publishedSchema(t), reflect.TypeFor[settings.Settings]())
}

// TestEachSourceKindInTheSchemaPassesTheStartUpCheck proves that the schema lists no Source kind that orka refuses.
func TestEachSourceKindInTheSchemaPassesTheStartUpCheck(t *testing.T) {
	for _, kind := range enumValues(t, "source", "kind") {
		assertLoads(t, "version: 1\nsource:\n  kind: "+kind+"\n")
	}
}

// TestEachWorkerKindInTheSchemaPassesTheStartUpCheck proves that the schema lists no Worker kind that orka refuses.
func TestEachWorkerKindInTheSchemaPassesTheStartUpCheck(t *testing.T) {
	fieldsOfKind := map[string]string{
		"program": "    command: ./do.sh\n",
		"agent":   "    harness: claude-code\n    person: false\n",
		"human":   "",
	}
	for _, kind := range enumValues(t, "workers", "*", "kind") {
		fields, known := fieldsOfKind[kind]
		if !known {
			t.Errorf("the schema lists Worker kind %q, which this test does not know", kind)
			continue
		}
		assertLoads(t, "version: 1\nsource:\n  kind: markdown\nworkers:\n  someone:\n    kind: "+kind+"\n"+fields)
	}
}

// TestEachHarnessInTheSchemaPassesTheStartUpCheck proves that the schema lists no Harness that orka refuses.
func TestEachHarnessInTheSchemaPassesTheStartUpCheck(t *testing.T) {
	for _, harness := range enumValues(t, "workers", "*", "harness") {
		assertLoads(t, "version: 1\nsource:\n  kind: markdown\nworkers:\n  agent:\n    kind: agent\n    harness: "+harness+"\n    person: false\n")
	}
}

// TestEachStepKindInTheSchemaPassesTheStartUpCheck proves that the schema lists no Step Kind that orka refuses.
func TestEachStepKindInTheSchemaPassesTheStartUpCheck(t *testing.T) {
	for _, kind := range enumValues(t, "steps", "[]", "kind") {
		assertLoads(t, "version: 1\nsource:\n  kind: markdown\nworkers:\n  agent:\n    kind: agent\n    harness: claude-code\n    person: false\n"+
			"steps:\n  - name: work\n    kind: "+kind+"\n    worker: agent\n")
	}
}

// TestWriteSchemaWritesTheSchemaIntoTheOrkaFolder proves where an editor finds the schema.
func TestWriteSchemaWritesTheSchemaIntoTheOrkaFolder(t *testing.T) {
	project := projectWithSettings(t, "version: 1\n")

	if err := settings.WriteSchema(project); err != nil {
		t.Fatal(err)
	}

	written, err := os.ReadFile(filepath.Join(project, ".orka", "schema.json"))
	if err != nil || string(written) != string(settings.Schema()) {
		t.Fatalf("schema.json = %q, %v", written, err)
	}
}

// TestWriteSchemaMakesNoOrkaFolder proves that a project with no orka Folder gets none from the schema.
func TestWriteSchemaMakesNoOrkaFolder(t *testing.T) {
	project := t.TempDir()

	if err := settings.WriteSchema(project); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(project, ".orka")); !os.IsNotExist(err) {
		t.Fatalf("Stat .orka = %v", err)
	}
}
