package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRecords(t *testing.T) {
	const wantJSON = `[{"service_name":"Plan-200","service_type":"Base","total_quota":"5000 GB","total_usage":"1307 GB","remaining":"3693 GB","used":"26.1%"}]`
	for name, page := range map[string]string{
		"th header": usagePage,
		"td header": strings.NewReplacer("<th>", "<td>", "</th>", "</td>").Replace(usagePage),
	} {
		u, err := ParseUsage([]byte(page))
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		if err := PrintRecords(&b, u.Records()); err != nil || b.String() != usageText {
			t.Errorf("%s: got\n%s%v", name, &b, err)
		}
		if j, err := json.Marshal(u.Records()); err != nil || string(j) != wantJSON {
			t.Errorf("%s: got %s, %v", name, j, err)
		}
	}
}

func TestRecordsOddTables(t *testing.T) {
	u := &Usage{Tables: []Table{
		{Rows: [][]string{{"only one row, so no header"}}},
		{Headers: []string{"", "A"}, Rows: [][]string{{"1", "x", "extra cell"}, {"2"}, {"3", "y"}}},
	}}
	var b strings.Builder
	if err := PrintRecords(&b, u.Records()); err != nil || b.String() != "A:  x\n\nA:  y\n" {
		t.Fatalf("got %q, %v", b.String(), err)
	}
}

func TestRemaining(t *testing.T) {
	for _, tc := range []struct{ quota, usage, left, used string }{
		{"5000 GB", "1307 GB", "3693 GB", "26.1%"},
		{"1 TB", "512 MB", "1023.5 GB", "0.0%"},
		{"3,300gb", "1100 GB", "2200 GB", "33.3%"},
		{"100 GB", "120 GB", "0 GB", "120.0%"},
		{"Unlimited", "10 GB", "", ""},
		{"0 GB", "10 GB", "", ""},
		{"100 GB", "-1 GB", "", ""},
		{"100 GB", "", "", ""},
		{"NaN GB", "1 GB", "", ""},
		{"Inf GB", "1 GB", "", ""},
	} {
		r := addRemaining(Record{{"Total Quota", tc.quota}, {"Total Usage", tc.usage}})
		if r.get("Remaining") != tc.left || r.get("Used") != tc.used {
			t.Errorf("%+v: got %v", tc, r)
		}
	}
}
