package transport

import (
	"errors"
	"testing"
)

func TestCleanRelPath(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{"empty input", "", "", true},
		{"simple path", "foo/bar/baz", "foo/bar/baz", false},
		{"single segment", "foo", "foo", false},
		{"valid nested with spaces and Cyrillic", "Books/Моя полка/Война и мир.fb2.zip", "Books/Моя полка/Война и мир.fb2.zip", false},
		{"valid dotfile segment", "Books/.myreader_quotes/quote_1.json", "Books/.myreader_quotes/quote_1.json", false},
		{"NFC normalization Cyrillic", "Books/и\u0306/фаи\u0306л.fb2", "Books/й/файл.fb2", false},
		{"NFC normalization Latin", "Books/cafe\u0301.epub", "Books/café.epub", false},
		{"dot segment rejected", "a/./b", "", true},
		{"single dot rejected", ".", "", true},
		{"double dot rejected", "..", "", true},
		{"double slash rejected", "a//b", "", true},
		{"trailing slash rejected", "foo/", "", true},
		{"leading slash rejected", "/foo/bar", "", true},
		{"path traversal rejected", "../foo", "", true},
		{"nested path traversal rejected", "Books/../secret", "", true},
		{"UNC path rejected", "//server/share", "", true},
		{"UNC backslash rejected", `\\server\share`, "", true},
		{"absolute POSIX path rejected", "/etc/passwd", "", true},
		{"absolute Windows path rejected", "C:/Windows/System32", "", true},
		{"backslash rejected", `foo\bar`, "", true},
		{"colon rejected", "foo:bar", "", true},
		{"NUL byte rejected", "foo\x00bar", "", true},
		{"control char tab rejected", "foo\tbar", "", true},
		{"control char newline rejected", "foo\nbar", "", true},
		{"DEL char rejected", "foo\x7fbar", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CleanRelPath(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("CleanRelPath(%q) err=%v, wantErr=%v", tt.input, err, tt.wantErr)
				return
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("CleanRelPath(%q) = %q, want %q", tt.input, got, tt.want)
			}
			if tt.wantErr && !errors.Is(err, ErrInvalidPath) {
				t.Errorf("CleanRelPath(%q) error must wrap ErrInvalidPath, got %v", tt.input, err)
			}
		})
	}
}

func TestCleanRelDir(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{"empty input allowed", "", "", false},
		{"simple path", "foo/bar/baz", "foo/bar/baz", false},
		{"single segment", "foo", "foo", false},
		{"nested Cyrillic and dotdir", "Books/.myreader_positions/Архив", "Books/.myreader_positions/Архив", false},
		{"NFC normalization Cyrillic", "Books/и\u0306", "Books/й", false},
		{"dot segment rejected", "a/./b", "", true},
		{"double slash rejected", "a//b", "", true},
		{"trailing slash rejected", "foo/", "", true},
		{"leading slash rejected", "/foo/bar", "", true},
		{"path traversal rejected", "../foo", "", true},
		{"UNC path rejected", "//server/share", "", true},
		{"absolute POSIX path rejected", "/etc/passwd", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CleanRelDir(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("CleanRelDir(%q) err=%v, wantErr=%v", tt.input, err, tt.wantErr)
				return
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("CleanRelDir(%q) = %q, want %q", tt.input, got, tt.want)
			}
			if tt.wantErr && !errors.Is(err, ErrInvalidPath) {
				t.Errorf("CleanRelDir(%q) error must wrap ErrInvalidPath, got %v", tt.input, err)
			}
		})
	}
}

func TestPathKey(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"simple lowercase", "Foo/Bar/Baz", "foo/bar/baz"},
		{"already lowercase", "foo/bar/baz", "foo/bar/baz"},
		{"mixed case", "MiXeD/CaSe/PaTh", "mixed/case/path"},
		{"with spaces", "My Path/Another Path", "my path/another path"},
		{"Cyrillic mixed", "Привет/Мир", "привет/мир"},
		{"NFC Cyrillic i with breve", "И\u0306/Bar", "й/bar"},
		{"NFC Latin e with acute", "E\u0301/Foo", "é/foo"},
		{"empty input", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PathKey(tt.input); got != tt.want {
				t.Errorf("PathKey(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestSplitDirBase(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantDir  string
		wantBase string
	}{
		{"simple path", "foo/bar/baz", "foo/bar", "baz"},
		{"two segments", "Books/catalog.json", "Books", "catalog.json"},
		{"single segment", "foo", "", "foo"},
		{"empty input", "", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotDir, gotBase := SplitDirBase(tt.input)
			if gotDir != tt.wantDir || gotBase != tt.wantBase {
				t.Errorf("SplitDirBase(%q) = (%q, %q), want (%q, %q)", tt.input, gotDir, gotBase, tt.wantDir, tt.wantBase)
			}
		})
	}
}
