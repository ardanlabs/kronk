package defaults

import (
	"os"
	"strings"
	"testing"
)

func TestModelConfigDocumentation(t *testing.T) {
	header := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		docs, _, found := strings.Cut(string(data), "\nkms:")
		if !found {
			t.Fatalf("%s: missing top-level kms section", path)
		}
		return docs
	}

	if header(embeddedModelConfigPath) != header("../../../zarf/kms/model_config.yaml") {
		t.Error("keep the documentation above kms: identical in sdk/tools/defaults/yaml/model_config.yaml and zarf/kms/model_config.yaml")
	}
}
