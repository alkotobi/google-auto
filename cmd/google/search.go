package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"google-auto/internal/search"
)

const searchHelp = `google search - run a Google search and extract the results

Usage:
  google search "query" [flags]

Session/browser flags:
  --url URL              base URL (default https://www.google.com/)
  --profile DIR          Chrome profile directory (default data/google-profile)
  --chrome-path PATH     Chrome binary override
  --cdp-port N           force CDP port (default: reuse state or first free in 9400-9460)
  --headed               show the Chrome window (default: headless)
  --headless             force headless Chrome

Query flags:
  --query TEXT           query instead of a positional argument
  --type TYPE            web|images|news|videos (default web)
  --lang CODE            interface language, hl (e.g. en)
  --country CODE         country, gl (e.g. us)
  --safe MODE            active|off (default Google default)
  --time RANGE           hour|day|week|month|year (or raw qdr:X)
  --start N              result offset for pagination (default 0)
  --max-results N        max results to return (default 10)

Timing flags:
  --timeout DURATION     overall wait (default 45s)
  --poll DURATION        polling interval (default 300ms)
  --stable DURATION      results must stay unchanged this long (default 700ms)
  --retry N              retries on timeout (default 1)
  --retry-delay DURATION delay between retries (default 2s)

Output/debug flags:
  --format text|json     stdout format (default json)
  --out FILE             write result to file instead of stdout
  --verbose              progress on stderr
  --debug                dump HTML + screenshot to data/debug on failure
  --selector-title CSS       comma-separated result title selectors
  --selector-result CSS      comma-separated result block selectors
  --selector-snippet CSS     comma-separated snippet selectors
  --selector-cite CSS        comma-separated displayed-URL selectors
  --selector-image CSS       comma-separated image selectors (for --type images)
`

var searchValueFlags = []string{
	"url", "profile", "chrome-path", "cdp-port", "query", "type", "lang", "country",
	"safe", "time", "start", "max-results", "timeout", "poll", "stable", "retry",
	"retry-delay", "format", "out",
	"selector-title", "selector-result", "selector-snippet",
	"selector-cite", "selector-image",
}

var searchBoolFlags = []string{"headed", "headless", "verbose", "debug", "help"}

func cmdSearch(argv []string) error {
	a, err := parseArgs(argv, searchValueFlags, searchBoolFlags)
	if err != nil {
		return cliError("usage", "%v", err)
	}
	if a.boolFlag("help", false) {
		fmt.Print(searchHelp)
		return nil
	}
	query := strings.TrimSpace(a.stringFlag("query", strings.Join(a.positional, " ")))
	if query == "" {
		return cliError("usage", "a query is required (positional or --query)")
	}
	format := a.stringFlag("format", "json")
	if format != "json" && format != "text" {
		return cliError("usage", "--format must be json or text")
	}
	kind, err := search.NormalizeType(a.stringFlag("type", "web"))
	if err != nil {
		return cliError("usage", "%v", err)
	}
	cfg := search.DefaultConfig()
	cfg.Headless = !a.boolFlag("headed", false)
	if a.boolFlag("headless", false) {
		cfg.Headless = true
	}
	cfg.Debug = a.boolFlag("debug", false)
	cfg.Verbose = a.boolFlag("verbose", false)
	cfg.BaseURL = a.stringFlag("url", search.DefaultURL)
	cfg.Selectors = search.DefaultSelectors()
	overrides := map[string]string{
		"title":   a.stringFlag("selector-title", ""),
		"result":  a.stringFlag("selector-result", ""),
		"snippet": a.stringFlag("selector-snippet", ""),
		"cite":    a.stringFlag("selector-cite", ""),
		"image":   a.stringFlag("selector-image", ""),
	}
	for name, value := range overrides {
		if value != "" {
			_ = cfg.Selectors.Override(name, value)
		}
	}
	if cfg.Chrome.CDPPort, err = a.intFlag("cdp-port", 0); err != nil {
		return cliError("usage", "%v", err)
	}
	cfg.Chrome.ProfileDir = a.stringFlag("profile", "data/google-profile")
	cfg.Chrome.ChromeBin = a.stringFlag("chrome-path", "")
	if cfg.Timeout, err = a.durationFlag("timeout", cfg.Timeout); err != nil {
		return cliError("usage", "%v", err)
	}
	if cfg.Poll, err = a.durationFlag("poll", cfg.Poll); err != nil {
		return cliError("usage", "%v", err)
	}
	if cfg.Stable, err = a.durationFlag("stable", cfg.Stable); err != nil {
		return cliError("usage", "%v", err)
	}
	if cfg.Retry, err = a.intFlag("retry", cfg.Retry); err != nil {
		return cliError("usage", "%v", err)
	}
	if cfg.RetryDelay, err = a.durationFlag("retry-delay", cfg.RetryDelay); err != nil {
		return cliError("usage", "%v", err)
	}
	if cfg.MaxResults, err = a.intFlag("max-results", cfg.MaxResults); err != nil {
		return cliError("usage", "%v", err)
	}
	if err := cfg.Validate(); err != nil {
		return cliError("usage", "%v", err)
	}
	req := search.SearchRequest{
		Query:     query,
		Type:      kind,
		Lang:      a.stringFlag("lang", ""),
		Country:   a.stringFlag("country", ""),
		Safe:      a.stringFlag("safe", ""),
		TimeRange: a.stringFlag("time", ""),
	}
	if req.Start, err = a.intFlag("start", 0); err != nil {
		return cliError("usage", "%v", err)
	}
	var lastErr error
	for attempt := 0; attempt <= cfg.Retry; attempt++ {
		if attempt > 0 {
			fmt.Fprintf(os.Stderr, "[google] retry %d/%d after %s\n", attempt, cfg.Retry, cfg.RetryDelay)
			time.Sleep(cfg.RetryDelay)
		}
		results, err := search.Run(cfg, req)
		if err == nil {
			return writeResults(results, format, a.stringFlag("out", ""))
		}
		lastErr = err
		var ce *search.Error
		if !asError(err, &ce) || ce.Kind != "timeout" {
			break
		}
	}
	return lastErr
}

func writeResults(results *search.Results, format, out string) error {
	var writer *os.File = os.Stdout
	if out != "" {
		file, err := os.Create(out)
		if err != nil {
			return cliError("io", "create --out file: %v", err)
		}
		defer file.Close()
		writer = file
	}
	if format == "json" {
		encoder := json.NewEncoder(writer)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(results); err != nil {
			return cliError("io", "write JSON: %v", err)
		}
		return nil
	}
	if results.ResultCount == 0 {
		fmt.Fprintln(writer, "No results.")
	}
	for _, r := range results.Results {
		fmt.Fprintf(writer, "%d. %s\n   %s\n", r.Rank, r.Title, r.URL)
		if r.Snippet != "" {
			fmt.Fprintf(writer, "   %s\n", r.Snippet)
		}
	}
	for _, img := range results.Images {
		fmt.Fprintf(writer, "image: %s\n", img.URL)
	}
	return nil
}

func cliError(kind, format string, args ...any) error {
	return &search.Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

func asError(err error, target **search.Error) bool {
	for err != nil {
		if ce, ok := err.(*search.Error); ok {
			*target = ce
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}
