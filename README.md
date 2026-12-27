# bsnlfup

Logs in to <https://fuptopup.bsnl.co.in/usage/> and prints your usage.

```sh
go build
./bsnlfup                  # asks for your login the first time, then reuses it
./bsnlfup logout           # forget the saved login
./bsnlfup -json            # JSON output
./bsnlfup -save page.html  # keep the raw page, for fixing the parser
./bsnlfup -page history    # other pages: home, history
./bsnlfup -v              # show each request, for troubleshooting
./bsnlfup -file page.html  # parse a saved page, no login
```

Your login is saved in the desktop keyring (GNOME Keyring or KWallet) once BSNL accepts it, and is never written to a plain file. Without a keyring, or if it stays locked for 30 seconds, you are asked instead and nothing is saved. `BSNL_USER` and `BSNL_PASS`, when both are set, are used instead and are not saved.

The portal is looked up through BSNL's own DNS servers (61.1.1.1, 61.0.1.1), then the system's DNS, then a built-in address (`known` in `dns.go`), so your router needs no special DNS rule. If BSNL moves the portal and nothing resolves it, update that address. `-v` shows which one was used.

Saved pages contain account data; `*.html` is git-ignored.

Output:

```
Service Name:  <plan>
Service Type:  Base
Total Quota:   5000 GB
Total Usage:   1307 GB
Remaining:     3693 GB
Used:          26.1%
```

`Remaining` and `Used` are calculated; the rest comes from the page. `-all` prints all of the page's text instead.

## Tests

```sh
go test -race ./...                      # everything, against a fake portal and a fake keyring
BSNL_LIVE=1 go test -run Live .          # also check the real login page (no login is sent)
BSNL_KEYRING=1 go test -run RealKeyring . # also check the desktop keyring, with a dummy entry
go test -run '^$' -fuzz FuzzPage -fuzztime 30s .
```

Tests never read or change your saved login. `portal_test.go` holds the fake portal; update it if the real site changes.
