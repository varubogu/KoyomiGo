package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/oauth2"
	"net"
	"net/http"
	"net/url"
	"time"
)

func (s *State) config() oauth2.Config {
	return oauth2.Config{ClientID: s.Client, ClientSecret: s.Secret, Endpoint: oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token", AuthStyle: oauth2.AuthStyleInParams}, Scopes: []string{"https://www.googleapis.com/auth/calendar.events.owned"}}
}
func (s *State) login(open func(string)) error {
	cfg := s.config()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cfg.RedirectURL = "http://" + ln.Addr().String() + "/"
	state, key := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	codes := make(chan string, 1)
	srv := http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.Error(w, "Invalid state", 400)
			return
		}
		fmt.Fprintln(w, "Return to Koyomi. You can close this tab.")
		select {
		case codes <- r.URL.Query().Get("code"):
		default:
		}
	})}
	go srv.Serve(ln)
	defer srv.Shutdown(ctx)
	open(cfg.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.S256ChallengeOption(key), oauth2.SetAuthURLParam("prompt", "consent")))
	select {
	case code := <-codes:
		token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(key))
		if err != nil {
			return errors.New("認証失敗。Google の設定を確認してください")
		}
		s.Token = token
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type moment struct {
	Date     string `json:"date,omitempty"`
	DateTime string `json:"dateTime,omitempty"`
}

func (m moment) time() (time.Time, error) {
	if m.Date != "" {
		return time.ParseInLocation(date, m.Date, time.Local)
	}
	t, err := time.Parse(time.RFC3339, m.DateTime)
	return t.Local(), err
}

type item struct {
	ID      string `json:"id,omitempty"`
	Etag    string `json:"etag,omitempty"`
	Summary string `json:"summary"`
	Start   moment `json:"start"`
	End     moment `json:"end"`
}

const api = "https://www.googleapis.com/calendar/v3/calendars/primary/events"

func (s *State) google(from time.Time, change *Event, del bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cfg := s.config()
	tok, err := cfg.TokenSource(ctx, s.Token).Token()
	if err != nil {
		return errors.New("Google 認証をやり直してください")
	}
	s.Token = tok
	call := func(method, path, tag string, data []byte, result any) error {
		req, err := http.NewRequestWithContext(ctx, method, api+path, bytes.NewReader(data))
		if err != nil {
			return err
		}
		tok.SetAuthHeader(req)
		req.Header.Set("Content-Type", "application/json")
		if tag != "" {
			req.Header.Set("If-Match", tag)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode == 412 {
			return errors.New("別の場所で変更されました。再同期してください")
		}
		if res.StatusCode/100 != 2 {
			return fmt.Errorf("Google HTTP %d", res.StatusCode)
		}
		if result != nil {
			return json.NewDecoder(res.Body).Decode(result)
		}
		return nil
	}
	if change != nil {
		e := *change
		encode := func(t time.Time) moment {
			if e.All {
				return moment{Date: t.Format(date)}
			}
			return moment{DateTime: t.Format(time.RFC3339)}
		}
		body, _ := json.Marshal(item{Summary: e.Title, Start: encode(e.Start), End: encode(e.End)})
		method, path := "POST", ""
		if e.ID != "" {
			method, path = "PATCH", "/"+url.PathEscape(e.ID)
			if del {
				method = "DELETE"
				body = nil
			}
		}
		return call(method, path, e.Tag, body, nil)
	}
	q := url.Values{"timeMin": {from.Format(time.RFC3339)}, "timeMax": {from.AddDate(0, 0, 42).Format(time.RFC3339)}, "singleEvents": {"true"}, "maxResults": {"1000"}, "fields": {"nextPageToken,items(id,etag,summary,start,end)"}}
	var events []Event
	for {
		var page struct {
			Items         []item
			NextPageToken string
		}
		if err := call("GET", "?"+q.Encode(), "", nil, &page); err != nil {
			return err
		}
		for _, it := range page.Items {
			a, err := it.Start.time()
			if err != nil {
				return err
			}
			b, err := it.End.time()
			if err != nil {
				return err
			}
			events = append(events, Event{it.ID, it.Summary, "Google", it.Etag, a, b, it.Start.Date != ""})
		}
		if page.NextPageToken == "" {
			break
		}
		q.Set("pageToken", page.NextPageToken)
	}
	s.Google = events
	return nil
}
