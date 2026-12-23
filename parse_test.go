package main

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParseUsage(t *testing.T) {
	for _, tc := range []struct {
		name, page string
		want       Usage
	}{
		{"empty", "", Usage{"", []string{}, []Table{}}},
		{"text, inline tags and skipped elements",
			`<title> My  Page </title><style>x{}</style><h3>Plan: <b>Fibre</b> 200</h3><p>Used <span>12.5</span>&nbsp;GB</p><script>var a=1</script>`,
			Usage{"My Page", []string{"Plan: Fibre 200", "Used 12.5 GB"}, []Table{}}},
		{"form fields: shown, hidden and password",
			`<p>Name <input value="Asha"><input type="hidden" value="h"><input type="password" value="p"></p>`,
			Usage{"", []string{"Name Asha"}, []Table{}}},
		{"table with th header and blank row",
			`<table><tr><th>A</th><th>B</th></tr><tr><td> </td><td></td></tr><tr><td>1<br>2</td><td><input value="3"></td></tr></table>`,
			Usage{"", []string{}, []Table{{[]string{"A", "B"}, [][]string{{"1 2", "3"}}}}}},
		{"row headings are not a header row",
			`<table><tr><th>Quota</th><td>5</td></tr></table>`,
			Usage{"", []string{}, []Table{{nil, [][]string{{"Quota", "5"}}}}}},
		{"empty table is ignored", `<table></table>`, Usage{"", []string{}, []Table{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseUsage([]byte(tc.page))
			if err != nil || !reflect.DeepEqual(*got, tc.want) {
				t.Fatalf("got  %#v, %v\nwant %#v", *got, err, tc.want)
			}
		})
	}
}

func TestPrintAllText(t *testing.T) {
	u, err := ParseUsage([]byte(usagePage))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	u.Print(&b)
	want := `Home
Know your usage

   Service Name  Service Type  Total Quota  Total Usage
1  Plan-200      Base          5000 GB      1307 GB
`
	if b.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", &b, want)
	}
}

func TestOutlineHidesPersonalData(t *testing.T) {
	got := outline([]byte(`<title>Home</title><p>Asha 98450</p><a href="/usage/?id=98450#98450">Asha</a>
<meta http-equiv="Refresh" content="5; url=/x?98450"><script src="/a.js?98450"></script><script>98450</script>
<form method="post" action="/go/"><input type="hidden" name="uid" value="98450"><button name="b">98450</button></form>`))
	for _, want := range []string{`title "Home"`, "link /usage/...\n", "refresh 5; url=/x...", "script /a.js...", "form POST /go/", "name=uid", "button"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(got, "98450") || strings.Contains(got, "Asha") {
		t.Errorf("shows personal data")
	}
	if t.Failed() {
		t.Log(got)
	}
}

// Whatever the portal sends, parsing must not crash or produce broken JSON.
func FuzzPage(f *testing.F) {
	for _, s := range []string{usagePage, menuPage, loginForm, "<table><tr><td>", "<!--messages--><b><!--messages-->", "<title><table>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, page string) {
		u, err := ParseUsage([]byte(page))
		if err != nil {
			return
		}
		for _, r := range u.Records() {
			if len(r) == 0 {
				t.Fatal("empty record")
			}
			if j, err := r.MarshalJSON(); err != nil || !utf8.Valid(j) {
				t.Fatalf("bad JSON %q: %v", j, err)
			}
		}
		u.Print(discard{})
		outline([]byte(page))
		loginMessage([]byte(page))
		inputValue([]byte(page), "csrfmiddlewaretoken")
	})
}

type discard struct{}

func (discard) Write(b []byte) (int, error) { return len(b), nil }
