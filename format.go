package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"text/tabwriter"
)

type Field struct{ Name, Value string }

// Record is one table row with its column names, in page order.
type Record []Field

func (r Record) get(name string) string {
	for _, f := range r {
		if strings.EqualFold(f.Name, name) {
			return f.Value
		}
	}
	return ""
}

// MarshalJSON writes an object with snake_case keys, keeping the page order.
func (r Record) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // left to the caller's encoder
	b.WriteByte('{')
	for i, f := range r {
		if i > 0 {
			b.WriteByte(',')
		}
		if err := enc.Encode(strings.ToLower(strings.ReplaceAll(f.Name, " ", "_"))); err != nil {
			return nil, err
		}
		b.WriteByte(':')
		if err := enc.Encode(f.Value); err != nil {
			return nil, err
		}
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// Records turns the page's tables into named rows. Columns without a name
// (the serial number) are left out, and quota rows get Remaining and Used.
func (u *Usage) Records() []Record {
	records := []Record{}
	for _, t := range u.Tables {
		headers, rows := t.Headers, t.Rows
		if headers == nil && len(rows) > 1 { // header row made of <td> cells
			headers, rows = rows[0], rows[1:]
		}
		for _, row := range rows {
			var r Record
			for i, v := range row {
				if i < len(headers) && headers[i] != "" {
					r = append(r, Field{headers[i], v})
				}
			}
			if len(r) > 0 {
				records = append(records, addRemaining(r))
			}
		}
	}
	return records
}

func addRemaining(r Record) Record {
	quota, ok1 := gigabytes(r.get("Total Quota"))
	used, ok2 := gigabytes(r.get("Total Usage"))
	if !ok1 || !ok2 || quota <= 0 {
		return r // for example an unlimited plan
	}
	left := strconv.FormatFloat(max(quota-used, 0), 'f', 2, 64)
	left = strings.TrimRight(strings.TrimRight(left, "0"), ".")
	return append(r,
		Field{"Remaining", left + " GB"},
		Field{"Used", fmt.Sprintf("%.1f%%", 100*used/quota)})
}

// gigabytes parses sizes such as "5000 GB" or "512MB".
func gigabytes(s string) (float64, bool) {
	s = strings.ToUpper(strings.ReplaceAll(clean(s), ",", ""))
	for unit, factor := range map[string]float64{"MB": 1.0 / 1024, "GB": 1, "TB": 1024} {
		if n, ok := strings.CutSuffix(s, unit); ok {
			v, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
			return v * factor, err == nil && v >= 0 && !math.IsInf(v, 0)
		}
	}
	return 0, false
}

// PrintRecords writes one "Name: value" block per record.
func PrintRecords(w io.Writer, records []Record) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for i, r := range records {
		if i > 0 {
			fmt.Fprintln(tw)
		}
		for _, f := range r {
			fmt.Fprintf(tw, "%s:\t%s\n", f.Name, f.Value)
		}
	}
	return tw.Flush()
}
