package search

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// SearchRequest carries the query and the knobs that map onto Google search
// URL parameters.
type SearchRequest struct {
	Query     string
	Type      string // web | images | news | videos
	Lang      string // HL parameter, e.g. en
	Country   string // GL parameter, e.g. us
	Safe      string // "" (default) | active | off
	TimeRange string // "" | hour | day | week | month | year (or raw qdr:X)
	Start     int    // pagination offset
}

var typeToTBM = map[string]string{
	"web":    "",
	"images": "isch",
	"news":   "nws",
	"videos": "vid",
}

func NormalizeType(kind string) (string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		return "web", nil
	}
	if _, ok := typeToTBM[kind]; !ok {
		return "", fmt.Errorf("--type must be web, images, news, or videos")
	}
	return kind, nil
}

func normalizeTimeRange(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	switch raw {
	case "":
		return ""
	case "hour", "h":
		return "qdr:h"
	case "day", "d":
		return "qdr:d"
	case "week", "w":
		return "qdr:w"
	case "month", "m":
		return "qdr:m"
	case "year", "y":
		return "qdr:y"
	}
	if strings.HasPrefix(raw, "qdr:") {
		return raw
	}
	return raw
}

func normalizeSafe(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "default":
		return ""
	case "active", "on", "strict":
		return "active"
	case "off":
		return "off"
	}
	return raw
}

// BuildURL turns a search request into a google.com/search URL.
func BuildURL(base string, req SearchRequest) (string, error) {
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("invalid base URL %q", base)
	}
	parsed.Path = "/search"
	parsed.RawQuery = ""
	q := parsed.Query()
	q.Set("q", req.Query)
	if req.Lang != "" {
		q.Set("hl", req.Lang)
	}
	if req.Country != "" {
		q.Set("gl", req.Country)
	}
	if safe := normalizeSafe(req.Safe); safe != "" {
		q.Set("safe", safe)
	}
	if req.Start > 0 {
		q.Set("start", fmt.Sprintf("%d", req.Start))
	}
	if tbm, ok := typeToTBM[req.Type]; ok && tbm != "" {
		q.Set("tbm", tbm)
	}
	if tr := normalizeTimeRange(req.TimeRange); tr != "" {
		q.Set("tbs", tr)
	}
	parsed.RawQuery = q.Encode()
	return parsed.String(), nil
}

// Run performs a search: it navigates to the result URL, waits for the result
// list to settle, then extracts organic results (and images for --type images).
func Run(cfg Config, req SearchRequest) (*Results, error) {
	if strings.TrimSpace(req.Query) == "" {
		return nil, newError("usage", "a query is required")
	}
	kind, err := NormalizeType(req.Type)
	if err != nil {
		return nil, newError("usage", "%v", err)
	}
	req.Type = kind
	target, err := BuildURL(cfg.BaseURL, req)
	if err != nil {
		return nil, newError("usage", "%v", err)
	}
	started := time.Now()
	session, err := Open(cfg, target)
	if err != nil {
		return nil, err
	}
	if err := session.WaitResults(kind); err != nil {
		return nil, err
	}
	results, err := session.Extract(req, target)
	if err != nil {
		return nil, err
	}
	results.DurationMS = time.Since(started).Milliseconds()
	return results, nil
}

type resultSnapshot struct {
	Count     int  `json:"count"`
	Images    int  `json:"images"`
	NoResults bool `json:"noResults"`
}

func (s *Session) snapshot(kind string) (resultSnapshot, error) {
	js := `(args) => {
      const visible = (el) => {
        if (!el) return false;
        const r = el.getBoundingClientRect();
        const st = getComputedStyle(el);
        return r.width > 0 && r.height > 0 && st.visibility !== "hidden" && st.display !== "none";
      };
      const seen = new Set();
      let count = 0;
      for (const sel of args.title) {
        let found = [];
        try { found = document.querySelectorAll(sel); } catch (e) {}
        for (const el of found) {
          if (seen.has(el)) continue;
          seen.add(el);
          if (visible(el)) count++;
        }
      }
      let images = 0;
      if (args.images) {
        const seenI = new Set();
        for (const sel of args.image) {
          let found = [];
          try { found = document.querySelectorAll(sel); } catch (e) {}
          for (const el of found) {
            if (seenI.has(el)) continue;
            seenI.add(el);
            const src = el.currentSrc || el.src || "";
            if (src && !src.startsWith("data:")) images++;
          }
        }
      }
      const body = (document.body && document.body.innerText || "").toLowerCase();
      const noResults = /did not match any documents|no results found for|your search - .* - did not match|did not match any pages|there are no results/i.test(body);
      return {count: count, images: images, noResults: noResults};
    }`
	var out resultSnapshot
	err := evalValue(s.Page, js, &out, map[string]any{
		"title":  s.Config.Selectors.Title,
		"image":  s.Config.Selectors.Image,
		"images": kind == "images",
	})
	return out, err
}

func (s *Session) WaitResults(kind string) error {
	deadline := time.Now().Add(s.Config.Timeout)
	last := -1
	var stableSince time.Time
	for {
		snap, err := s.snapshot(kind)
		if err != nil {
			return newError("browser", "read results: %v", err)
		}
		if st, serr := s.State(); serr == nil {
			switch st.State {
			case "consent", "login", "blocked", "limit", "error":
				return newError(st.State, "%s while waiting for results (url %s); run `google login --headed` if needed", st.Reason, st.URL)
			}
		}
		count := snap.Count
		if kind == "images" {
			count = snap.Images
		}
		ready := count > 0 || snap.NoResults
		if !ready || count != last {
			stableSince = time.Time{}
		} else if stableSince.IsZero() {
			stableSince = time.Now()
		}
		if s.Config.Verbose {
			s.Logf("results count=%d images=%d no_results=%v ready=%v", snap.Count, snap.Images, snap.NoResults, ready)
		}
		if ready && !stableSince.IsZero() && time.Since(stableSince) >= s.Config.Stable {
			s.Logf("results settled count=%d images=%d no_results=%v", snap.Count, snap.Images, snap.NoResults)
			return nil
		}
		last = count
		if time.Now().After(deadline) {
			if ready {
				s.Logf("results still changing at timeout; extracting count=%d images=%d", snap.Count, snap.Images)
				return nil
			}
			s.Debug("results-timeout")
			return newError("timeout", "search results did not appear within %s", s.Config.Timeout)
		}
		time.Sleep(s.Config.Poll)
	}
}
