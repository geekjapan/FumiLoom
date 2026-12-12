// Package format describes the conversion profiles selectable by the CLI and API.
package format

import (
	"maps"
	"slices"
)

// Support describes a feature within FumiLoom's documented format profile.
type Support string

const (
	Full        Support = "full"
	Conditional Support = "conditional"
	Fallback    Support = "fallback"
	Loss        Support = "loss"
	Unsupported Support = "unsupported"
)

// Profile describes a reader or writer. Returned profiles are caller-owned snapshots.
type Profile struct {
	ID        string             `json:"id"`
	Features  map[string]Support `json:"features"`
	Encodings []string           `json:"encodings"`
	Resources []string           `json:"resources"`
}

var features = []string{
	"paragraph", "heading", "list", "quote", "code", "rule", "emphasis", "strong",
	"link", "ruby", "gaiji", "warichu", "kanbun", "layout", "boundary", "image",
	"metadata", "unknown", "source-span", "source-entry", "image-bytes", "hard-break", "soft-break", "block-role",
}

func profile(id string, encodings, resources []string, groups map[Support][]string) Profile {
	p := Profile{id, make(map[string]Support, len(features)), encodings, resources}
	for _, feature := range features {
		p.Features[feature] = Unsupported
	}
	for status, group := range groups {
		for _, feature := range group {
			p.Features[feature] = status
		}
	}
	return p
}

var textEncodings = []string{"utf-8", "shift_jis", "cp932"}
var utf8 = []string{"utf-8"}
var noResources = []string{}
var local = []string{"explicit-resolver"}
var markup = map[Support][]string{
	Full:        {"paragraph", "heading", "list", "quote", "code", "rule", "emphasis", "strong", "metadata", "source-span", "hard-break"},
	Conditional: {"link", "ruby", "warichu", "boundary", "layout", "image", "image-bytes", "soft-break"},
	Fallback:    {"unknown"},
}
var readers = []Profile{
	profile("aozora", textEncodings, local, map[Support][]string{
		Full:        {"paragraph", "ruby", "warichu", "kanbun", "layout", "boundary", "metadata", "unknown", "source-span", "hard-break"},
		Conditional: {"heading", "gaiji", "image", "strong", "rule", "block-role"},
	}),
	profile("plaintext", textEncodings, noResources, map[Support][]string{
		Full: {"paragraph", "metadata", "source-span"},
	}),
	profile("markdown", textEncodings, local, map[Support][]string{
		Full:        {"paragraph", "heading", "list", "quote", "code", "rule", "emphasis", "strong", "metadata", "source-span", "hard-break", "soft-break"},
		Conditional: {"link", "image"},
		Fallback:    {"unknown"},
	}),
	profile("html", textEncodings, []string{"explicit-resolver", "embedded-image"}, markup),
	profile("xhtml", textEncodings, []string{"explicit-resolver", "embedded-image"}, markup),
	profile("json", utf8, local, map[Support][]string{
		Full:        {"paragraph", "heading", "list", "quote", "code", "rule", "emphasis", "strong", "link", "ruby", "gaiji", "warichu", "kanbun", "layout", "boundary", "metadata", "unknown", "source-span", "source-entry", "hard-break", "soft-break", "block-role"},
		Conditional: {"image"},
	}),
	profile("zip", textEncodings, []string{"archive-entry"}, map[Support][]string{
		Full:        {"source-entry"},
		Conditional: {"paragraph", "heading", "list", "quote", "code", "rule", "emphasis", "strong", "link", "ruby", "gaiji", "warichu", "kanbun", "layout", "boundary", "image", "metadata", "unknown", "source-span", "image-bytes", "hard-break", "soft-break", "block-role"},
	}),
	profile("cbz", []string{}, []string{"archive-entry"}, map[Support][]string{
		Full:        {"image", "source-span", "source-entry", "image-bytes"},
		Conditional: {"boundary"},
	}),
}

var rendered = map[Support][]string{
	Full:        {"paragraph", "heading", "list", "quote", "code", "rule", "emphasis", "strong", "ruby", "kanbun", "metadata", "hard-break", "soft-break"},
	Conditional: {"link", "gaiji", "warichu", "layout", "boundary", "image", "image-bytes", "block-role"},
	Fallback:    {"unknown"},
	Loss:        {"source-span", "source-entry"},
}

var writers = []Profile{
	profile("epub", utf8, []string{"packaged-image"}, rendered),
	profile("html", utf8, []string{"embedded-image"}, rendered),
	profile("json", utf8, []string{"image-descriptor"}, map[Support][]string{
		Full: {"paragraph", "heading", "list", "quote", "code", "rule", "emphasis", "strong", "link", "ruby", "gaiji", "warichu", "kanbun", "layout", "boundary", "image", "metadata", "unknown", "source-span", "source-entry", "hard-break", "soft-break", "block-role"},
		Loss: {"image-bytes"},
	}),
	profile("markdown", utf8, []string{"image-label"}, map[Support][]string{
		Full:        {"quote", "rule"},
		Conditional: {"paragraph", "heading", "metadata", "list", "code", "hard-break", "soft-break", "emphasis", "strong", "link", "layout"},
		Fallback:    {"ruby", "gaiji", "warichu", "kanbun", "boundary", "image", "unknown"},
		Loss:        {"source-span", "source-entry", "image-bytes", "block-role"},
	}),
	profile("txt", utf8, []string{"image-label"}, map[Support][]string{
		Full:        {"paragraph"},
		Conditional: {"metadata"},
		Fallback:    {"hard-break", "soft-break", "heading", "list", "quote", "code", "rule", "emphasis", "strong", "link", "ruby", "gaiji", "warichu", "kanbun", "boundary", "image", "unknown"},
		Loss:        {"layout", "source-span", "source-entry", "image-bytes", "block-role"},
	}),
}

func (p Profile) clone() Profile {
	p.Features = maps.Clone(p.Features)
	p.Encodings = slices.Clone(p.Encodings)
	p.Resources = slices.Clone(p.Resources)
	return p
}

func lookup(profiles []Profile, id string) (Profile, bool) {
	for _, p := range profiles {
		if p.ID == id {
			return p.clone(), true
		}
	}
	return Profile{}, false
}

func list(profiles []Profile) []Profile {
	out := make([]Profile, len(profiles))
	for i, p := range profiles {
		out[i] = p.clone()
	}
	return out
}

// LookupReader returns the profile selected by an exact input format ID.
func LookupReader(id string) (Profile, bool) { return lookup(readers, id) }

// LookupWriter returns the profile selected by an exact output format ID.
func LookupWriter(id string) (Profile, bool) { return lookup(writers, id) }

// Readers returns input profiles in stable presentation order.
func Readers() []Profile { return list(readers) }

// Writers returns output profiles in stable presentation order.
func Writers() []Profile { return list(writers) }
