package reader

import (
	"context"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
)

type layoutChange struct {
	kind  string
	value int
	close bool
}

func (c layoutChange) apply(l *document.BlockLayout) {
	switch c.kind {
	case "字下げ":
		l.Indent = c.value
	case "地付き", "字上げ":
		l.Align, l.Raise = "end", c.value
		if c.close {
			l.Align = ""
		}
	case "横組み", "縦組み":
		l.WritingMode = "horizontal"
		if c.kind == "縦組み" {
			l.WritingMode = "vertical"
		}
		if c.close {
			l.WritingMode = ""
		}
	}
}

func dimension(kind string) int {
	switch kind {
	case "字下げ":
		return 0
	case "地付き", "字上げ":
		return 1
	default:
		return 2
	}
}

func parseLayout(name string) layoutChange {
	switch name {
	case "地付き", "横組み", "縦組み":
		return layoutChange{kind: name}
	}
	digits, ok := strings.CutSuffix(name, "字下げ")
	kind := "字下げ"
	if !ok {
		body, ok := strings.CutPrefix(name, "地から")
		if !ok {
			return layoutChange{}
		}
		digits, ok = strings.CutSuffix(body, "字上げ")
		if !ok {
			return layoutChange{}
		}
		kind = "字上げ"
	}
	if len(digits) == 0 || len(digits) > len("９９") {
		return layoutChange{}
	}
	n := 0
	for _, r := range digits {
		if r < '０' || r > '９' {
			return layoutChange{}
		}
		n = 10*n + int(r-'０')
	}
	if n == 0 {
		return layoutChange{}
	}
	return layoutChange{kind: kind, value: n}
}

func lineLayout(line string) (layoutChange, int) {
	body, ok := strings.CutPrefix(line, "［＃")
	if !ok {
		return layoutChange{}, 0
	}
	name, rest, ok := strings.Cut(body, "］")
	if !ok || rest == "" {
		return layoutChange{}, 0
	}
	change := parseLayout(name)
	if change.kind == "" || dimension(change.kind) == 2 {
		return layoutChange{}, 0
	}
	return change, len(line) - len(rest)
}

func scopeChange(line string) layoutChange {
	body, ok := strings.CutSuffix(line, "］")
	if !ok {
		return layoutChange{}
	}
	if name, ok := strings.CutPrefix(body, "［＃ここから"); ok {
		return parseLayout(name)
	}
	body, ok = strings.CutPrefix(body, "［＃ここで")
	if !ok {
		return layoutChange{}
	}
	kind, ok := strings.CutSuffix(body, "終わり")
	if !ok {
		return layoutChange{}
	}
	switch kind {
	case "字下げ", "地付き", "字上げ", "横組み", "縦組み":
		return layoutChange{kind: kind, close: true}
	}
	return layoutChange{}
}

func breakKind(line string) string {
	switch line {
	case "［＃改ページ］":
		return "page"
	case "［＃改丁］":
		return "recto"
	case "［＃改段］":
		return "column"
	}
	return ""
}

type publishingPlan struct {
	scopes map[int]layoutChange
	breaks map[int]string
}

// Commit a scope group only after all of its markers balance in source order.
func (p *parser) planPublishing(ctx context.Context, at int) (publishingPlan, error) {
	plan := publishingPlan{scopes: map[int]layoutChange{}, breaks: map[int]string{}}
	type marker struct {
		at, content int
		change      layoutChange
	}
	var group, stack []marker
	var active [3]int
	valid, content, previousBreak, pendingBreak := true, 0, -1, -1
	markers := 0
	for at < len(p.source.Text) {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		// Let the main parser diagnose its node limit at the original location.
		if markers == document.MaxNodes {
			break
		}
		end, next := lineBounds(p.source.Text, at)
		line := p.source.Text[at:end]
		change := scopeChange(line)
		switch {
		case change.kind != "":
			markers++
			m := marker{at, content, change}
			dim := dimension(change.kind)
			if !change.close {
				group = append(group, m)
				last := len(stack) - 1
				if last >= 0 && change.kind == "字下げ" && stack[last].change.kind == "字下げ" && stack[last].change.value != change.value && stack[last].content < content {
					stack[last] = m
				} else {
					valid = valid && active[dim] == 0
					stack = append(stack, m)
					active[dim]++
				}
			} else if len(stack) > 0 {
				open := stack[len(stack)-1]
				valid = valid && open.change.kind == change.kind && open.content < content
				stack = stack[:len(stack)-1]
				active[dimension(open.change.kind)]--
				group = append(group, m)
				if len(stack) == 0 {
					if valid {
						for _, m := range group {
							plan.scopes[m.at] = m.change
						}
					}
					group = group[:0]
					valid = true
				}
			}
		case breakKind(line) != "":
			markers++
			pendingBreak = -1
			if content > 0 && previousBreak != content {
				pendingBreak = at
			}
			previousBreak = content
		case strings.TrimSpace(line) != "":
			if pendingBreak >= 0 {
				e, _ := lineBounds(p.source.Text, pendingBreak)
				plan.breaks[pendingBreak] = breakKind(p.source.Text[pendingBreak:e])
				pendingBreak = -1
			}
			content++
		}
		at = next
	}
	return plan, nil
}
