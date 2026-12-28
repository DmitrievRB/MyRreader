package fonts

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"MyRreader/internal/fsutil"
	"MyRreader/internal/models"
)

var allowedExts = map[string]string{
	".ttf":   "truetype",
	".otf":   "opentype",
	".woff2": "woff2",
}

// ListFonts scans fontsDir for .ttf, .otf, and .woff2 files and returns FontInfo entries.
func ListFonts(fontsDir string) ([]models.FontInfo, error) {
	entries, err := os.ReadDir(fontsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []models.FontInfo{}, nil
		}
		return nil, err
	}

	result := make([]models.FontInfo, 0)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		cssFormat, ok := allowedExts[ext]
		if !ok {
			continue
		}
		base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		family := "Custom_" + sanitizeFamilyName(base)
		result = append(result, models.FontInfo{
			Name:     base,
			Family:   family,
			FileName: e.Name(),
			URL:      "/fonts/" + url.PathEscape(e.Name()),
			Format:   cssFormat,
		})
	}

	sort.Slice(result, func(i, j int) bool {
		return strings.ToLower(result[i].Name) < strings.ToLower(result[j].Name)
	})
	return result, nil
}

// ImportFont copies a .ttf, .otf, or .woff2 file into fontsDir and returns its FontInfo.
func ImportFont(srcPath, fontsDir string) (*models.FontInfo, error) {
	ext := strings.ToLower(filepath.Ext(srcPath))
	cssFormat, ok := allowedExts[ext]
	if !ok {
		return nil, fmt.Errorf("unsupported font format %q (allowed: .ttf, .otf, .woff2)", ext)
	}

	if err := os.MkdirAll(fontsDir, 0o755); err != nil {
		return nil, err
	}

	fileName := filepath.Base(srcPath)
	dstPath := filepath.Join(fontsDir, fileName)

	if err := fsutil.CopyFileAtomic(srcPath, dstPath); err != nil {
		return nil, err
	}

	base := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	return &models.FontInfo{
		Name:     base,
		Family:   "Custom_" + sanitizeFamilyName(base),
		FileName: fileName,
		URL:      "/fonts/" + url.PathEscape(fileName),
		Format:   cssFormat,
	}, nil
}

func sanitizeFamilyName(name string) string {
	var sb strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			sb.WriteRune(r)
		} else {
			sb.WriteRune('_')
		}
	}
	if sb.Len() == 0 {
		return "Font"
	}
	return sb.String()
}
