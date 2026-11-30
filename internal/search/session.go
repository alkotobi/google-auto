package search

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"google-auto/internal/chrome"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

const DefaultURL = "https://www.google.com/"

type Config struct {
	Chrome       chrome.Options
	Selectors    Selectors
	BaseURL      string
	Headless     bool
	LoginTimeout time.Duration
	Timeout      time.Duration
	Poll         time.Duration
	Stable       time.Duration
	Retry        int
	RetryDelay   time.Duration
	MaxResults   int
	Debug        bool
	Verbose      bool
	LogFile      string
}

func DefaultConfig() Config {
	return Config{
		Selectors:    DefaultSelectors(),
		BaseURL:      DefaultURL,
		LoginTimeout: 10 * time.Minute,
		Timeout:      45 * time.Second,
		Poll:         300 * time.Millisecond,
		Stable:       700 * time.Millisecond,
		Retry:        1,
		RetryDelay:   2 * time.Second,
		MaxResults:   10,
	}
}

func (c *Config) Validate() error {
	parsed, err := url.Parse(c.BaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("--url must be an http(s) URL")
	}
	if c.Poll <= 0 {
		return fmt.Errorf("--poll must be positive")
	}
	if c.Stable < 0 {
		return fmt.Errorf("--stable cannot be negative")
	}
	if c.Timeout <= 0 {
		return fmt.Errorf("--timeout must be positive")
	}
	if c.LoginTimeout <= 0 {
		return fmt.Errorf("--login-timeout must be positive")
	}
	if c.MaxResults <= 0 {
		return fmt.Errorf("--max-results must be positive")
	}
	return nil
}

type Error struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

func newError(kind, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

type PageState struct {
	State  string `json:"state"`
	URL    string `json:"url"`
	Reason string `json:"reason,omitempty"`
}

type Session struct {
	Browser *rod.Browser
	Page    *rod.Page
	Config  Config
}

func (s *Session) Logf(format string, args ...any) {
	line := fmt.Sprintf("[google %s] "+format+"\n", append([]any{time.Now().Format("15:04:05.000")}, args...)...)
	if s.Config.Verbose {
		_, _ = fmt.Fprint(os.Stderr, line)
	}
	if s.Config.LogFile != "" {
		if file, err := os.OpenFile(s.Config.LogFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			_, _ = file.WriteString(line)
			_ = file.Close()
		}
	}
}

func Open(cfg Config, target string) (*Session, error) {
	s, err := Attach(cfg)
	if err != nil {
		return nil, err
	}
	s.Logf("open target=%s", target)
	if target != "" {
		if err := s.Page.Navigate(target); err != nil {
			s.Logf("navigate error: %v", err)
			return nil, newError("browser", "navigate to %s: %v", target, err)
		}
		s.Logf("navigated")
	}
	if err := s.WaitReady(cfg.Timeout); err != nil {
		s.Logf("ready failed: %v", err)
		s.Debug("ready-failed")
		return nil, err
	}
	if info, err := s.Page.Info(); err == nil && info != nil {
		s.Logf("ready url=%s", info.URL)
	} else {
		s.Logf("ready (url unavailable)")
	}
	return s, nil
}

func Attach(cfg Config) (*Session, error) {
	cfg.Chrome.Normalize()
	if err := cfg.Validate(); err != nil {
		return nil, newError("usage", "%s", err)
	}
	alive := cfg.Chrome.CdpAlive(400 * time.Millisecond)
	if !alive {
		if _, err := cfg.Chrome.Spawn(cfg.Headless, cfg.BaseURL); err != nil {
			return nil, newError("browser", "start Chrome: %v", err)
		}
	}
	port, err := cfg.Chrome.CdpPort()
	if err != nil {
		return nil, newError("browser", "%v", err)
	}
	ws, err := cfg.Chrome.CdpWebSocketURL(port, 3*time.Second)
	if err != nil {
		return nil, newError("browser", "%v", err)
	}
	browser := rod.New().ControlURL(ws)
	if err := browser.Connect(); err != nil {
		return nil, newError("browser", "attach to Chrome: %v", err)
	}
	page, err := findPage(browser, cfg.BaseURL)
	if err != nil {
		return nil, newError("browser", "find Google tab: %v", err)
	}
	session := &Session{Browser: browser, Page: page, Config: cfg}
	if alive {
		session.Logf("attached to existing Chrome on port=%d", port)
	} else {
		session.Logf("started Chrome on port=%d headless=%v", port, cfg.Headless)
	}
	if info, err := page.Info(); err == nil && info != nil {
		session.Logf("using tab url=%s", info.URL)
	}
	return session, nil
}

func findPage(browser *rod.Browser, baseURL string) (*rod.Page, error) {
	pages, err := browser.Pages()
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	host := strings.ToLower(parsed.Hostname())
	for _, page := range pages {
		info, err := page.Info()
		if err != nil || info == nil {
			continue
		}
		if strings.Contains(strings.ToLower(info.URL), host) {
			return page, nil
		}
	}
	return browser.Page(proto.TargetCreateTarget{URL: baseURL})
}

func (s *Session) State() (PageState, error) {
	var out PageState
	err := evalValue(s.Page, stateJS(), &out)
	return out, err
}

func stateJS() string {
	return `() => {
      const url = location.href;
      const body = (document.body && document.body.innerText || "");
      const low = body.toLowerCase();
      const visible = (el) => {
        if (!el) return false;
        const r = el.getBoundingClientRect();
        const st = getComputedStyle(el);
        return r.width > 0 && r.height > 0 && st.visibility !== "hidden" && st.display !== "none";
      };
      const q = (sel) => { try { return document.querySelector(sel); } catch (e) { return null; } };
      const hasSearchBox = visible(q("textarea[name='q']")) || visible(q("input[name='q']")) ||
        visible(q("input[type='search']")) || visible(q("[role='combobox']"));
      if (/accounts\.google\.com|\/servicelogin|\/signin\b/i.test(url)) {
        return {state: "login", url: url, reason: "Google sign-in required"};
      }
      if (/\/sorry\//i.test(url) ||
          /unusual traffic|our systems have detected|are you a robot|recaptcha|verify you are not a robot|automated queries/i.test(low)) {
        return {state: "blocked", url: url, reason: "verification required"};
      }
      if (/consent\.google\.com/i.test(url) ||
          /before you continue|accept all|reject all|we use cookies and data to/i.test(low)) {
        return {state: "consent", url: url, reason: "Google consent screen"};
      }
      if (/something went wrong|temporarily unavailable|service unavailable|try again later/i.test(low) && !hasSearchBox) {
        return {state: "error", url: url, reason: "Google UI error"};
      }
      return {state: hasSearchBox ? "ready" : "loading", url: url, reason: ""};
    }`
}

func (s *Session) WaitReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	last := ""
	for {
		st, err := s.State()
		if err != nil {
			return newError("browser", "read page state: %v", err)
		}
		if st.State != last {
			s.Logf("page state=%s reason=%q url=%s", st.State, st.Reason, st.URL)
			last = st.State
		}
		switch st.State {
		case "ready":
			return nil
		case "consent", "login", "blocked", "limit", "error":
			return newError(st.State, "%s (url %s); run `google login --headed` if needed", st.Reason, st.URL)
		}
		if time.Now().After(deadline) {
			return newError("timeout", "Google did not become ready within %s (state=%s)", timeout, st.State)
		}
		time.Sleep(s.Config.Poll)
	}
}

func evalValue(page *rod.Page, js string, out any, args ...any) error {
	obj, err := page.Timeout(15*time.Second).Eval(js, args...)
	if err != nil {
		return err
	}
	if err := obj.Value.Unmarshal(out); err != nil {
		return err
	}
	return nil
}

func (s *Session) Debug(label string) {
	if !s.Config.Debug || s.Page == nil {
		return
	}
	dir := filepath.Join("data", "debug")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	stamp := time.Now().Format("20060102-150405")
	base := filepath.Join(dir, stamp+"-"+label)
	if html, err := s.Page.HTML(); err == nil {
		_ = os.WriteFile(base+".html", []byte(html), 0o644)
	}
	if shot, err := s.Page.Screenshot(false, nil); err == nil {
		_ = os.WriteFile(base+".png", shot, 0o644)
	}
	fmt.Fprintf(os.Stderr, "[google] debug: %s.html / %s.png\n", base, base)
}
