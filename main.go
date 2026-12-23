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
	"time"
)

const (
	portalURL = "https://fuptopup.bsnl.co.in"

	// Long enough to type a keyring password, short enough not to hang
	// forever when the unlock window can't be seen, such as over SSH.
	keyringTimeout = 30 * time.Second
)

func main() {
	a := app{
		stdin:  os.Stdin,
		stdout: os.Stdout,
		stderr: os.Stderr,
		getenv: os.LookupEnv,
		logins: loginStore{keyringStore{}, keyringTimeout},
	}
	os.Exit(a.main(os.Args[1:]))
}

// app holds everything the program touches outside itself, so that tests can
// replace it. Only main uses the real keyring.
type app struct {
	stdin          *os.File
	stdout, stderr io.Writer
	getenv         func(string) (string, bool)
	logins         loginStore
}

type options struct {
	json, all, verbose     bool
	save, file, base, page string
}

// main returns the exit code: 0 for success, 1 for failure, 2 for bad flags.
func (a *app) main(args []string) int {
	var o options
	fs := flag.NewFlagSet("bsnlfup", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	fs.BoolVar(&o.json, "json", false, "print JSON instead of text")
	fs.BoolVar(&o.all, "all", false, "print all text on the page, including menus")
	fs.StringVar(&o.save, "save", "", "save the raw page to this file, or the page after login if that fails (contains account data)")
	fs.StringVar(&o.file, "file", "", "parse a saved page instead of logging in")
	fs.StringVar(&o.base, "url", portalURL, "portal base URL")
	fs.StringVar(&o.page, "page", "usage", "page to read: usage, home or history")
	fs.BoolVar(&o.verbose, "v", false, "show each request and its status on stderr")
	fs.Usage = func() {
		fmt.Fprintln(a.stderr, "usage: bsnlfup [flags]          show usage, asking to log in the first time\n       bsnlfup [flags] logout   forget the saved login\n\nflags:")
		fs.PrintDefaults()
	}
	switch err := fs.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return 0
	case err != nil:
		return 2 // already reported by the flag package
	}
	o.base = strings.TrimRight(o.base, "/")

	var err error
	switch {
	case fs.NArg() == 0:
		err = a.show(o)
	case fs.NArg() == 1 && fs.Arg(0) == "logout":
		err = a.logout(o.base)
	default:
		err = fmt.Errorf("unknown arguments %q; the only command is logout, and flags go before it", fs.Args())
	}
	if err != nil {
		fmt.Fprintln(a.stderr, "bsnlfup:", err)
		return 1
	}
	return 0
}

func (a *app) logout(base string) error {
	found, err := a.logins.remove(base)
	if err != nil {
		return fmt.Errorf("can't remove the saved login: %w", err)
	}
	if found {
		fmt.Fprintln(a.stdout, "Logged out. The saved login was removed.")
	} else {
		fmt.Fprintln(a.stdout, "There was no saved login.")
	}
	return nil
}

func (a *app) show(o options) error {
	target, ok := Pages[o.page]
	if !ok {
		return fmt.Errorf("unknown page %q: use usage, home or history", o.page)
	}
	var page []byte
	var err error
	if o.file != "" {
		page, err = os.ReadFile(o.file)
	} else {
		page, err = a.fetch(o, target)
	}
	if err != nil {
		return err
	}
	if o.save != "" {
		if err := os.WriteFile(o.save, page, 0o600); err != nil {
			return err
		}
	}

	u, err := ParseUsage(page)
	if err != nil {
		return err
	}
	if o.all {
		u.Print(a.stdout)
		return nil
	}
	records := u.Records()
	if len(records) == 0 {
		return errors.New("no table found on the page; use -all to see its text")
	}
	if o.json {
		enc := json.NewEncoder(a.stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(records)
	}
	return PrintRecords(a.stdout, records)
}

// fetch logs in and returns the page, saving a newly typed login once the
// portal has accepted it.
func (a *app) fetch(o options, target string) ([]byte, error) {
	login, err := a.findLogin(o.base)
	if err != nil {
		return nil, err
	}
	var trace io.Writer
	if o.verbose {
		trace = a.stderr
	}
	c := NewClient(o.base, trace)
	page, err := c.Fetch(login.User, login.Pass, target)
	if c.LoggedIn && login.source == fromPrompt {
		if serr := a.logins.save(o.base, login); serr != nil {
			fmt.Fprintln(a.stderr, "bsnlfup: login not saved, no working keyring:", serr)
		} else {
			fmt.Fprintln(a.stderr, "Login saved in your keyring. To remove it: bsnlfup logout")
		}
	}
	if errors.Is(err, errLogin) && login.source == fromKeyring {
		err = fmt.Errorf("%w\nThis was your saved login. If your password changed, run: bsnlfup logout", err)
	}
	if err != nil && o.save != "" && c.Landing != nil {
		if werr := os.WriteFile(o.save, c.Landing, 0o600); werr != nil {
			return nil, errors.Join(err, werr)
		}
		fmt.Fprintln(a.stderr, "saved the page shown after login to", o.save)
	}
	return page, err
}
