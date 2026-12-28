package sync

import (
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoGDriveImportInSyncPackages(t *testing.T) {
	dirs := []string{
		".",
		"transport",
		filepath.Join("transport", "transporttest"),
		"secrets",
		"matchutil",
	}

	fset := token.NewFileSet()
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir(%q): %v", dir, err)
		}
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			name := ent.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			fullPath := filepath.Join(dir, name)
			fileAST, err := parser.ParseFile(fset, fullPath, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("ParseFile(%q): %v", fullPath, err)
			}
			for _, imp := range fileAST.Imports {
				val := strings.Trim(imp.Path.Value, `"`)
				if val == "MyRreader/internal/gdrive" || strings.HasPrefix(val, "MyRreader/internal/gdrive/") {
					t.Fatalf("%s must not import %q", fullPath, val)
				}
			}
		}
	}

	// Cross-check resolved Go package graph via `go list`.
	cmd := exec.Command("go", "list", "-f", "{{.ImportPath}} -> {{.Imports}}", "./...", "./transport/...", "./secrets/...", "./matchutil/...")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, string(out))
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "MyRreader/internal/gdrive") {
			t.Fatalf("go list detected forbidden dependency on internal/gdrive: %s", line)
		}
	}
}
