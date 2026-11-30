package main

import (
	"encoding/json"
	"fmt"
	"os"

	"google-auto/internal/chrome"
)

const browserHelp = `google browser - manage the persistent Chrome used by google

Usage:
  google browser status|kill|restart|reset [flags]

Flags:
  --url URL          URL opened on restart (default https://www.google.com/)
  --profile DIR      Chrome profile directory (default data/google-profile)
  --chrome-path PATH Chrome binary override
  --cdp-port N       force CDP port
  --headed           restart with a visible window (default: headless)
  --yes              confirm reset (removes the whole profile directory)
`

func cmdBrowser(argv []string) error {
	if len(argv) == 0 {
		return cliError("usage", "browser needs a subcommand: status, kill, restart, reset")
	}
	sub := argv[0]
	a, err := parseArgs(argv[1:], []string{"url", "profile", "chrome-path", "cdp-port"}, []string{"headed", "yes", "help"})
	if err != nil {
		return cliError("usage", "%v", err)
	}
	if a.boolFlag("help", false) {
		fmt.Print(browserHelp)
		return nil
	}
	opts := chrome.Options{
		ProfileDir: a.stringFlag("profile", "data/google-profile"),
		ChromeBin:  a.stringFlag("chrome-path", ""),
	}
	if opts.CDPPort, err = a.intFlag("cdp-port", 0); err != nil {
		return cliError("usage", "%v", err)
	}
	opts.Normalize()
	switch sub {
	case "status":
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(opts.Status())
	case "kill":
		_, _, msg, err := opts.Stop()
		if err != nil {
			return cliError("browser", "%v", err)
		}
		fmt.Println(msg)
		return nil
	case "restart":
		if _, _, _, err := opts.Stop(); err != nil {
			return cliError("browser", "%v", err)
		}
		res, err := opts.Spawn(!a.boolFlag("headed", false), a.stringFlag("url", "https://www.google.com/"))
		if err != nil {
			return cliError("browser", "%v", err)
		}
		fmt.Printf("pid=%d port=%d headless=%v\n", res.PID, res.Port, res.Headless)
		return nil
	case "reset":
		if !a.boolFlag("yes", false) {
			return cliError("usage", "reset deletes the Chrome profile; pass --yes to confirm")
		}
		if _, _, _, err := opts.Stop(); err != nil {
			return cliError("browser", "%v", err)
		}
		if err := os.RemoveAll(opts.DataDir()); err != nil {
			return cliError("io", "remove profile: %v", err)
		}
		fmt.Printf("removed %s\n", opts.DataDir())
		return nil
	default:
		return cliError("usage", "unknown browser subcommand %q", sub)
	}
}
