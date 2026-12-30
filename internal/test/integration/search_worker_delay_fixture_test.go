package integration_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	search "goodkind.io/tack/adapters/opensearch"
	"goodkind.io/tack/internal/testenv"
)

// delayedPageWrite is one page write the delay proxy received.
type delayedPageWrite struct {
	nodeID     string
	ordinal    uint64
	revision   string
	generation int64
	received   time.Time
	index      string
}

// pageDelayProxy forwards every request to the engine. It delays the first
// bulk page write of one node and ordinal. A positive delay forwards that
// write after the delay; a zero delay waits until the client abandons it.
// When forwardAfter is positive, the proxy sends the abandoned delayed
// write to the engine after forwardAfter.
type pageDelayProxy struct {
	engine  *httputil.ReverseProxy
	nodeID  string
	ordinal uint64
	// index limits the selected delayed write to this physical index.
	// An empty value matches every index.
	index   string
	delay   time.Duration
	started chan struct{}

	mutex     sync.Mutex
	delayed   bool
	heldFrom  time.Time
	heldUntil time.Time
	abandoned bool
	writes    []delayedPageWrite
	// forwardAfter sets the delay before the proxy sends an abandoned write
	// to the engine. forwardedAt records when the engine answered that write.
	// forwardStatus records the HTTP status of the answer.
	forwardAfter  time.Duration
	forwardedAt   time.Time
	forwardStatus int
}

// delayedPageBody is the part of a bulk page document the proxy reads.
type delayedPageBody struct {
	NodeID           string  `json:"node_id"`
	NodeRevision     string  `json:"node_revision"`
	PageOrdinal      uint64  `json:"page_ordinal"`
	SearchGeneration int64   `json:"search_generation"`
	PageText         *string `json:"page_text"`
}

func (proxy *pageDelayProxy) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if !strings.HasSuffix(request.URL.Path, "/_bulk") {
		proxy.engine.ServeHTTP(writer, request)
		return
	}

	body, err := io.ReadAll(request.Body)
	if err != nil {
		http.Error(writer, "read bulk body: "+err.Error(), http.StatusBadRequest)
		return
	}

	request.Body = io.NopCloser(bytes.NewReader(body))
	request.ContentLength = int64(len(body))
	var page delayedPageBody
	lines := bytes.Split(body, []byte("\n"))
	if len(lines) < 2 || json.Unmarshal(lines[1], &page) != nil || page.PageText == nil {
		proxy.engine.ServeHTTP(writer, request)
		return
	}

	now := time.Now()
	index := strings.TrimSuffix(strings.TrimPrefix(request.URL.Path, "/"), "/_bulk")
	proxy.mutex.Lock()
	proxy.writes = append(
		proxy.writes,
		delayedPageWrite{
			nodeID:     page.NodeID,
			ordinal:    page.PageOrdinal,
			revision:   page.NodeRevision,
			generation: page.SearchGeneration,
			received:   now,
			index:      index,
		},
	)
	hold := !proxy.delayed && page.NodeID == proxy.nodeID && page.PageOrdinal == proxy.ordinal &&
		(proxy.index == "" || proxy.index == index)
	if hold {
		proxy.delayed, proxy.heldFrom = true, now
		close(proxy.started)
	}

	proxy.mutex.Unlock()
	if hold && !proxy.wait(request.Context()) {
		proxy.forwardAbandoned(request)
		return
	}

	proxy.engine.ServeHTTP(writer, request)
}

// wait delays the held write and reports whether the client still waits.
func (proxy *pageDelayProxy) wait(ctx context.Context) bool {
	var timer <-chan time.Time
	if proxy.delay > 0 {
		timer = time.After(proxy.delay)
	}

	abandoned := false
	select {
	case <-ctx.Done():
		abandoned = true
	case <-timer:
	}

	proxy.mutex.Lock()
	proxy.heldUntil, proxy.abandoned = time.Now(), abandoned
	proxy.mutex.Unlock()

	return !abandoned
}

// target selects the page write the proxy delays.
func (proxy *pageDelayProxy) target(nodeID uuid.UUID, ordinal uint64) {
	proxy.mutex.Lock()
	defer proxy.mutex.Unlock()
	proxy.nodeID, proxy.ordinal = nodeID.String(), ordinal
}

// held returns the hold start and end and whether the client abandoned the
// held write. A zero end means the write is still held.
func (proxy *pageDelayProxy) held() (from, until time.Time, abandoned bool) {
	proxy.mutex.Lock()
	defer proxy.mutex.Unlock()

	return proxy.heldFrom, proxy.heldUntil, proxy.abandoned
}

// newDelayedMigrationEnv creates a migrationEnv with newMigrationEnv, then
// builds its adapter and production worker to use a TLS proxy for every
// engine request. env.Client reads the same engine directly. The function
// returns the environment and proxy. The proxy delays the first bulk write
// for the node and page ordinal selected by proxy.target. A positive delay
// forwards the write after that interval. A zero delay keeps the write open
// until the client abandons it.
func newDelayedMigrationEnv(
	t *testing.T,
	pageBytes int,
	delay time.Duration,
) (*migrationEnv, *pageDelayProxy) {
	t.Helper()
	env := newMigrationEnv(t, pageBytes)
	fixture := testenv.OpenSearchWithMemory(t, migrationEngineMemory)
	target, err := url.Parse(fixture.Endpoint)
	if err != nil {
		t.Fatalf("parse engine endpoint: %v", err)
	}

	engineCA := x509.NewCertPool()
	if !engineCA.AppendCertsFromPEM([]byte(fixture.CA)) {
		t.Fatal("engine CA is invalid")
	}

	proxy := &pageDelayProxy{
		engine: &httputil.ReverseProxy{
			Rewrite: func(outbound *httputil.ProxyRequest) { outbound.SetURL(target) },
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{RootCAs: engineCA, MinVersion: tls.VersionTLS12},
			},
		},
		nodeID:        "",
		ordinal:       0,
		index:         "",
		delay:         delay,
		started:       make(chan struct{}),
		mutex:         sync.Mutex{},
		delayed:       false,
		heldFrom:      time.Time{},
		heldUntil:     time.Time{},
		abandoned:     false,
		writes:        nil,
		forwardAfter:  0,
		forwardedAt:   time.Time{},
		forwardStatus: 0,
	}
	listener, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatalf("listen for the delay proxy: %v", err)
	}

	server := httptest.NewUnstartedServer(proxy)
	server.Listener = listener
	server.StartTLS()
	t.Cleanup(server.Close)
	proxyCA := pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: server.Certificate().Raw,
	})
	pass := fixture.Password
	adapter, err := search.New(
		t.Context(),
		search.Config{
			Endpoint:       server.URL,
			CA:             string(proxyCA),
			Username:       fixture.Username,
			Password:       pass,
			RequestTimeout: 2 * time.Minute,
			MaxRetries:     1,
		},
	)
	if err != nil {
		t.Fatalf("create delayed adapter: %v", err)
	}

	t.Cleanup(func() {
		if err := adapter.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("close delayed adapter: %v", err)
		}
	})
	env.Adapter = adapter
	env.Worker = env.newWorker(t, env.Stores)

	return env, proxy
}
