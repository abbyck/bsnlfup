# bsnl-usage

Logs in to <https://fuptopup.bsnl.co.in/usage/> and prints your usage.

```sh
go build
./bsnl-usage                  # asks for user name and password
./bsnl-usage -json            # JSON output
./bsnl-usage -save page.html  # keep the raw page, for fixing the parser
./bsnl-usage -page history    # other pages: home, history
./bsnl-usage -v              # show each request, for troubleshooting
./bsnl-usage -file page.html  # parse a saved page, no login
```

For scripts, set `BSNL_USER` and `BSNL_PASS`. Saved pages contain account data; `*.html` is git-ignored.

The output is generic: every table on the page plus the text around it. Data the page loads later with JavaScript is not included.

Tests: `go test ./...`, or `BSNL_LIVE=1 go test ./...` to also check the real login page (no login is sent).
