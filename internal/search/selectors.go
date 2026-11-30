package search

// Selectors are best-effort defaults for google.com search results. Google's
// markup changes often; every group is overridable via --selector-*. Tune them
// by running `google search "hi" --headed --debug` and reading data/debug/*.html.
type Selectors struct {
	Title   []string
	Result  []string
	Snippet []string
	Cite    []string
	Image   []string
}

func DefaultSelectors() Selectors {
	return Selectors{
		// Organic result titles. #rso/#search/#center_col cover the current
		// web layout; the role/class selectors cover the news tab.
		Title: []string{
			"#rso h3",
			"#search h3",
			"#center_col h3",
			"div.g h3",
			"div[role='heading']",
			"div.n0jPhd",
			"h3",
		},
		// Result block containers used to scope snippet/link lookups.
		Result: []string{
			"div.g",
			"div.MjjYud",
			"div[data-hveid]",
			"div.SoaBEf",
			"g-card",
			"div.dbsr",
		},
		// Snippet text containers.
		Snippet: []string{
			"div.VwiC3b",
			".VwiC3b",
			"div[data-sncf]",
			".IsZvec",
			".lyLwlc",
			".aCOpRe",
			".GI74Re",
		},
		// Displayed (green) URL line.
		Cite: []string{
			"cite",
			"div.yuRUbf cite",
			".tjvcx",
		},
		// Image-tab results.
		Image: []string{
			"img.rg_i",
			"#search img",
			"#rso img",
			"img[src^='http']",
		},
	}
}

func (s *Selectors) Override(name, value string) bool {
	parts := splitList(value)
	if len(parts) == 0 {
		return false
	}
	switch name {
	case "title":
		s.Title = parts
	case "result":
		s.Result = parts
	case "snippet":
		s.Snippet = parts
	case "cite":
		s.Cite = parts
	case "image":
		s.Image = parts
	default:
		return false
	}
	return true
}

func splitList(value string) []string {
	var out []string
	for _, part := range splitComma(value) {
		if p := trimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && isSpace(s[start]) {
		start++
	}
	for end > start && isSpace(s[end-1]) {
		end--
	}
	return s[start:end]
}

func splitComma(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}
