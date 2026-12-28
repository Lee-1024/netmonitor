package api_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
	"google.golang.org/protobuf/reflect/protoreflect"
	"netmonitor/api/v1"
)

func TestContract(t *testing.T) {
	read := func(path string) []byte {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	var spec struct {
		Paths      map[string]map[string]any
		Components struct {
			Schemas map[string]struct{ Properties map[string]any }
		}
	}
	if err := yaml.Unmarshal(read("openapi/openapi.yaml"), &spec); err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile(`HandleFunc\("([A-Z]+) (/(?:api/v1/[^"]+|healthz|readyz))"`)
	for _, m := range routes.FindAllStringSubmatch(string(read("../internal/server/platform.go")), -1) {
		path, method := m[2], strings.ToLower(m[1])
		if spec.Paths[path][method] == nil {
			t.Errorf("missing %s %s", method, path)
		}
		delete(spec.Paths[path], method)
	}
	for path, ops := range spec.Paths {
		if len(ops) > 0 {
			t.Errorf("unregistered operation on %s", path)
		}
	}
	for _, messages := range []protoreflect.MessageDescriptors{v1.File_control_proto.Messages(), v1.File_telemetry_proto.Messages()} {
		for i := 0; i < messages.Len(); i++ {
			msg := messages.Get(i)
			props := spec.Components.Schemas[string(msg.Name())].Properties
			fields := msg.Fields()
			if len(props) != fields.Len() {
				t.Errorf("%s field count mismatch", msg.Name())
			}
			for j := 0; j < fields.Len(); j++ {
				name := fields.Get(j).Name()
				if props[string(name)] == nil {
					t.Errorf("missing %s.%s", msg.Name(), name)
				}
			}
		}
	}
}
