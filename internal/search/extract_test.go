package search

import (
	"net/url"
	"testing"
)

func TestNormalizeType(t *testing.T) {
	cases := map[string]string{"": "web", "web": "web", "images": "images", "NEWS": "news", "videos": "videos"}
	for in, want := range cases {
		got, err := NormalizeType(in)
		if err != nil || got != want {
			t.Errorf("NormalizeType(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := NormalizeType("shopping"); err == nil {
		t.Error("NormalizeType(shopping) should fail")
	}
}

func TestNormalizeTimeRange(t *testing.T) {
	cases := map[string]string{
		"": "", "day": "qdr:d", "D": "qdr:d", "week": "qdr:w",
		"month": "qdr:m", "year": "qdr:y", "hour": "qdr:h", "qdr:d": "qdr:d",
	}
	for in, want := range cases {
		if got := normalizeTimeRange(in); got != want {
			t.Errorf("normalizeTimeRange(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildURL(t *testing.T) {
	raw, err := BuildURL("https://www.google.com/", SearchRequest{
		Query: "golang tcp", Type: "images", Lang: "en", Country: "us",
		Safe: "off", TimeRange: "week", Start: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/search" {
		t.Errorf("path = %q, want /search", parsed.Path)
	}
	q := parsed.Query()
	for key, want := range map[string]string{
		"q": "golang tcp", "hl": "en", "gl": "us", "safe": "off",
		"tbs": "qdr:w", "start": "10", "tbm": "isch",
	} {
		if got := q.Get(key); got != want {
			t.Errorf("query %s = %q, want %q", key, got, want)
		}
	}
}

func TestUnwrapURL(t *testing.T) {
	cases := map[string]string{
		"https://www.google.com/url?q=https%3A%2F%2Fexample.com%2Fpage&sa=U": "https://example.com/page",
		"https://www.google.com/url?url=https://foo.test/x":                  "https://foo.test/x",
		"https://example.com/page":                                           "https://example.com/page",
		"https://www.google.com/amp/s/example.com/story":                     "https://example.com/story",
	}
	for in, want := range cases {
		if got := UnwrapURL(in); got != want {
			t.Errorf("UnwrapURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsInternalGoogle(t *testing.T) {
	if !isInternalGoogle("https://www.google.com/search?q=x") {
		t.Error("google search link should be internal")
	}
	if isInternalGoogle("https://example.com/x") {
		t.Error("example.com should not be internal")
	}
}

func TestIsGoogleRedirect(t *testing.T) {
	data := map[string]bool{
		"https://www.google.com/goto?url=abc":         true,
		"https://www.google.com/url?q=https://x.test": true,
		"https://example.com/url?q=x":                 false,
		"https://www.google.com/search?q=x":           false,
	}
	for in, want := range data {
		if got := isGoogleRedirect(in); got != want {
			t.Errorf("isGoogleRedirect(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestURLFromCite(t *testing.T) {
	cases := map[string]string{
		"https://pkg.go.dev \u203a net":               "https://pkg.go.dev/net",
		"gobyexample.com \u203a tcp-server":           "https://gobyexample.com/tcp-server",
		"https://dev.to \u203a post \u203a hello":     "https://dev.to/post/hello",
		"https://codereader37.tistory.com \u203a ...": "https://codereader37.tistory.com",
		"": "",
	}
	for in, want := range cases {
		if got := URLFromCite(in); got != want {
			t.Errorf("URLFromCite(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanSnippet(t *testing.T) {
	if got := CleanSnippet("  a\n\tb   c "); got != "a b c" {
		t.Errorf("CleanSnippet = %q", got)
	}
}
