package fonts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestImportAndListFonts(t *testing.T) {
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "src")
	fontsDir := filepath.Join(tmp, "fonts")
	_ = os.MkdirAll(srcDir, 0o755)

	ttfPath := filepath.Join(srcDir, " Literata.ttf")
	if err := os.WriteFile(ttfPath, []byte("dummy-ttf"), 0o644); err != nil {
		t.Fatal(err)
	}
	badPath := filepath.Join(srcDir, "readme.txt")
	if err := os.WriteFile(badPath, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := ImportFont(badPath, fontsDir); err == nil {
		t.Fatalf("expected error for unsupported .txt font")
	}

	info, err := ImportFont(ttfPath, fontsDir)
	if err != nil {
		t.Fatalf("ImportFont failed: %v", err)
	}
	if info.Format != "truetype" {
		t.Errorf("got format %q, want truetype", info.Format)
	}

	list, err := ListFonts(fontsDir)
	if err != nil {
		t.Fatalf("ListFonts failed: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 font, got %d", len(list))
	}
}
