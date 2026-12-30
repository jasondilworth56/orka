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

	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/settings"
)

// publishedSchema gives the schema of a project with no Workers and no Steps, as an editor reads it.
func publishedSchema(t *testing.T) map[string]any {
	t.Helper()
	return parseSchema(t, settings.Schema(settings.Settings{}))
}

// parseSchema parses the JSON of a schema.
func parseSchema(t *testing.T, content []byte) map[string]any {
	t.Helper()
	var schema map[string]any
	if err := json.Unmarshal(content, &schema); err != nil {
		t.Fatal(err)
	}
	return schema
}

// writtenSchema writes the schema of the project with text as its settings, and gives the schema that an editor reads.
func writtenSchema(t *testing.T, text string) map[string]any {
	t.Helper()
	project := projectWithSettings(t, text)
	if err := settings.WriteSchema(project); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(filepath.Join(project, ".orka", "schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	return parseSchema(t, written)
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
		// The tag may carry options after the key, such as omitempty.
		if key, _, _ := strings.Cut(field.Tag.Get("yaml"), ","); key != "-" {
			keys[key] = field.Type
		}
	}
	return keys
}

// assertSchemaMatchesType fails the test where the schema and the settings type at path have different keys or types.
func assertSchemaMatchesType(t *testing.T, path string, schema map[string]any, goType reflect.Type) {
	t.Helper()
	if reflect.PointerTo(goType).Implements(reflect.TypeFor[yaml.Unmarshaler]()) {
		assertSchemaMatchesCustomType(t, path, schema, goType)
		return
	}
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

// assertSchemaMatchesCustomType checks a type that reads its own YAML: a list in the settings must be an array in the schema.
// The tests of the type's start-up check cover its items.
func assertSchemaMatchesCustomType(t *testing.T, path string, schema map[string]any, goType reflect.Type) {
	t.Helper()
	if goType.Kind() == reflect.Slice && schema["type"] != "array" {
		t.Errorf("%s: the schema type is %v, the settings read a list", path, schema["type"])
	}
}

// enumValues gives the values that the published schema allows at a path of property names.
func enumValues(t *testing.T, path ...string) []string {
	t.Helper()
	return enumAt(t, publishedSchema(t), path...)
}

// enumAt gives the values that schema allows at a path of property names.
func enumAt(t *testing.T, schema map[string]any, path ...string) []string {
	t.Helper()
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
		"program":     "    command: ./do.sh\n",
		"agent":       "    harness: claude-code\n    person: false\n",
		"human":       "",
		"merge-queue": "",
	}
	for _, kind := range enumValues(t, "workers", "*", "kind") {
		fields, known := fieldsOfKind[kind]
		if !known {
			t.Errorf("the schema lists Worker kind %q, which this test does not know", kind)
			continue
		}
		sourceKind := "markdown"
		if kind == settings.MergeQueue {
			sourceKind = "github"
		}
		assertLoads(t, "version: 1\nsource:\n  kind: "+sourceKind+"\nworkers:\n  someone:\n    kind: "+kind+"\n"+fields)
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
	if err != nil || string(written) != string(settings.Schema(settings.Settings{})) {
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

const settingsWithNames = "version: 1\nsource:\n  kind: markdown\nworkers:\n  writer:\n    kind: human\n  checker:\n    kind: human\n" +
	"steps:\n  - name: build\n    worker: writer\n  - name: review\n    worker: checker\n    needs: [build]\n"

// TestTheWrittenSchemaListsTheWorkerNamesOfTheProject proves that an editor offers the project's Workers for the worker of a Step.
func TestTheWrittenSchemaListsTheWorkerNamesOfTheProject(t *testing.T) {
	workers := enumAt(t, writtenSchema(t, settingsWithNames), "steps", "[]", "worker")

	if !slices.Equal(workers, []string{"checker", "writer"}) {
		t.Fatalf("worker enum = %v", workers)
	}
}

// TestTheWrittenSchemaListsTheStepNamesOfTheProject proves that an editor offers the project's Steps for the needs of a Step.
func TestTheWrittenSchemaListsTheStepNamesOfTheProject(t *testing.T) {
	steps := enumAt(t, writtenSchema(t, settingsWithNames), "steps", "[]", "needs", "[]")

	if !slices.Equal(steps, []string{"build", "review"}) {
		t.Fatalf("needs enum = %v", steps)
	}
}

// TestTheWrittenSchemaListsTheNamesOfSettingsThatOrkaRefuses proves that an editor still offers the names while a person fixes the settings.
func TestTheWrittenSchemaListsTheNamesOfSettingsThatOrkaRefuses(t *testing.T) {
	refused := "debug: maybe\n" + settingsWithNames
	if _, err := settings.Load(projectWithSettings(t, refused)); err == nil {
		t.Fatal("Load accepted the settings")
	}

	workers := enumAt(t, writtenSchema(t, refused), "steps", "[]", "worker")

	if !slices.Equal(workers, []string{"checker", "writer"}) {
		t.Fatalf("worker enum = %v", workers)
	}
}

// TestASchemaWithNoWorkersLetsAStepNameAnyWorker proves that the schema gives no empty list, which no value could match.
func TestASchemaWithNoWorkersLetsAStepNameAnyWorker(t *testing.T) {
	steps := child(t, child(t, publishedSchema(t), "settings", "properties"), "settings", "steps")
	worker := child(t, child(t, child(t, steps, "steps", "items"), "steps[]", "properties"), "steps[]", "worker")

	if _, hasEnum := worker["enum"]; hasEnum {
		t.Fatalf("worker = %v", worker)
	}
}

// oneOfAt gives the schema at index in the oneOf list of schema.
func oneOfAt(t *testing.T, schema map[string]any, index int) map[string]any {
	t.Helper()
	choices, isList := schema["oneOf"].([]any)
	if !isList || index >= len(choices) {
		t.Fatalf("the schema has no oneOf choice %d", index)
	}
	return choices[index].(map[string]any)
}

// TestTheWrittenSchemaListsTheStepNamesOfTheProjectForABackToRule proves that an editor offers the project's Steps
// as the target of a back to rule, and no other key in that rule.
func TestTheWrittenSchemaListsTheStepNamesOfTheProjectForABackToRule(t *testing.T) {
	step := child(t, child(t, child(t, writtenSchema(t, settingsWithNames), "settings", "properties"), "settings", "steps"), "steps", "items")
	outcome := child(t, child(t, child(t, step, "steps[]", "properties"), "steps[]", "outcomes"), "outcomes", "items")
	rule := child(t, oneOfAt(t, outcome, 1), "outcomes[]", "additionalProperties")
	backTo := oneOfAt(t, rule, 1)

	if targets := enumAt(t, backTo, "back to"); !slices.Equal(targets, []string{"build", "review"}) || backTo["additionalProperties"] != false {
		t.Fatalf("back to = %v", backTo)
	}
}
