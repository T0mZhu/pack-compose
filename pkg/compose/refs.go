package compose

import (
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v4"
)

// references are the files a compose file points at: included compose files
// (top level `include`) and extended service definitions (`extends.file`).
type references struct {
	composeFiles []string
	plainFiles   []string
}

// collectReferences scans a compose file for local file references. The scan is
// best effort: compose-go already validated the file, so unparsable or unusual
// content simply yields no references instead of failing the whole run.
func collectReferences(composeFile string) references {
	data, err := os.ReadFile(composeFile)
	if err != nil {
		return references{}
	}
	var document any
	if err := yaml.Unmarshal(data, &document); err != nil {
		return references{}
	}
	root, ok := document.(map[string]any)
	if !ok {
		return references{}
	}

	dir := filepath.Dir(composeFile)
	var refs references

	for _, item := range asList(root["include"]) {
		switch value := item.(type) {
		case string:
			refs.composeFiles = append(refs.composeFiles, filepath.Join(dir, value))
		case map[string]any:
			base := dir
			if projectDir, ok := value["project_directory"].(string); ok && projectDir != "" {
				base = filepath.Join(dir, projectDir)
			}
			for _, path := range asList(value["path"]) {
				if name, ok := path.(string); ok {
					refs.composeFiles = append(refs.composeFiles, filepath.Join(base, name))
				}
			}
			for _, path := range asList(value["env_file"]) {
				if name, ok := path.(string); ok {
					refs.plainFiles = append(refs.plainFiles, filepath.Join(base, name))
				}
			}
		}
	}

	for _, service := range asMap(root["services"]) {
		extends, ok := asMap(service)["extends"].(map[string]any)
		if !ok {
			continue
		}
		if file, ok := extends["file"].(string); ok && file != "" {
			refs.composeFiles = append(refs.composeFiles, filepath.Join(dir, file))
		}
	}

	return refs
}

func asList(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case nil:
		return nil
	default:
		return []any{typed}
	}
}

func asMap(value any) map[string]any {
	typed, _ := value.(map[string]any)
	return typed
}
