package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/zalando/go-keyring"
	"golang.org/x/term"
)

const keyringService = "bsnlfup"

type Login struct {
	User string `json:"user"`
	Pass string `json:"pass"`

	source source
}

type source int

const (
	fromPrompt source = iota
	fromKeyring
	fromEnv
)

// findLogin uses BSNL_USER and BSNL_PASS, then the login saved for this portal
// in the desktop keyring, then asks.
func findLogin(base string) (Login, error) {
	if user := os.Getenv("BSNL_USER"); user != "" {
		if pass, ok := os.LookupEnv("BSNL_PASS"); ok {
			return Login{User: user, Pass: pass, source: fromEnv}, nil
		}
	}
	l, err := loadLogin(base)
	if err == nil {
		return l, nil
	}
	if !errors.Is(err, keyring.ErrNotFound) {
		fmt.Fprintln(os.Stderr, "bsnlfup: can't read the saved login:", err)
	}
	return askLogin()
}

func loadLogin(base string) (Login, error) {
	s, err := keyring.Get(keyringService, base)
	if err != nil {
		return Login{}, err
	}
	l := Login{source: fromKeyring}
	if err := json.Unmarshal([]byte(s), &l); err != nil || l.User == "" {
		return Login{}, errors.New("the saved login is damaged; run: bsnlfup logout")
	}
	return l, nil
}

func saveLogin(base string, l Login) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return keyring.Set(keyringService, base, string(b))
}

// logout removes the saved login and reports whether there was one.
func logout(base string) (bool, error) {
	err := keyring.Delete(keyringService, base)
	if errors.Is(err, keyring.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// askLogin prompts in the terminal. The portal does not require a password,
// so an empty one is allowed.
func askLogin() (Login, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return Login{}, errors.New("no saved login: run bsnlfup in a terminal once, or set BSNL_USER and BSNL_PASS")
	}
	fmt.Fprint(os.Stderr, "User name: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && err != io.EOF {
		return Login{}, err
	}
	user := strings.TrimSpace(line)
	if user == "" {
		return Login{}, errors.New("user name is required")
	}
	fmt.Fprint(os.Stderr, "Password: ")
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return Login{}, err
	}
	return Login{User: user, Pass: string(b)}, nil
}
