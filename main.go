// Command bsnl-usage logs in to BSNL's FUP portal and prints the usage page as text or JSON.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "bsnl-usage:", err)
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
	flag.Parse()
	target, ok := Pages[*name]
	if !ok {
		return fmt.Errorf("unknown page %q: use usage, home or history", *name)
	}

	var page []byte
	var err error
	if *file != "" {
		page, err = os.ReadFile(*file)
	} else {
		var user, pass string
		if user, pass, err = credentials(); err != nil {
			return err
		}
		var trace io.Writer
		if *verbose {
			trace = os.Stderr
		}
		c := NewClient(*base, trace)
		page, err = c.Fetch(user, pass, target)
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

// credentials reads BSNL_USER and BSNL_PASS, prompting for whichever is unset.
// The portal does not require a password, so an empty one is allowed.
func credentials() (user, pass string, err error) {
	user = os.Getenv("BSNL_USER")
	pass, havePass := os.LookupEnv("BSNL_PASS")
	fd := int(os.Stdin.Fd())
	if (user == "" || !havePass) && !term.IsTerminal(fd) {
		return "", "", errors.New("set BSNL_USER and BSNL_PASS, or run in a terminal")
	}
	if user == "" {
		fmt.Fprint(os.Stderr, "User name: ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && err != io.EOF {
			return "", "", err
		}
		if user = strings.TrimSpace(line); user == "" {
			return "", "", errors.New("user name is required")
		}
	}
	if !havePass {
		fmt.Fprint(os.Stderr, "Password: ")
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", "", err
		}
		pass = string(b)
	}
	return user, pass, nil
}
