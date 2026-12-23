// Command bsnlfup logs in to BSNL's FUP portal and prints the usage page as text or JSON.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "bsnlfup:", err)
		os.Exit(1)
	}
}

func run() error {
	asJSON := flag.Bool("json", false, "print JSON instead of text")
	all := flag.Bool("all", false, "print all text on the page, including menus")
	save := flag.String("save", "", "save the raw page to this file, or the page after login if that fails (contains account data)")
	file := flag.String("file", "", "parse a saved page instead of logging in")
	base := flag.String("url", "https://fuptopup.bsnl.co.in", "portal base URL")
	name := flag.String("page", "usage", "page to read: usage, home or history")
	verbose := flag.Bool("v", false, "show each request and its status on stderr")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: bsnlfup [flags]          show usage, asking to log in the first time\n       bsnlfup [flags] logout   forget the saved login\n\nflags:")
		flag.PrintDefaults()
	}
	flag.Parse()
	*base = strings.TrimRight(*base, "/")
	switch {
	case flag.NArg() == 0:
	case flag.NArg() == 1 && flag.Arg(0) == "logout":
		found, err := logout(*base)
		if err != nil {
			return fmt.Errorf("can't remove the saved login: %w", err)
		}
		if found {
			fmt.Println("Logged out. The saved login was removed.")
		} else {
			fmt.Println("There was no saved login.")
		}
		return nil
	default:
		return fmt.Errorf("unknown arguments %q; the only command is logout", flag.Args())
	}
	target, ok := Pages[*name]
	if !ok {
		return fmt.Errorf("unknown page %q: use usage, home or history", *name)
	}

	var page []byte
	var err error
	if *file != "" {
		page, err = os.ReadFile(*file)
	} else {
		var login Login
		if login, err = findLogin(*base); err != nil {
			return err
		}
		var trace io.Writer
		if *verbose {
			trace = os.Stderr
		}
		c := NewClient(*base, trace)
		page, err = c.Fetch(login.User, login.Pass, target)
		if c.LoggedIn && login.source == fromPrompt {
			if serr := saveLogin(*base, login); serr != nil {
				fmt.Fprintln(os.Stderr, "bsnlfup: login not saved, no working keyring:", serr)
			} else {
				fmt.Fprintln(os.Stderr, "Login saved in your keyring. To remove it: bsnlfup logout")
			}
		}
		if errors.Is(err, errLogin) && login.source == fromKeyring {
			err = fmt.Errorf("%w\nThis was your saved login. If your password changed, run: bsnlfup logout", err)
		}
		if err != nil && *save != "" && c.Landing != nil {
			if werr := os.WriteFile(*save, c.Landing, 0o600); werr != nil {
				return errors.Join(err, werr)
			}
			fmt.Fprintln(os.Stderr, "saved the page shown after login to", *save)
		}
	}
	if err != nil {
		return err
	}
	if *save != "" {
		if err := os.WriteFile(*save, page, 0o600); err != nil {
			return err
		}
	}

	u, err := ParseUsage(page)
	if err != nil {
		return err
	}
	if *all {
		u.Print(os.Stdout)
		return nil
	}
	records := u.Records()
	if len(records) == 0 {
		return errors.New("no table found on the page; use -all to see its text")
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(records)
	}
	return PrintRecords(os.Stdout, records)
}
