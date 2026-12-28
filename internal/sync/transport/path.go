package transport

import (
	"fmt"
	"path"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// CleanRelPath validates and normalizes a non-empty relative file or directory path.
// Rules:
//   - forward slashes only; backslashes, colons, NUL and control characters are rejected;
//   - no leading or trailing '/', no empty segments ("a//b"), no "." or ".." segments;
//   - Unicode NFC normalized.
func CleanRelPath(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("%w: empty path", ErrInvalidPath)
	}
	return cleanRelCommon(raw, false)
}

// CleanRelDir validates and normalizes a relative directory path.
// An empty string is accepted and represents the transport root.
func CleanRelDir(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	return cleanRelCommon(raw, true)
}

func cleanRelCommon(raw string, _ bool) (string, error) {
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b < 0x20 || b == 0x7f {
			return "", fmt.Errorf("%w: control character in %q", ErrInvalidPath, raw)
		}
		if b == '\\' {
			return "", fmt.Errorf("%w: backslash not allowed in %q", ErrInvalidPath, raw)
		}
		if b == ':' {
			return "", fmt.Errorf("%w: colon not allowed in %q", ErrInvalidPath, raw)
		}
	}

	if strings.HasPrefix(raw, "/") || strings.HasSuffix(raw, "/") {
		return "", fmt.Errorf("%w: leading or trailing slash in %q", ErrInvalidPath, raw)
	}

	normalized := norm.NFC.String(raw)
	segments := strings.Split(normalized, "/")
	for _, seg := range segments {
		if seg == "" {
			return "", fmt.Errorf("%w: empty segment in %q", ErrInvalidPath, raw)
		}
		if seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: dot segment %q in %q", ErrInvalidPath, seg, raw)
		}
	}

	return strings.Join(segments, "/"), nil
}

// PathKey returns a case-insensitive, NFC-normalized comparison key for a cleaned relative path.
func PathKey(cleanPath string) string {
	return strings.ToLower(norm.NFC.String(cleanPath))
}

// SplitDirBase splits a cleaned relative path into its parent directory ("" for root) and base name.
func SplitDirBase(cleanPath string) (dir, base string) {
	d, b := path.Split(cleanPath)
	return strings.TrimSuffix(d, "/"), b
}
