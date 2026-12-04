package scheduler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/phuongnamvu1004/Go-Task-Scheduler/internal/job"
	"github.com/phuongnamvu1004/Go-Task-Scheduler/internal/job/task"
)

// One handler per task type, called by a worker (via dispatch in worker.go)
// when a job is due. A handler logs the outcome and returns an error if the
// run failed. A new task type needs a handler here and a case in dispatch.

const (
	userAgent = "Go-Task-Scheduler"

	// webhookBodyLimit caps how much of a response is read. The body is
	// discarded; it is read only so the connection can be reused.
	webhookBodyLimit = 64 << 10
)

// newHTTPClient returns the client shared by all webhook runs. It has its own
// transport so the SSRF guard (SCRUM-8) can replace the dialer. Redirects are
// followed (up to 10, Go's default).
func newHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout, // whole request: connect, send, response headers and body
		Transport: http.DefaultTransport.(*http.Transport).Clone(),
	}
}

func (s *Scheduler) handleWebhook(ctx context.Context, j *job.Job, t *task.Webhook) error {
	target := string(t.Method) + " " + t.URL
	start := time.Now()
	status, err := s.sendWebhook(ctx, t)
	took := time.Since(start).Round(time.Millisecond)

	switch {
	case err != nil && ctx.Err() != nil:
		log.Printf("scheduler: job %s webhook cancelled: %s: shutting down", j.ID, target)
	case err != nil:
		log.Printf("scheduler: job %s webhook failed: %s: %s", j.ID, target, s.describeError(err))
	case status < 200 || status > 299:
		log.Printf("scheduler: job %s webhook failed: %s → %d in %s", j.ID, target, status, took)
		err = fmt.Errorf("webhook returned status %d", status)
	default:
		log.Printf("scheduler: job %s webhook %s → %d in %s", j.ID, target, status, took)
	}
	return err
}

// sendWebhook sends the request and returns the response status code.
func (s *Scheduler) sendWebhook(ctx context.Context, t *task.Webhook) (int, error) {
	var body io.Reader
	if t.Body != "" {
		body = strings.NewReader(t.Body)
	}
	req, err := http.NewRequestWithContext(ctx, string(t.Method), t.URL, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", userAgent) // a job's own User-Agent header replaces it
	for k, v := range t.Headers {
		// Go ignores a Host entry in Header and sends req.Host instead.
		if strings.EqualFold(k, "Host") {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	// Close always, and drain first: Go reuses a connection only after its
	// body was read to the end. A larger body just closes the connection.
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, webhookBodyLimit))
	return resp.StatusCode, nil
}

// describeError turns a client error into a short log message.
func (s *Scheduler) describeError(err error) string {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Sprintf("timeout after %s", s.httpClient.Timeout)
	}
	// *url.Error repeats the method and URL, which the log line already has.
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err.Error()
	}
	return err.Error()
}
