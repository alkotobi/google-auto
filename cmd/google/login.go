package main

import (
	"fmt"
	"os"
	"time"

	"google-auto/internal/search"
)

const loginHelp = `google login - open Google in a visible Chrome and finish consent / sign-in

Usage:
  google login [flags]

Flags:
  --url URL            start URL (default https://www.google.com/)
  --profile DIR        Chrome profile directory (default data/google-profile)
  --chrome-path PATH   Chrome binary override
  --cdp-port N         force CDP port
  --login-timeout DUR  how long to wait for the search page (default 10m)
  --verbose            progress on stderr
`

func cmdLogin(argv []string) error {
	a, err := parseArgs(argv,
		[]string{"url", "profile", "chrome-path", "cdp-port", "login-timeout"},
		[]string{"verbose", "help"})
	if err != nil {
		return cliError("usage", "%v", err)
	}
	if a.boolFlag("help", false) {
		fmt.Print(loginHelp)
		return nil
	}
	cfg := search.DefaultConfig()
	cfg.Headless = false
	cfg.Verbose = a.boolFlag("verbose", false)
	cfg.BaseURL = a.stringFlag("url", search.DefaultURL)
	cfg.Chrome.ProfileDir = a.stringFlag("profile", "data/google-profile")
	cfg.Chrome.ChromeBin = a.stringFlag("chrome-path", "")
	if cfg.Chrome.CDPPort, err = a.intFlag("cdp-port", 0); err != nil {
		return cliError("usage", "%v", err)
	}
	if cfg.LoginTimeout, err = a.durationFlag("login-timeout", cfg.LoginTimeout); err != nil {
		return cliError("usage", "%v", err)
	}
	if err := cfg.Validate(); err != nil {
		return cliError("usage", "%v", err)
	}
	if st := cfg.Chrome.ReadState(); st != nil && st.Headless && cfg.Chrome.CdpAliveOn(st.Port, 500*time.Millisecond) {
		fmt.Fprintln(os.Stderr, "[google] restarting headless Chrome in headed mode")
		if _, _, _, err := cfg.Chrome.Stop(); err != nil {
			return cliError("browser", "%v", err)
		}
	}
	fmt.Fprintf(os.Stderr, "[google] opening %s; accept the Google consent screen / sign in if asked (timeout %s)\n", cfg.BaseURL, cfg.LoginTimeout)
	session, err := search.Attach(cfg)
	if err != nil {
		return err
	}
	if state, err := session.Page.Info(); err == nil && (state == nil || state.URL == "about:blank") {
		if err := session.Page.Navigate(cfg.BaseURL); err != nil {
			return cliError("browser", "navigate: %v", err)
		}
	}
	deadline := time.Now().Add(cfg.LoginTimeout)
	last := ""
	for {
		st, err := session.State()
		if err != nil {
			return cliError("browser", "read login state: %v", err)
		}
		if st.State == "ready" {
			fmt.Fprintf(os.Stderr, "[google] ready; profile saved at %s\n", cfg.Chrome.ProfileDir)
			return nil
		}
		if st.State != last && cfg.Verbose {
			fmt.Fprintf(os.Stderr, "[google] state=%s reason=%s\n", st.State, st.Reason)
		}
		last = st.State
		if time.Now().After(deadline) {
			session.Debug("login-timeout")
			return cliError("timeout", "Google did not become ready within %s", cfg.LoginTimeout)
		}
		time.Sleep(cfg.Poll)
	}
}
