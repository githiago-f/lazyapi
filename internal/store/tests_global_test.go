package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestLoadGlobalTests(t *testing.T) {
	dir := t.TempDir()
	specPath := filepath.Join(dir, "spec.yml")
	spec := &openapi3.T{}

	if src, path, err := LoadGlobalTests(spec, specPath); src != "" || path != "" || err != nil {
		t.Fatalf("no global: %q %q %v", src, path, err)
	}

	// Convention: .lazyapi/global.js
	if err := os.MkdirAll(filepath.Join(dir, ".lazyapi", "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".lazyapi", "global.js"), []byte("conv"), 0o644); err != nil {
		t.Fatal(err)
	}
	if src, path, err := LoadGlobalTests(spec, specPath); src != "conv" || filepath.Base(path) != "global.js" || err != nil {
		t.Fatalf("convention: %q %q %v", src, path, err)
	}

	// The root-level extension wins.
	if err := os.WriteFile(filepath.Join(dir, ".lazyapi", "tests", "utils.ts"), []byte("ext"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec.Extensions = map[string]any{TestsExtension: ".lazyapi/tests/utils.ts"}
	if src, _, err := LoadGlobalTests(spec, specPath); src != "ext" || err != nil {
		t.Fatalf("extension: %q %v", src, err)
	}

	for _, bad := range []string{"../outside.js", ".lazyapi/secrets/x.js", ".lazyapi/tests/x.lua"} {
		spec.Extensions[TestsExtension] = bad
		if _, _, err := LoadGlobalTests(spec, specPath); err == nil {
			t.Errorf("%s: want an error", bad)
		}
	}
}
