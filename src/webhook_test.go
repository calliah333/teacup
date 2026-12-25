package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type delivery struct {
	header http.Header
	body   []byte
}

// hookReceiver answers each delivery with the next status, repeating the
// last one.
func hookReceiver(t *testing.T, statuses ...int) (string, chan delivery) {
	t.Helper()
	got := make(chan delivery, 100)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		status := statuses[min(int(n.Add(1)), len(statuses))-1]
		if status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		got <- delivery{r.Header, body}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/hook?token=querysecret", got
}

func fastBackoff(t *testing.T, d ...time.Duration) {
	old := webhookBackoff
	webhookBackoff = d
	t.Cleanup(func() { webhookBackoff = old })
}

func receive(t *testing.T, ch chan delivery) delivery {
	t.Helper()
	select {
	case d := <-ch:
		return d
	case <-time.After(5 * time.Second):
		t.Fatal("no webhook delivery")
		return delivery{}
	}
}

func TestWebhookEvents(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	var got chan delivery
	cfg.WebhookURL, got = hookReceiver(t, 200)
	cfg.WebhookSecret = "s3cret"
	s := newTestServer(t, cfg)

	free := uploadOne(t, s, "free.txt", "x", nil)
	hash := uploadOne(t, s, "a&b.txt", "x", map[string]string{"max_views": "2"})
	anon(s, http.MethodGet, "/"+free+".txt") // unlimited: no event
	anon(s, http.MethodGet, "/"+hash+".txt") // confirmation page: no event
	for i := 1; i <= 2; i++ {
		if rec := anon(s, http.MethodPost, "/"+hash+".txt"); rec.Code != http.StatusOK || rec.Body.String() != "x" {
			t.Fatalf("open: status %d", rec.Code)
		}
		d := receive(t, got)
		if d.header.Get("Content-Type") != "application/json" || d.header.Get("X-Teacup-Signature") != "sha256="+signWebhook("s3cret", d.body) {
			t.Errorf("headers %v", d.header)
		}
		var ev fileViewedEvent
		dec := json.NewDecoder(bytes.NewReader(d.body))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&ev); err != nil {
			t.Fatal(err)
		}
		if time.Since(ev.Time) > time.Minute {
			t.Errorf("time %v", ev.Time)
		}
		ev.Time = time.Time{}
		want := fileViewedEvent{Event: "file.viewed", Hash: hash, Filename: "a&b.txt", Views: i, MaxViews: 2, ViewsLeft: 2 - i, Deleted: i == 2}
		if ev != want {
			t.Errorf("event %+v, want %+v", ev, want)
		}
	}

	out := asOwner(s, http.MethodPut, "/paste?encrypted=true&max_views=1", "AAAA").Body.String()
	hash = strings.TrimSpace(out[strings.LastIndex(out, "/")+1:])
	anon(s, http.MethodGet, "/p/"+hash) // the shell page isn't a view
	anon(s, http.MethodPost, "/"+hash+".txt")
	var ev fileViewedEvent
	json.Unmarshal(receive(t, got).body, &ev)
	if ev.Hash != hash || !ev.Paste || !ev.Encrypted || !ev.Deleted {
		t.Errorf("paste event %+v", ev)
	}
	if len(got) != 0 {
		t.Error("unexpected extra events")
	}
}

func TestSignWebhook(t *testing.T) {
	t.Parallel()
	// The HMAC-SHA256 example from RFC 4231, test case 2.
	if got := signWebhook("Jefe", []byte("what do ya want for nothing?")); got != "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843" {
		t.Errorf("signature %s", got)
	}
}

func TestWebhookRetries(t *testing.T) {
	fastBackoff(t, time.Millisecond, time.Millisecond)
	for _, c := range []struct {
		name     string
		statuses []int
		want     int
	}{
		{"recovers", []int{500, 429, 204}, 3},
		{"gives up", []int{503}, 3},
		{"client error", []int{400}, 1},
		{"redirect", []int{302}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			url, got := hookReceiver(t, c.statuses...)
			h := newWebhook(url, "")
			// Deliver directly: close would cut the retries short.
			h.deliver([]byte(`{}`))
			h.close(time.Second)
			if len(got) != c.want {
				t.Fatalf("%d attempts, want %d", len(got), c.want)
			}
			if d := <-got; d.header.Get(webhookSignature) != "" {
				t.Error("signed without a secret")
			}
		})
	}
}

// A receiver that hangs must not hold up downloads, grow the queue without
// bound or keep the server from stopping.
func TestWebhookHangingReceiver(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	cfg := testConfig()
	cfg.WebhookURL = srv.URL
	s := newTestServer(t, cfg)
	hash := uploadOne(t, s, "a.txt", "x", map[string]string{"max_views": "1000"})

	start := time.Now()
	if rec := anon(s, http.MethodPost, "/"+hash+".txt"); rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	for range 2 * webhookQueueSize {
		s.webhook.fileViewed(FileRecord{Hash: hash, MaxViews: 1000}, false)
	}
	if n := len(s.webhook.queue); n != webhookQueueSize {
		t.Errorf("queue holds %d events, want %d", n, webhookQueueSize)
	}
	s.webhook.close(50 * time.Millisecond)
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
	// Requests that outlive the shutdown still work.
	if rec := anon(s, http.MethodPost, "/"+hash+".txt"); rec.Code != http.StatusOK {
		t.Errorf("after close: status %d", rec.Code)
	}
}

func TestWebhookDrainsOnClose(t *testing.T) {
	fastBackoff(t, time.Hour)
	url, got := hookReceiver(t, 500, 200)
	h := newWebhook(url, "")
	for range 5 {
		h.fileViewed(FileRecord{MaxViews: 1}, true)
	}
	receive(t, got) // failed; now waiting an hour to retry
	h.close(5 * time.Second)
	if len(got) != 5 {
		t.Errorf("%d deliveries after close, want 5", len(got))
	}
	h.close(time.Second) // closing twice is fine
}

func TestWebhookLogsNoSecrets(t *testing.T) {
	fastBackoff(t)
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.Listener.Addr().String()
	srv.Close() // refuses connections
	raw := "http://user:urlsecret@" + addr + "/pathsecret?token=querysecret"
	h := newWebhook(raw, "hmacsecret")
	h.deliver([]byte(`{}`))
	h.close(time.Second)
	log.Printf("%s", webhookHost(raw))
	if !strings.Contains(buf.String(), "delivery failed") || !strings.Contains(buf.String(), addr) {
		t.Errorf("log: %s", &buf)
	}
	if strings.Contains(buf.String(), "secret") || strings.Contains(buf.String(), "user") {
		t.Errorf("log leaks: %s", &buf)
	}
}

func TestWebhookConfig(t *testing.T) {
	load := func(line string) (Config, error) {
		path := filepath.Join(t.TempDir(), ".env")
		os.WriteFile(path, []byte("USERNAME=a\nPASSWORD=b\n"+line+"\n"), 0600)
		return loadConfig(path)
	}
	cfg, err := load("WEBHOOK_URL=https://u:p@example.com/h?a=b\nWEBHOOK_SECRET=x=y")
	if err != nil || cfg.WebhookURL != "https://u:p@example.com/h?a=b" || cfg.WebhookSecret != "x=y" {
		t.Errorf("config %+v, %v", cfg, err)
	}
	for _, bad := range []string{"ftp://hunter2@example.com", "example.com/hunter2", "https:///hunter2", "http://hunter2:%zz@x", "https://:80/hunter2"} {
		if _, err := load("WEBHOOK_URL=" + bad); err == nil {
			t.Errorf("%s was accepted", bad)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("error quotes the URL: %v", err)
		}
	}
	t.Setenv("WEBHOOK_URL", "https://env.example.com")
	if cfg, err := load(""); err != nil || cfg.WebhookURL != "https://env.example.com" {
		t.Errorf("from the environment: %q, %v", cfg.WebhookURL, err)
	}
}
