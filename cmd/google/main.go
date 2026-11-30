package main

import (
	"errors"
	"fmt"
	"os"

	"google-auto/internal/search"
)

const version = "0.1.0"

const usage = `google - drive Google search (google.com) with a persistent Chrome profile

Usage:
  google search "query" [flags]      run a search, print results (text, images, news, videos)
  google login [flags]               one-time Google consent/sign-in; session lives in data/google-profile
  google browser status|kill|restart|reset [flags]
  google help
  google version

Run "google <command> --help" for all flags.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "search":
		fail(cmdSearch(os.Args[2:]))
	case "login":
		fail(cmdLogin(os.Args[2:]))
	case "browser":
		fail(cmdBrowser(os.Args[2:]))
	case "help", "-h", "--help":
		fmt.Print(usage)
	case "version", "-v", "--version":
		fmt.Println(version)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}

func fail(err error) {
	if err == nil {
		return
	}
	code := 1
	var ce *search.Error
	if errors.As(err, &ce) {
		switch ce.Kind {
		case "usage":
			code = 2
		case "login", "consent":
			code = 3
		case "blocked", "limit":
			code = 4
		case "timeout":
			code = 5
		}
	}
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	os.Exit(code)
}
