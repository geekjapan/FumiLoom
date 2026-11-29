package document

import (
	"net/url"
	"strings"
	"unicode"
)

// ValidLink accepts passive web URLs, fragments and local relative references.
func ValidLink(href string) bool {
	if href == "" || len(href) > 4096 || !validText(href) ||
		strings.ContainsAny(href, `\<>"`) || strings.IndexFunc(href, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return false
	}
	u, err := url.Parse(href)
	if err != nil {
		return false
	}
	// Escaped ASCII punctuation can change how a second URL parser sees the scheme or path.
	for i := 0; i < len(href); i++ {
		if href[i] != '%' {
			continue
		}
		if i+3 > len(href) {
			return false
		}
		octet, err := url.PathUnescape(href[i : i+3])
		if err != nil || (octet[0] < 128 && octet != " ") {
			return false
		}
		i += 2
	}
	decoded, err := url.PathUnescape(href)
	if err != nil || !validText(decoded) || strings.IndexFunc(decoded, unicode.IsControl) >= 0 {
		return false
	}
	if u.Scheme != "" {
		return (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
	}
	if strings.HasPrefix(href, "/") || u.Host != "" || u.User != nil || strings.Contains(u.Path, ":") {
		return false
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part == ".." {
			return false
		}
	}
	return true
}
