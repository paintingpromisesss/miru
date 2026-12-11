package catalog

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type GitHubFile struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Category  string `json:"category"`
	Behavior  string `json:"behavior"`
	Format    string `json:"format,omitempty"`
	RuleCount int    `json:"rule_count,omitempty"`
	Size      int    `json:"size"`
	URL       string `json:"url"`
}

type Catalog struct {
	repo       string
	ref        string
	token      string
	ttl        time.Duration
	client     *http.Client
	files      []GitHubFile
	loadedAt   time.Time
	generation uint64
	mu         sync.RWMutex
	failed     bool
	retryAt    time.Time
	flight     *refreshFlight
}

func NewCatalog(repo, ref, token string, ttl time.Duration, proxyURL string) *Catalog {
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}

	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:        10,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}

	if proxyURL != "" {
		if pURL, err := url.Parse(proxyURL); err == nil {
			transport.Proxy = http.ProxyURL(pURL)
		}
	}

	return &Catalog{
		repo:   repo,
		ref:    ref,
		token:  token,
		ttl:    ttl,
		client: &http.Client{Transport: transport, Timeout: 25 * time.Second},
	}
}

func (c *Catalog) BaseURL() string {
	return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/", c.repo, c.ref)
}

const failureCooldown = 30 * time.Second

type refreshWaiter struct{ ctx context.Context }

type refreshFlight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters map[*refreshWaiter]struct{} // protected by Catalog.mu
	err     error                       // published by closing done
}

// Refresh joins a bounded operation owned by this source, not by its first
// HTTP caller. Readers of Snapshot never call Refresh and never wait for I/O.
func (c *Catalog) Refresh(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	w := &refreshWaiter{ctx: ctx}
	c.mu.Lock()
	if time.Now().Before(c.retryAt) {
		c.mu.Unlock()
		return errors.New("catalog refresh cooldown")
	}
	f := c.flight
	if f == nil {
		runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		f = &refreshFlight{done: make(chan struct{}), cancel: cancel, waiters: make(map[*refreshWaiter]struct{})}
		c.flight = f
		go c.refreshSource(runCtx, f)
	}
	f.waiters[w] = struct{}{}
	c.mu.Unlock()

	select {
	case <-f.done:
		if err := ctx.Err(); err != nil {
			return err
		}
		return f.err
	case <-ctx.Done():
		c.mu.Lock()
		delete(f.waiters, w)
		last := len(f.waiters) == 0
		if last && c.flight == f {
			c.flight = nil
			f.cancel()
		}
		c.mu.Unlock()
		// Keep the last caller's lifetime tied to cleanup (body closed). A
		// canceled participant in a still-wanted operation can leave immediately.
		if last {
			<-f.done
		}
		return ctx.Err()
	}
}

func (c *Catalog) refreshSource(ctx context.Context, f *refreshFlight) {
	defer f.cancel()
	files, err := c.fetchTree(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	defer close(f.done)
	f.err = err
	if c.flight != f {
		// Last waiter left; a newer flight may already exist.
		return
	}
	c.flight = nil
	for w := range f.waiters {
		if w.ctx.Err() != nil {
			continue
		}
		if err != nil {
			c.failed = true
			c.retryAt = time.Now().Add(failureCooldown)
		} else {
			c.files = files
			c.loadedAt = time.Now()
			c.generation++
			c.failed = false
			c.retryAt = time.Time{}
		}
		break
	}
}

type Snapshot struct {
	Files      []GitHubFile
	LoadedAt   time.Time
	Generation uint64
	Stale      bool
	Failed     bool
	RetryAfter time.Duration
}

func (c *Catalog) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	snap := c.metadataLocked()
	snap.Files = append([]GitHubFile(nil), c.files...)
	return snap
}

// Metadata omits the item slice, e.g. for HEAD and rate-limit headers.
func (c *Catalog) Metadata() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.metadataLocked()
}

func (c *Catalog) metadataLocked() Snapshot {
	now := time.Now()
	return Snapshot{
		LoadedAt:   c.loadedAt,
		Generation: c.generation,
		Stale:      !c.loadedAt.IsZero() && (c.failed || now.Sub(c.loadedAt) >= c.ttl),
		Failed:     c.failed,
		RetryAfter: max(c.retryAt.Sub(now), 0),
	}
}

// SetFilesForTest allows unit tests to inject mock catalog items without hitting network.
func (c *Catalog) SetFilesForTest(files []GitHubFile) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.files = files
	c.loadedAt = time.Now()
	c.generation++
}

// SetTransportForTest sets the upstream fixture before the catalog is used.
func (c *Catalog) SetTransportForTest(transport http.RoundTripper) {
	c.client.Transport = transport
}
