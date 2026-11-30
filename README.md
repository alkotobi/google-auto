# google

CLI automation for Google Search (https://www.google.com/) — no API key, no
direct HTTP calls to Google. It drives a real, persistent Chrome profile with
[go-rod], navigates the browser to `google.com/search?q=...`, then scrapes the
rendered results out of the DOM.
Go 1.27.2 + go-rod. Structure mirrors `../chatGpt_auto` and `../gemini_auto`
(same commands/layout, but the verb is `search`).

[go-rod]: https://github.com/go-rod/rod

## How it works

1. Start (or reuse) Chrome on a fixed CDP port with the profile in
   `data/google-profile`.
2. Navigate the tab to the search URL (`q`, plus `tbm`/`hl`/`gl`/`safe`/`tbs`/`start`).
3. Wait until the page is `ready` (search box present) and the result list stops
   changing.
4. Run injected JS to pull `{title, url, display_url, snippet}` out of each
   organic result block (and images for `--type images`).
5. Print JSON (default) or text.

Chrome stays running between calls; the login/consent session persists in the
profile directory.

## Build

```bash
cd /Users/merhab/dev/ai_tools/goole_automation
make build          # bin/google
make check          # gofmt + vet + tests + build
```

## First-time login / consent

Google may show a cookie-consent or "unusual traffic" screen before results.

```bash
./bin/google login                 # visible Chrome; accept consent / sign in, then wait for "ready"
./bin/google browser status        # profile path, pid, CDP port, lock state
```

The session lives in `data/google-profile`; Chrome stays running between calls.
Use `browser kill` to stop Chrome. `browser restart|reset` are available too.

## Search

```bash
./bin/google search "golang tcp server"
./bin/google search "golang tcp server" --max-results 5 --format text
./bin/google search "rust async" --lang en --country us --time week
./bin/google search "golden retriever" --type images --max-results 8
./bin/google search "openai" --type news --max-results 10 --format json --out news.json
./bin/google search "site:go.dev generics" --start 10
```

Default output is JSON:

```json
{
  "query": "golang tcp server",
  "type": "web",
  "search_url": "https://www.google.com/search?q=golang+tcp+server",
  "page_title": "golang tcp server - Google Search",
  "result_count": 5,
  "results": [
    {
      "rank": 1,
      "title": "Go by Example: TCP Server",
      "url": "https://gobyexample.com/tcp-server",
      "display_url": "https://gobyexample.com \u203a tcp-server",
      "snippet": "The net package provides the tools we need to ..."
    }
  ],
  "images": [{"url": "...", "width": 678, "height": 452, "alt": "..."}],
  "duration_ms": 4380
}
```

`--format text` prints one `#rank title`, `url`, and `snippet` block per result.

## Flags

Run `./bin/google search --help`, `./bin/google login --help`, or
`./bin/google browser --help`. Highlights:

| Flag | Meaning |
|---|---|
| `--query TEXT` | query instead of a positional argument |
| `--type TYPE` | `web` (default) · `images` · `news` · `videos` |
| `--lang CODE` | interface language (`hl`), e.g. `en` |
| `--country CODE` | country (`gl`), e.g. `us` |
| `--safe active\|off` | SafeSearch |
| `--time hour\|day\|week\|month\|year` | time filter (`tbs=qdr:*`) |
| `--start N` | pagination offset |
| `--max-results N` | cap (default 10) |
| `--format json\|text` · `--out FILE` | output |
| `--headed` / `--headless` | window visibility (default headless) |
| `--profile DIR` · `--chrome-path` · `--cdp-port N` | Chrome/profile control |
| `--timeout` · `--poll` · `--stable` · `--retry` · `--retry-delay` | timing |
| `--selector-title` · `--selector-result` · `--selector-snippet` · `--selector-cite` · `--selector-image` | DOM overrides |

## URL / redirect note

Modern Google wraps every result link as `/goto?url=<encrypted-token>`; the
real destination is **not** in the DOM. The tool recovers the best URL it can:

1. follow `/goto` server-side (fast when Google answers with a 302),
2. otherwise rebuild the URL from the visible breadcrumb (`display_url`), e.g.
   `https://gobyexample.com › tcp-server` → `https://gobyexample.com/tcp-server`.

Google rate-limits `/goto` (it often answers with a "redirecting…" wait page
instead of a 302), so a few results can end up with a partial path or a
site-root URL, and results that expose **no** visible URL (e.g. some Reddit
threads that show "9 comments · 2y ago") are omitted. Increase `--max-results`
if you need more rows. This is inherent to scraping the web UI, not something
the tool can bypass without tripping Google's bot checks.

`--type images` returns Google-hosted thumbnail URLs (`encrypted-tbn*.gstatic.com`),
which are stable and render directly.

## Markup note

Selectors are **best-effort** — Google's DOM changes often. If a run stalls or
returns nothing, tune it:

```bash
./bin/google search "hi" --headed --debug      # dumps data/debug/*.html + *.png on failure
```

Then override only the selectors that moved, e.g.
`--selector-title "#rso h3" --selector-cite "cite,.tjvcx"`.

## Exit codes

`0` success · `1` other error · `2` usage · `3` login/consent required ·
`4` blocked/rate-limited · `5` timeout.

## Notes

- This drives your **real Chrome profile**. Google's consent / reCAPTCHA /
  "unusual traffic" screens cannot be bypassed programmatically; run
  `login` (or `search --headed`) when asked, then retry.
- `data/` (profile, debug dumps) is gitignored. One Chrome profile at a time.
- No search API key and no direct scraping via HTTP — everything goes through
  the real browser session.
