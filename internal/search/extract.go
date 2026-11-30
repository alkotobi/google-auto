package search

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Result is one organic search result.
type Result struct {
	Rank       int    `json:"rank"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	DisplayURL string `json:"display_url,omitempty"`
	Snippet    string `json:"snippet,omitempty"`
}

// Image is one image-tab result.
type Image struct {
	URL    string `json:"url"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Alt    string `json:"alt,omitempty"`
}

// Results is the full answer for a search.
type Results struct {
	Query       string   `json:"query"`
	Type        string   `json:"type"`
	SearchURL   string   `json:"search_url"`
	PageTitle   string   `json:"page_title,omitempty"`
	ResultCount int      `json:"result_count"`
	Results     []Result `json:"results"`
	Images      []Image  `json:"images,omitempty"`
	DurationMS  int64    `json:"duration_ms"`
}

type rawResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
	Cite    string `json:"cite"`
}

type rawBlock struct {
	Results []rawResult `json:"results"`
	Images  []Image     `json:"images"`
	URL     string      `json:"url"`
	Title   string      `json:"title"`
}

const extractJS = `(args) => {
  const clean = (s) => (s || "").replace(/\s+/g, " ").trim();
  const abs = (h) => { if (!h) return ""; try { return new URL(h, location.origin).href; } catch (e) { return h; } };
  const one = (root, sels) => {
    for (const s of sels) { let el = null; try { el = root.querySelector(s); } catch (e) {} if (el) return el; }
    return null;
  };
  const all = (root, sels) => {
    const out = []; const seen = new Set();
    for (const s of sels) {
      let found = []; try { found = root.querySelectorAll(s); } catch (e) {}
      for (const el of found) { if (seen.has(el)) continue; seen.add(el); out.push(el); }
    }
    return out;
  };
  const looksURL = (t) => {
    if (!t) return false;
    if (/^https?:\/\//i.test(t)) return true;
    return /^[a-z0-9][a-z0-9.-]*\.[a-z]{2,}(\s|\u203a|\/|$)/i.test(t);
  };

  const results = [];
  const seenKeys = new Set();
  for (const h3 of all(document, args.title)) {
    if (results.length >= args.limit) break;
    const title = clean(h3.innerText);
    if (!title) continue;
    let block = null;
    for (const s of args.result) { try { block = h3.closest(s); } catch (e) {} if (block) break; }
    if (!block) block = h3.closest("div[jscontroller]") || h3.parentElement;
    const anchor = h3.closest("a");
    if (!anchor) continue;
    let href = abs(anchor.getAttribute("href"));
    if (!href && block) { const a = block.querySelector("a[href]"); if (a) href = abs(a.getAttribute("href")); }
    if (!href) continue;
    let snippet = "";
    if (block) {
      const snipEl = one(block, args.snippet);
      if (snipEl) snippet = clean(snipEl.innerText);
      if (!snippet) {
        const txt = clean(block.innerText);
        if (txt.length > title.length) snippet = txt.replace(title, "").trim().slice(0, 400);
      }
    }
    let cite = "";
    if (block) {
      for (const el of all(block, args.cite)) {
        const t = clean(el.innerText);
        if (looksURL(t)) { cite = t; break; }
      }
    }
    const key = href + "|" + title;
    if (seenKeys.has(key)) continue;
    seenKeys.add(key);
    results.push({title: title, url: href, snippet: snippet, cite: cite});
  }

  const images = [];
  if (args.images) {
    const seenI = new Set();
    for (const img of all(document, args.image)) {
      let src = img.currentSrc || img.src || "";
      if (!src || src.startsWith("data:image/svg")) continue;
      const w = img.naturalWidth || 0, h = img.naturalHeight || 0;
      if (w && w < 64) continue;
      if (h && h < 64) continue;
      const link = img.closest("a");
      const href = link ? (link.getAttribute("href") || "") : "";
      const m = href.match(/[?&]imgurl=([^&]+)/);
      if (m) { try { src = decodeURIComponent(m[1]); } catch (e) {} }
      if (seenI.has(src)) continue;
      seenI.add(src);
      images.push({url: src, width: w, height: h, alt: img.getAttribute("alt") || ""});
      if (images.length >= args.limit) break;
    }
  }
  return {results: results, images: images, url: location.href, title: document.title};
}`

type candidate struct {
	title    string
	snippet  string
	cite     string
	direct   string
	redirect string
}

func (s *Session) Extract(req SearchRequest, target string) (*Results, error) {
	args := map[string]any{
		"title":   s.Config.Selectors.Title,
		"result":  s.Config.Selectors.Result,
		"snippet": s.Config.Selectors.Snippet,
		"cite":    s.Config.Selectors.Cite,
		"image":   s.Config.Selectors.Image,
		"limit":   s.Config.MaxResults,
		"images":  req.Type == "images",
	}
	var raw rawBlock
	if err := evalValue(s.Page, extractJS, &raw, args); err != nil {
		s.Debug("extract-failed")
		return nil, newError("browser", "extract results: %v", err)
	}

	cands := make([]candidate, 0, len(raw.Results))
	var toResolve []string
	var resolveAt []int
	for _, r := range raw.Results {
		title := strings.TrimSpace(r.Title)
		if title == "" {
			continue
		}
		c := candidate{title: title, snippet: CleanSnippet(r.Snippet), cite: strings.TrimSpace(r.Cite)}
		if link := UnwrapURL(r.URL); link != r.URL {
			c.direct = link
		} else if isGoogleRedirect(r.URL) {
			c.redirect = r.URL
			resolveAt = append(resolveAt, len(cands))
			toResolve = append(toResolve, r.URL)
		} else {
			c.direct = r.URL
		}
		cands = append(cands, c)
	}
	resolved := make(map[int]string, len(toResolve))
	if len(toResolve) > 0 {
		links := resolveRedirects(toResolve)
		for i, idx := range resolveAt {
			resolved[idx] = links[i]
		}
	}

	out := &Results{
		Query:     req.Query,
		Type:      req.Type,
		SearchURL: target,
		PageTitle: raw.Title,
		Results:   []Result{},
	}
	seen := map[string]bool{}
	for i, c := range cands {
		link := c.direct
		if link == "" {
			link = resolved[i]
		}
		if link == "" {
			link = URLFromCite(c.cite)
		}
		link = strings.TrimSpace(link)
		if link == "" || seen[link] || isInternalGoogle(link) {
			continue
		}
		seen[link] = true
		out.Results = append(out.Results, Result{
			Rank:       len(out.Results) + 1,
			Title:      c.title,
			URL:        link,
			DisplayURL: c.cite,
			Snippet:    c.snippet,
		})
		if len(out.Results) >= s.Config.MaxResults {
			break
		}
	}
	if req.Type == "images" {
		imgSeen := map[string]bool{}
		for _, img := range raw.Images {
			if img.URL == "" || imgSeen[img.URL] {
				continue
			}
			imgSeen[img.URL] = true
			out.Images = append(out.Images, img)
			if len(out.Images) >= s.Config.MaxResults {
				break
			}
		}
	}
	out.ResultCount = len(out.Results)
	s.Logf("extracted results=%d images=%d resolved=%d", out.ResultCount, len(out.Images), len(resolved))
	return out, nil
}

func resolveRedirects(urls []string) []string {
	out := make([]string, len(urls))
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	for i, raw := range urls {
		out[i] = resolveOne(client, raw)
		time.Sleep(40 * time.Millisecond)
	}
	return out
}

func resolveOne(client *http.Client, raw string) string {
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	location := resp.Header.Get("Location")
	if location == "" {
		return ""
	}
	base, err := url.Parse(raw)
	if err != nil {
		return location
	}
	ref, err := url.Parse(location)
	if err != nil {
		return location
	}
	return base.ResolveReference(ref).String()
}

// UnwrapURL resolves classic Google redirect links into the destination URL.
func UnwrapURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "www.google.com" || host == "google.com" {
		if parsed.Path == "/url" || parsed.Path == "/interstitial" {
			q := parsed.Query()
			if v := q.Get("q"); v != "" {
				return v
			}
			if v := q.Get("url"); v != "" {
				return v
			}
		}
		if strings.HasPrefix(parsed.Path, "/amp/s/") {
			return "https://" + strings.TrimPrefix(parsed.Path, "/amp/s/") + ampQuery(parsed)
		}
	}
	return raw
}

func ampQuery(parsed *url.URL) string {
	if parsed.RawQuery == "" {
		return ""
	}
	return "?" + parsed.RawQuery
}

func isGoogleRedirect(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "www.google.com" && host != "google.com" {
		return false
	}
	switch parsed.Path {
	case "/goto", "/url", "/interstitial":
		return true
	}
	return false
}

func isInternalGoogle(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "www.google.com", "google.com", "accounts.google.com", "support.google.com", "policies.google.com":
		return true
	}
	return false
}

// URLFromCite reconstructs a destination URL from the visible result breadcrumb,
// e.g. "https://pkg.go.dev › net" -> "https://pkg.go.dev/net". Google truncates
// long breadcrumbs with "...", so those collapse back to the site root.
func URLFromCite(cite string) string {
	cite = strings.TrimSpace(cite)
	if cite == "" {
		return ""
	}
	cite = strings.ReplaceAll(cite, " \u203a ", "/")
	cite = strings.ReplaceAll(cite, "\u203a", "/")
	cite = strings.Join(strings.Fields(cite), "")
	if idx := strings.Index(cite, "/..."); idx >= 0 {
		cite = cite[:idx]
	}
	if idx := strings.Index(cite, "..."); idx >= 0 {
		cite = cite[:idx]
	}
	cite = strings.TrimSuffix(cite, "/")
	if cite == "" {
		return ""
	}
	if !strings.HasPrefix(cite, "http://") && !strings.HasPrefix(cite, "https://") {
		cite = "https://" + cite
	}
	return cite
}

// CleanSnippet collapses whitespace in a result snippet.
func CleanSnippet(raw string) string {
	return strings.Join(strings.Fields(raw), " ")
}
