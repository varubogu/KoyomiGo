package main

import (
	"errors"
	"fmt"
	ical "github.com/emersion/go-ical"
	"golang.org/x/oauth2"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
	_ "time/tzdata"
)

const date = "2006-01-02"
const stamp = date + " 15:04"

type Event struct {
	ID, Title, Source, Tag string
	Start, End             time.Time
	All                    bool
}
type State struct {
	Local, Google  []Event
	Feeds          []string
	Client, Secret string
	Token          *oauth2.Token
}

func midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}
func grid(day time.Time) time.Time {
	first := midnight(day).AddDate(0, 0, 1-day.Day())
	return first.AddDate(0, 0, -int(first.Weekday()))
}
func index(start time.Time, events []Event) map[string][]Event {
	out := map[string][]Event{}
	stop := start.AddDate(0, 0, 42)
	for _, e := range events {
		if !e.End.After(start) || !e.Start.Before(stop) {
			continue
		}
		d := midnight(e.Start.Local())
		if d.Before(start) {
			d = start
		}
		for ; d.Before(stop) && d.Before(e.End); d = d.AddDate(0, 0, 1) {
			k := d.Format(date)
			out[k] = append(out[k], e)
		}
	}
	for _, v := range out {
		sort.SliceStable(v, func(i, j int) bool { return v[i].Start.Before(v[j].Start) })
	}
	return out
}
func parse(title, a, b string) (Event, error) {
	e := Event{Title: strings.TrimSpace(title), Source: "端末"}
	layout := stamp
	if len(a) == 10 {
		layout = date
		e.All = true
	}
	var err error
	e.Start, err = time.ParseInLocation(layout, a, time.Local)
	if err == nil {
		e.End, err = time.ParseInLocation(layout, b, time.Local)
	}
	if e.Title == "" || err != nil || !e.End.After(e.Start) {
		return e, errors.New("件名と日時を確認してください。終了は開始より後にしてください。")
	}
	return e, nil
}
func readICS(r io.Reader, source string, from time.Time) (out []Event, err error) {
	defer func() {
		if recover() != nil {
			out = nil
			err = errors.New("ICS 形式エラー")
		}
	}()
	cal, err := ical.NewDecoder(r).Decode()
	if err != nil {
		return nil, err
	}
	until := from.AddDate(0, 0, 42)
	for _, c := range cal.Events() {
		p := c.Props
		if s, _ := p.Text("STATUS"); s == "CANCELLED" {
			continue
		}
		a, err := p.DateTime("DTSTART", time.Local)
		if err != nil || a.IsZero() {
			return nil, errors.New("開始日時を取得できません")
		}
		all := len(p.Get("DTSTART").Value) == 8
		b, err := p.DateTime("DTEND", time.Local)
		if err != nil {
			return nil, err
		}
		if b.IsZero() {
			b = a.Add(time.Minute)
			if all {
				b = a.AddDate(0, 0, 1)
			}
		}
		title, _ := p.Text("SUMMARY")
		starts := []time.Time{a}
		if rule := p.Get("RRULE"); rule != nil {
			if !strings.HasPrefix(rule.Value, "FREQ=DAILY") && !strings.HasPrefix(rule.Value, "FREQ=WEEKLY") && !strings.HasPrefix(rule.Value, "FREQ=MONTHLY") && !strings.HasPrefix(rule.Value, "FREQ=YEARLY") {
				return nil, errors.New("未対応の繰り返し")
			}
			set, err := c.RecurrenceSet(time.Local)
			if err != nil {
				return nil, err
			}
			starts = set.Between(from.Add(a.Sub(b)), until, true)
		}
		for _, t := range starts {
			end := t.Add(b.Sub(a))
			if all {
				end = t.AddDate(0, 0, int(b.Sub(a).Hours()+12)/24)
			}
			if t.Before(until) && end.After(from) {
				out = append(out, Event{Title: title, Source: source, Start: t.Local(), End: end.Local(), All: all})
			}
		}
	}
	return out, nil
}
func export(w io.Writer, events []Event) error {
	cal := ical.NewCalendar()
	cal.Props.SetText("VERSION", "2.0")
	cal.Props.SetText("PRODID", "-//Koyomi//JP")
	for _, e := range events {
		c := ical.NewComponent("VEVENT")
		p := c.Props
		p.SetText("UID", e.ID+"@koyomi.local")
		p.SetText("SUMMARY", e.Title)
		p.SetDateTime("DTSTAMP", time.Now().UTC())
		if e.All {
			p.SetDate("DTSTART", e.Start)
			p.SetDate("DTEND", e.End)
		} else {
			p.SetDateTime("DTSTART", e.Start.UTC())
			p.SetDateTime("DTEND", e.End.UTC())
		}
		cal.Children = append(cal.Children, c)
	}
	return ical.NewEncoder(w).Encode(cal)
}
func feed(addr string, from time.Time) ([]Event, error) {
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 5 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	if !strings.HasPrefix(addr, "https://") {
		return nil, errors.New("HTTPS URL が必要です")
	}
	res, err := client.Get(addr)
	if err != nil {
		return nil, errors.New("ICS 接続失敗")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("ICS HTTP %d", res.StatusCode)
	}
	return readICS(io.LimitReader(res.Body, 8<<20), res.Request.URL.Hostname(), from)
}
