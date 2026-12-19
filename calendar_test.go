package main

import (
	"bytes"
	"golang.org/x/oauth2"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDays(t *testing.T) {
	e, err := parse("休暇", "2028-02-28", "2028-03-01")
	if err != nil {
		t.Fatal(err)
	}
	v := index(grid(e.Start), []Event{e})
	if len(v) != 2 || len(v["2028-02-29"]) != 1 {
		t.Fatal(v)
	}
	if _, err = parse("a", "2026-01-01", "2026-01-01"); err == nil {
		t.Fatal()
	}
}
func TestICS(t *testing.T) {
	a, _ := parse("会議, 予定", "2026-12-12 23:00", "2026-12-13 00:00")
	b, _ := parse("休日", "2026-12-13", "2026-12-14")
	var buf bytes.Buffer
	if err := export(&buf, []Event{a, b}); err != nil {
		t.Fatal(err)
	}
	v, err := readICS(&buf, "test", grid(a.Start))
	if err != nil || len(v) != 2 || v[0].Title != a.Title || !v[1].All || !a.Start.Equal(v[0].Start) || !v[1].Start.Equal(b.Start) {
		t.Fatal(v, err)
	}
}
func TestRepeat(t *testing.T) {
	s := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nDTSTART;VALUE=DATE:20261201\r\nRRULE:FREQ=WEEKLY;COUNT=3\r\nEXDATE;VALUE=DATE:20261208\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	a, _ := time.ParseInLocation(date, "2026-12-01", time.Local)
	v, err := readICS(strings.NewReader(s), "test", a)
	if err != nil || len(v) != 2 || v[1].Start.Day() != 15 {
		t.Fatal(v, err)
	}
}

type mock func(*http.Request) (*http.Response, error)

func (m mock) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }
func TestGoogle(t *testing.T) {
	old := http.DefaultClient
	defer func() { http.DefaultClient = old }()
	n := 0
	http.DefaultClient = &http.Client{Transport: mock(func(r *http.Request) (*http.Response, error) {
		n++
		body := "{}"
		status := 200
		if r.Header.Get("Authorization") != "Bearer demo" {
			t.Fatal()
		}
		switch n {
		case 1:
			body = `{"nextPageToken":"next"}`
		case 2:
			if r.URL.Query().Get("pageToken") != "next" {
				t.Fatal()
			}
			body = `{"items":[{"summary":"test","id":"a","etag":"b","start":{"date":"2026-12-01"},"end":{"date":"2026-12-02"}}]}`
		case 3:
			if r.Method != "PATCH" || r.Header.Get("If-Match") != "b" {
				t.Fatal()
			}
			status = 412
		case 4:
			if r.Method != "DELETE" {
				t.Fatal()
			}
		case 5:
			if r.Method != "POST" {
				t.Fatal()
			}
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	s := State{Token: &oauth2.Token{AccessToken: "demo"}}
	d := time.Now()
	if err := s.google(d, nil, false); err != nil || len(s.Google) != 1 {
		t.Fatal(err)
	}
	e := s.Google[0]
	if s.google(d, &e, false) == nil || s.google(d, &e, true) != nil {
		t.Fatal()
	}
	e.ID = ""
	e.Tag = ""
	if s.google(d, &e, false) != nil || n != 5 {
		t.Fatal()
	}
}
func BenchmarkMonth(b *testing.B) {
	start := grid(time.Now())
	v := make([]Event, 10000)
	for i := range v {
		a := start.AddDate(0, 0, i-5000)
		v[i] = Event{Start: a, End: a.Add(time.Hour)}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		index(start, v)
	}
}
