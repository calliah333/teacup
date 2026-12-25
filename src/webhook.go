package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// Webhook events are queued by the request that caused them and sent by one
// background goroutine, so a slow or dead receiver can't hold up a response.
// Delivery is best effort: a full queue, a receiver that keeps failing or a
// shutdown drops events, which is logged.

const (
	webhookQueueSize   = 256
	webhookTimeout     = 5 * time.Second
	webhookSignature   = "X-Teacup-Signature"
	webhookEventViewed = "file.viewed"
	// webhookDrainTimeout is how long a shutdown waits for queued events.
	// Docker kills a container 10 seconds after asking it to stop.
	webhookDrainTimeout = 3 * time.Second
)

// webhookBackoff holds the waits before each retry.
var webhookBackoff = []time.Duration{time.Second, 3 * time.Second, 10 * time.Second}

// fileViewedEvent tells that a view-limited file or paste was opened.
type fileViewedEvent struct {
	Event     string    `json:"event"`
	Hash      string    `json:"hash"`
	Filename  string    `json:"filename"`
	Paste     bool      `json:"paste"`
	Encrypted bool      `json:"encrypted"`
	Views     int       `json:"views"`
	MaxViews  int       `json:"max_views"`
	ViewsLeft int       `json:"views_left"`
	Deleted   bool      `json:"deleted"`
	Time      time.Time `json:"time"`
}

// webhook sends events to one URL. A nil webhook ignores them.
type webhook struct {
	url, secret string
	client      *http.Client
	backoff     []time.Duration

	mu     sync.Mutex // guards closed and sends on queue
	closed bool
	queue  chan []byte

	stopping chan struct{} // closed when shutdown begins: no more retries
	done     chan struct{} // closed when the sender has finished
	ctx      context.Context
	cancel   context.CancelFunc
}

// validateWebhookURL accepts absolute http and https URLs. Its errors leave
// the URL out, since it may contain credentials.
func validateWebhookURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("must be an http or https URL")
	}
	if u.Hostname() == "" {
		return errors.New("host is missing")
	}
	return nil
}

// webhookHost is the part of a webhook URL that is safe to log: user info,
// path and query can all hold secrets.
func webhookHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// newWebhook starts the sender, or returns nil when url is empty.
func newWebhook(url, secret string) *webhook {
	if url == "" {
		return nil
	}
	h := &webhook{
		url:    url,
		secret: secret,
		client: &http.Client{
			Timeout: webhookTimeout,
			// A redirect would send the event somewhere the owner didn't
			// configure.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		backoff:  webhookBackoff,
		queue:    make(chan []byte, webhookQueueSize),
		stopping: make(chan struct{}),
		done:     make(chan struct{}),
	}
	h.ctx, h.cancel = context.WithCancel(context.Background())
	go h.run()
	return h
}

// fileViewed queues an event for rec, which already counts the view. It
// never blocks.
func (h *webhook) fileViewed(rec FileRecord, deleted bool) {
	if h == nil {
		return
	}
	body, err := json.Marshal(fileViewedEvent{
		Event:     webhookEventViewed,
		Hash:      rec.Hash,
		Filename:  rec.Filename,
		Paste:     rec.Paste,
		Encrypted: rec.Encrypted,
		Views:     rec.Views,
		MaxViews:  rec.MaxViews,
		ViewsLeft: rec.viewsLeft(),
		Deleted:   deleted,
		Time:      time.Now().UTC(),
	})
	if err != nil {
		log.Printf("Error encoding webhook event: %v", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		log.Printf("Webhook event dropped: shutting down")
		return
	}
	select {
	case h.queue <- body:
	default:
		log.Printf("Webhook event dropped: queue is full")
	}
}

// close stops accepting events and gives the queued ones up to timeout to
// go out, one attempt each.
func (h *webhook) close(timeout time.Duration) {
	if h == nil {
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	close(h.queue)
	h.mu.Unlock()

	close(h.stopping)
	timer := time.AfterFunc(timeout, h.cancel)
	<-h.done
	timer.Stop()
	h.cancel()
	h.client.CloseIdleConnections()
}

func (h *webhook) run() {
	defer close(h.done)
	dropped := 0
	for body := range h.queue {
		if h.ctx.Err() != nil {
			dropped++
			continue
		}
		h.deliver(body)
	}
	if dropped > 0 {
		log.Printf("Webhook events dropped at shutdown: %d", dropped)
	}
}

// deliver sends body, retrying failures that may pass.
func (h *webhook) deliver(body []byte) {
	for attempt := 0; ; attempt++ {
		stopping := false
		select {
		case <-h.stopping:
			stopping = true
		default:
		}
		retry, err := h.send(body)
		if err == nil {
			return
		}
		if !retry || stopping || attempt == len(h.backoff) {
			log.Printf("Webhook delivery failed after %d attempt(s): %v", attempt+1, err)
			return
		}
		timer := time.NewTimer(h.backoff[attempt])
		select {
		case <-timer.C:
		case <-h.stopping: // one last try right away
			timer.Stop()
		}
	}
}

// send makes one attempt. Its errors never contain the URL.
func (h *webhook) send(body []byte) (retry bool, err error) {
	req, err := http.NewRequestWithContext(h.ctx, http.MethodPost, h.url, bytes.NewReader(body))
	if err != nil {
		return false, errors.New("invalid request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "teacup")
	if h.secret != "" {
		req.Header.Set(webhookSignature, "sha256="+signWebhook(h.secret, body))
	}
	resp, err := h.client.Do(req)
	if err != nil {
		// url.Error's message includes the URL's path and query.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return true, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) // lets the connection be reused
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return false, nil
	}
	retry = resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusRequestTimeout
	return retry, fmt.Errorf("receiver answered %d", resp.StatusCode)
}

// signWebhook returns the hex HMAC-SHA256 of body.
func signWebhook(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}
