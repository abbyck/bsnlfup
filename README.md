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

Your login is saved in the desktop keyring (GNOME Keyring or KWallet) once BSNL accepts it, and is never written to a plain file. Without a keyring nothing is saved. `BSNL_USER` and `BSNL_PASS`, when both are set, are used instead and are not saved.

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

Tests: `go test ./...`, or `BSNL_LIVE=1 go test ./...` to also check the real login page (no login is sent).
