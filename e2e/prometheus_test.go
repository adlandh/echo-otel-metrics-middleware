// Package e2e verifies the middleware together with a real exporter. It is a
// separate module so that library users do not inherit its dependencies.
package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	echotelmetrics "github.com/adlandh/echo-otel-metrics-middleware"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	prometheusexporter "go.opentelemetry.io/otel/exporters/prometheus"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
)

const uncompressedSize = 10_000

func newServer(t *testing.T) *httptest.Server {
	t.Helper()

	registry := prometheus.NewRegistry()

	exporter, err := prometheusexporter.New(prometheusexporter.WithRegisterer(registry))
	if err != nil {
		t.Fatalf("creating exporter: %v", err)
	}

	e := echo.New()
	e.Use(
		middleware.Recover(),
		echotelmetrics.Middleware(
			echotelmetrics.WithMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(exporter))),
			echotelmetrics.WithSkipper(func(c *echo.Context) bool {
				return c.Request().URL.Path == "/metrics"
			}),
		),
	)
	e.GET("/users/:id", func(c *echo.Context) error { return c.String(http.StatusOK, "ok") })
	e.GET("/panic", func(*echo.Context) error { panic("boom") })
	e.GET("/compressed", func(c *echo.Context) error {
		return c.String(http.StatusOK, strings.Repeat("a", uncompressedSize))
	}, middleware.Gzip())
	e.GET("/metrics", echo.WrapHandler(promhttp.HandlerFor(registry, promhttp.HandlerOpts{})))

	server := httptest.NewServer(e)
	t.Cleanup(server.Close)

	return server
}

func get(t *testing.T, server *httptest.Server, path string, wantStatus int) string {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+path, http.NoBody)
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}

	if path == "/compressed" {
		// Setting the header explicitly stops the client from decompressing the body.
		request.Header.Set("Accept-Encoding", "gzip")
	}

	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	if response.StatusCode != wantStatus {
		t.Fatalf("GET %s status = %d, want %d", path, response.StatusCode, wantStatus)
	}

	return string(body)
}

// assertSample checks that exactly one scraped series has the given name and
// label pairs, and that it has the wanted value.
func assertSample(t *testing.T, scrape, name string, want int, labels ...string) {
	t.Helper()

	var matches []string

series:
	for line := range strings.Lines(scrape) {
		if !strings.HasPrefix(line, name+"{") {
			continue
		}

		for _, label := range labels {
			if !strings.Contains(line, label) {
				continue series
			}
		}

		matches = append(matches, strings.TrimSpace(line))
	}

	if len(matches) != 1 {
		t.Fatalf("%s%v matched %d series, want 1:\n%s", name, labels, len(matches), scrape)
	}

	if !strings.HasSuffix(matches[0], "} "+strconv.Itoa(want)) {
		t.Fatalf("sample = %s, want value %d", matches[0], want)
	}
}

func TestPrometheusScrape(t *testing.T) {
	server := newServer(t)

	get(t, server, "/users/1", http.StatusOK)
	get(t, server, "/users/2", http.StatusOK)
	get(t, server, "/missing/42", http.StatusNotFound)
	get(t, server, "/panic", http.StatusInternalServerError)

	compressed := get(t, server, "/compressed", http.StatusOK)
	if len(compressed) >= uncompressedSize {
		t.Fatalf("response is %d bytes, want it compressed", len(compressed))
	}

	get(t, server, "/metrics", http.StatusOK)
	scrape := get(t, server, "/metrics", http.StatusOK)

	const (
		count        = "http_server_request_count_total"
		responseSize = "http_server_response_body_size_bytes_sum"
	)

	assertSample(t, scrape, count, 2, `http_route="/users/:id"`, `http_response_status_code="200"`, `error="false"`)
	assertSample(t, scrape, count, 1, `http_route="unknown"`, `http_response_status_code="404"`)
	assertSample(t, scrape, count, 1, `http_route="/panic"`, `http_response_status_code="500"`, `error="true"`)
	assertSample(t, scrape, responseSize, len(compressed), `http_route="/compressed"`)

	if !strings.Contains(scrape, `le="0.005"`) {
		t.Errorf("duration buckets are not second-scale:\n%s", scrape)
	}

	if strings.Contains(scrape, `http_route="/metrics"`) {
		t.Errorf("skipped scrape endpoint was recorded:\n%s", scrape)
	}
}
