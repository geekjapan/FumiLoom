// Package bookcss contains the original publication styles shared by HTML input and output.
package bookcss

const bookCSS = `.horizontal-tb { writing-mode: horizontal-tb; }
.vertical-rl { writing-mode: vertical-rl; text-orientation: mixed; }
span.horizontal-tb, span.vertical-rl { display: inline-block; }
.combine { text-combine-upright: all; }
.dot { text-emphasis-style: filled dot; }
.bold { font-weight: bold; }
.break-page, .break-column { break-before: page; }
.break-recto { break-before: recto; }
figure { margin: 0; }
img { max-inline-size: 100%; object-fit: contain; }
`

const advancedCSS = `.horizontal-tb { --combine-row: auto; --combine-zoom: 1; --combine-plain-zoom: 1; }
.vertical-rl { --combine-row: 1em; --combine-zoom: 0.6; --combine-plain-zoom: 0.72; }
.combine-group { display: inline-grid; writing-mode: horizontal-tb; white-space: nowrap; line-height: 1; min-width: 1em; grid-template-rows: var(--combine-row); place-items: center; vertical-align: middle; }
.combine-content { zoom: var(--combine-zoom); }
.combine-content:not(:has(ruby)) { zoom: var(--combine-plain-zoom); }
.warichu { display: inline-block; font-size: 50%; line-height: 1; vertical-align: middle; }
.kanbun { display: inline-grid; grid-template-columns: auto auto; grid-template-rows: auto auto; align-items: end; }
.kanbun-base { grid-area: 1 / 1 / 3 / 2; }
.okurigana, .kaeriten { font-size: 50%; line-height: 1; }
.okurigana { grid-area: 1 / 2; }
.kaeriten { grid-area: 2 / 2; }
.gaiji-image { vertical-align: middle; }
.gaiji-default-size { inline-size: 1em; block-size: 1em; }
`

// Publication returns the packaged stylesheet for the given annotation profile.
func Publication(advanced bool) string {
	if advanced {
		return bookCSS + advancedCSS
	}
	return bookCSS
}

// Standalone returns the complete stylesheet embedded in standalone HTML.
func Standalone(advanced bool) string {
	return Publication(advanced) + ".break-recto { break-before: page; }\n"
}
