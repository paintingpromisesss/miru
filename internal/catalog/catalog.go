package catalog

import (
	"context"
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

func (c *Catalog) Refresh(ctx context.Context) error {
	files, err := c.fetchTree(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()

	if ctx.Err() != nil {
		return ctx.Err()
	}
	c.failed = err != nil
	if err != nil {
		return err
	}

	c.files = files
	c.loadedAt = time.Now()
	c.generation++
	return nil
}

type Snapshot struct {
	Files      []GitHubFile
	LoadedAt   time.Time
	Generation uint64
	Stale      bool
	Failed     bool
}

func (c *Catalog) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return Snapshot{
		Files: append([]GitHubFile(nil), c.files...), LoadedAt: c.loadedAt,
		Generation: c.generation,
		Stale:      !c.loadedAt.IsZero() && time.Since(c.loadedAt) >= c.ttl, Failed: c.failed,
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
