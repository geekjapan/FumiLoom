package document

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"strings"
	"unicode"
)

const (
	MaxResources          = 128
	MaxResourceBytes      = 8 << 20
	MaxTotalResourceBytes = 32 << 20
	MaxImagePixels        = 8 << 20
	MaxImageDimension     = 8192
)

// ResourceID identifies a source-relative path without exposing it in output filenames.
func ResourceID(path string) string {
	return fmt.Sprintf("img-%x", sha256.Sum256([]byte(path)))
}

// ValidateResourcePath accepts portable, slash-separated relative filenames.
func ValidateResourcePath(path string) error {
	if len(path) > 4096 || !fs.ValidPath(path) || path == "." || !validText(path) ||
		strings.ContainsAny(path, `\:%?#<>"|*`) || strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return fmt.Errorf("%w: unsafe resource path", ErrInvalid)
	}
	for part := range strings.SplitSeq(path, "/") {
		if len(part) > 255 || strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") {
			return fmt.Errorf("%w: unsafe resource filename", ErrInvalid)
		}
		base, _, _ := strings.Cut(part, ".")
		base = strings.ToUpper(strings.TrimRight(base, " "))
		switch base {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
			return fmt.Errorf("%w: reserved resource filename", ErrInvalid)
		}
		for _, prefix := range []string{"COM", "LPT"} {
			suffix, ok := strings.CutPrefix(base, prefix)
			if ok {
				switch suffix {
				case "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³":
					return fmt.Errorf("%w: reserved resource filename", ErrInvalid)
				}
			}
		}
	}
	return nil
}

func validDimensions(width, height int) bool {
	return width > 0 && height > 0 && width <= MaxImageDimension && height <= MaxImageDimension && width*height <= MaxImagePixels
}

func validateResources(resources []Resource, m4 bool) (map[string]bool, error) {
	if len(resources) > MaxResources {
		return nil, fmt.Errorf("%w: resource count", ErrInvalid)
	}
	ids := make(map[string]bool, len(resources))
	total := 0
	for _, r := range resources {
		if err := ValidateResourcePath(r.Path); err != nil {
			return nil, err
		}
		if r.ID != ResourceID(r.Path) || ids[r.ID] {
			return nil, fmt.Errorf("%w: resource ID", ErrInvalid)
		}
		ids[r.ID] = true
		if r.Data != nil {
			if len(r.Data) == 0 || len(r.Data) > MaxResourceBytes || len(r.Data) > MaxTotalResourceBytes-total {
				return nil, fmt.Errorf("%w: resource bytes", ErrInvalid)
			}
			total += len(r.Data)
		}
		if r.MediaType == "" && r.SHA256 == "" && r.Width == 0 && r.Height == 0 && (r.Data == nil || m4) {
			continue
		}
		if (r.MediaType != "image/png" && r.MediaType != "image/jpeg") || !validDimensions(r.Width, r.Height) ||
			len(r.SHA256) != 64 || strings.Trim(r.SHA256, "0123456789abcdef") != "" {
			return nil, fmt.Errorf("%w: resource descriptor", ErrInvalid)
		}
		if r.Data != nil && fmt.Sprintf("%x", sha256.Sum256(r.Data)) != r.SHA256 {
			return nil, fmt.Errorf("%w: resource bytes", ErrInvalid)
		}
	}
	return ids, nil
}
