package echotelmetrics

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// teapotError is an application error that exposes its status through
// echo.HTTPStatusCoder without being an *echo.HTTPError.
type teapotError struct{}

func (teapotError) Error() string { return "short and stout" }

func (teapotError) StatusCode() int { return http.StatusTeapot }

// wireResponse is what the client received over a real HTTP connection.
type wireResponse struct {
	status int
	body   []byte
}

func doRequest(t *testing.T, e *echo.Echo, method, path string, body io.Reader) wireResponse {
	t.Helper()

	server := httptest.NewServer(e)
	// Close waits for handlers to finish, so metrics are complete on return.
	defer server.Close()

	request, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, body)
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}

	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("sending request: %v", err)
	}
	defer response.Body.Close()

	received, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}

	return wireResponse{status: response.StatusCode, body: received}
}

func TestIntegration_MetricsMatchWireResponse(t *testing.T) {
	returning := func(err error) echo.HandlerFunc {
		return func(*echo.Context) error { return err }
	}

	tests := []struct {
		name       string
		method     string
		path       string
		handler    echo.HandlerFunc
		wantStatus int
		wantRoute  string
		wantError  bool
	}{
		{
			name:       "success",
			handler:    func(c *echo.Context) error { return c.String(http.StatusOK, "ok") },
			wantStatus: http.StatusOK,
		},
		{name: "unmatched_route", path: "/missing/42", wantStatus: http.StatusNotFound, wantRoute: unknownRoute, wantError: true},
		{name: "method_not_allowed", method: http.MethodDelete, wantStatus: http.StatusMethodNotAllowed, wantError: true},
		{name: "predefined_echo_error", handler: returning(echo.ErrUnauthorized), wantStatus: http.StatusUnauthorized, wantError: true},
		{name: "http_error", handler: returning(echo.NewHTTPError(http.StatusConflict, "conflict")), wantStatus: http.StatusConflict, wantError: true},
		{
			name:       "wrapped_http_error",
			handler:    returning(fmt.Errorf("wrapped: %w", echo.NewHTTPError(http.StatusBadRequest, "bad"))),
			wantStatus: http.StatusBadRequest,
			wantError:  true,
		},
		{name: "status_coder", handler: returning(teapotError{}), wantStatus: http.StatusTeapot, wantError: true},
		{
			name:       "wrapped_status_coder",
			handler:    returning(fmt.Errorf("wrapped: %w", teapotError{})),
			wantStatus: http.StatusTeapot,
			wantError:  true,
		},
		{name: "plain_error", handler: returning(errors.New("boom")), wantStatus: http.StatusInternalServerError, wantError: true},
		{
			name: "error_after_commit",
			handler: func(c *echo.Context) error {
				if err := c.String(http.StatusAccepted, "sent"); err != nil {
					return err
				}

				return errors.New("late")
			},
			wantStatus: http.StatusAccepted,
			wantError:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const defaultPath = "/resource/:id"

			e, reader := setupTest(t)
			if tt.handler == nil {
				tt.handler = returning(nil)
			}
			e.GET(defaultPath, tt.handler)

			wire := doRequest(t, e,
				cmp.Or(tt.method, http.MethodGet), cmp.Or(tt.path, "/resource/42"), http.NoBody)
			if wire.status != tt.wantStatus {
				t.Fatalf("wire status = %d, want %d", wire.status, tt.wantStatus)
			}

			requestCount := sumDataPoint[int64](t, collectMetrics(t, reader), defaultRequestCountName)
			if requestCount.Value != 1 {
				t.Fatalf("request count = %d, want 1", requestCount.Value)
			}
			assertAttribute(t, requestCount.Attributes, "http.response.status_code", int64(wire.status))
			assertAttribute(t, requestCount.Attributes, "http.route", cmp.Or(tt.wantRoute, defaultPath))
			assertAttribute(t, requestCount.Attributes, "error", tt.wantError)
			assertResponseSizeDatapoint(t, reader, len(wire.body))
		})
	}
}

// recoverPanics converts a panic to a handler error, like Echo's Recover
// middleware, and reports the recovered value. Echo's own version is covered in
// the e2e module because importing it adds a dependency.
func recoverPanics(recovered *any) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) (err error) {
			defer func() {
				if value := recover(); value != nil {
					*recovered = value
					err = fmt.Errorf("recovered: %v", value)
				}
			}()

			return next(c)
		}
	}
}

func TestIntegration_PanicIsRecorded(t *testing.T) {
	panicking := func(*echo.Context) error { panic("boom") }
	panickingAfterCommit := func(c *echo.Context) error {
		if err := c.String(http.StatusOK, "partial"); err != nil {
			return err
		}

		panic("boom")
	}

	tests := []struct {
		name         string
		handler      echo.HandlerFunc
		recoverInner bool
		wantStatus   int
	}{
		{name: "recovered_outside", handler: panicking, wantStatus: http.StatusInternalServerError},
		{name: "recovered_inside", handler: panicking, recoverInner: true, wantStatus: http.StatusInternalServerError},
		{name: "after_commit", handler: panickingAfterCommit, wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertPanicRecorded(t, tt.handler, tt.recoverInner, tt.wantStatus)
		})
	}
}

func assertPanicRecorded(t *testing.T, handler echo.HandlerFunc, recoverInner bool, wantStatus int) {
	t.Helper()

	var (
		recovered    any
		recorderErrs []error
	)

	reader, provider := newMeterProvider()
	metrics := Middleware(WithMeterProvider(provider), WithRecorder(
		func(*echo.Context, int, error, time.Duration, []attribute.KeyValue) {
			panic("recorder panic")
		},
		func(_ *echo.Context, _ int, err error, _ time.Duration, _ []attribute.KeyValue) {
			recorderErrs = append(recorderErrs, err)
		},
	))

	e := echo.New()
	if recoverInner {
		e.Use(metrics, recoverPanics(&recovered))
	} else {
		e.Use(recoverPanics(&recovered), metrics)
	}
	e.GET("/panic", handler)

	wire := doRequest(t, e, http.MethodGet, "/panic", http.NoBody)
	if wire.status != wantStatus {
		t.Fatalf("wire status = %d, want %d", wire.status, wantStatus)
	}
	if recovered != "boom" {
		t.Fatalf("recovered value = %v, want the original panic value", recovered)
	}
	if len(recorderErrs) != 1 || recorderErrs[0] == nil {
		t.Fatalf("recorder errors = %v, want exactly one non-nil error", recorderErrs)
	}

	collected := collectMetrics(t, reader)
	requestCount := sumDataPoint[int64](t, collected, defaultRequestCountName)
	if requestCount.Value != 1 {
		t.Fatalf("request count = %d, want 1", requestCount.Value)
	}
	assertAttribute(t, requestCount.Attributes, "http.response.status_code", int64(wire.status))
	assertAttribute(t, requestCount.Attributes, "error", true)

	if got := histogramDataPoint[float64](t, collected, defaultRequestDurationName).Count; got != 1 {
		t.Fatalf("duration count = %d, want 1", got)
	}
	if got := sumDataPoint[int64](t, collected, defaultActiveRequestsName).Value; got != 0 {
		t.Fatalf("active requests = %d, want 0", got)
	}
	assertResponseSizeDatapoint(t, reader, len(wire.body))
}

func TestIntegration_UnrecognizedMethodsShareOneSeries(t *testing.T) {
	e, reader := setupTest(t)
	e.GET("/resource", func(c *echo.Context) error { return c.NoContent(http.StatusOK) })

	doRequest(t, e, "FOO", "/resource", http.NoBody)
	doRequest(t, e, "BAR", "/resource", http.NoBody)

	metrics := collectMetrics(t, reader)
	// sumDataPoint fails unless there is exactly one series.
	requestCount := sumDataPoint[int64](t, metrics, defaultRequestCountName)
	if requestCount.Value != 2 {
		t.Fatalf("request count = %d, want 2", requestCount.Value)
	}
	assertAttribute(t, requestCount.Attributes, "http.request.method", "_OTHER")
	assertAttribute(t, sumDataPoint[int64](t, metrics, defaultActiveRequestsName).Attributes, "http.request.method", "_OTHER")
}

func TestNormalizeMethod(t *testing.T) {
	for _, method := range []string{
		"CONNECT", "DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT", "QUERY", "TRACE",
	} {
		if got := normalizeMethod(method); got != method {
			t.Errorf("normalizeMethod(%q) = %q, want it unchanged", method, got)
		}
	}

	for _, method := range []string{"", "get", "PROPFIND", "GET1"} {
		if got := normalizeMethod(method); got != otherMethod {
			t.Errorf("normalizeMethod(%q) = %q, want %q", method, got, otherMethod)
		}
	}
}

func TestRequestDurationBuckets(t *testing.T) {
	advised := []float64{0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10}
	custom := []float64{1, 2, 3}

	tests := []struct {
		name       string
		instrument string
		options    []sdkmetric.Option
		want       []float64
	}{
		{name: "default", instrument: defaultRequestDurationName, want: advised},
		{name: "renamed", instrument: "custom.duration", want: advised},
		{
			name:       "view_overrides",
			instrument: defaultRequestDurationName,
			options: []sdkmetric.Option{sdkmetric.WithView(sdkmetric.NewView(
				sdkmetric.Instrument{Name: defaultRequestDurationName},
				sdkmetric.Stream{Aggregation: sdkmetric.AggregationExplicitBucketHistogram{Boundaries: custom}},
			))},
			want: custom,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := sdkmetric.NewManualReader()
			provider := sdkmetric.NewMeterProvider(append(tt.options, sdkmetric.WithReader(reader))...)

			e := echo.New()
			e.Use(Middleware(
				WithMeterProvider(provider),
				WithRequestDuration(InstrumentConfig{Name: tt.instrument}),
			))
			e.GET("/", func(c *echo.Context) error { return c.NoContent(http.StatusOK) })
			serveGet(e, "/")

			got := histogramDataPoint[float64](t, collectMetrics(t, reader), tt.instrument).Bounds
			if !slices.Equal(got, tt.want) {
				t.Fatalf("bounds = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIntegration_RequestSizeIsRecordedOnlyWhenKnown(t *testing.T) {
	echoBody := func(c *echo.Context) error {
		body, err := io.ReadAll(c.Request().Body)
		if err != nil {
			return err
		}

		return c.String(http.StatusOK, string(body))
	}

	t.Run("chunked_body_is_skipped", func(t *testing.T) {
		e, reader := setupTest(t)
		e.POST("/upload", echoBody)

		// Wrapping hides the length, so the client uses chunked encoding.
		wire := doRequest(t, e, http.MethodPost, "/upload", io.MultiReader(strings.NewReader("payload")))
		if string(wire.body) != "payload" {
			t.Fatalf("body = %q, want %q", wire.body, "payload")
		}

		metrics := collectMetrics(t, reader)
		if data, ok := metrics[defaultRequestSizeName].Data.(metricdata.Histogram[int64]); ok && len(data.DataPoints) > 0 {
			t.Fatalf("request size was recorded for an unknown length: %v", data.DataPoints)
		}
		// These helpers fail when the metric is missing.
		sumDataPoint[int64](t, metrics, defaultRequestCountName)
		histogramDataPoint[float64](t, metrics, defaultRequestDurationName)
		assertResponseSizeDatapoint(t, reader, len(wire.body))
	})

	t.Run("empty_body_is_zero", func(t *testing.T) {
		e, reader := setupTest(t)
		e.POST("/upload", echoBody)
		doRequest(t, e, http.MethodPost, "/upload", http.NoBody)

		size := histogramDataPoint[int64](t, collectMetrics(t, reader), defaultRequestSizeName)
		if size.Count != 1 || size.Sum != 0 {
			t.Fatalf("request size count = %d, sum = %d, want 1 and 0", size.Count, size.Sum)
		}
	})
}

func TestIntegration_HeadRecordsEmptyResponse(t *testing.T) {
	writeBody := func(c *echo.Context) error { return c.String(http.StatusOK, "not sent for HEAD") }

	tests := []struct {
		name       string
		handler    echo.HandlerFunc
		wantStatus int
	}{
		{
			name:       "uncommitted_error",
			handler:    func(*echo.Context) error { return echo.ErrUnauthorized },
			wantStatus: http.StatusUnauthorized,
		},
		{
			name: "body_then_error",
			handler: func(c *echo.Context) error {
				return errors.Join(writeBody(c), errors.New("late"))
			},
			wantStatus: http.StatusOK,
		},
		{name: "body_without_error", handler: writeBody, wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, reader := setupTest(t)
			e.HEAD("/resource", tt.handler)

			wire := doRequest(t, e, http.MethodHead, "/resource", http.NoBody)
			if wire.status != tt.wantStatus {
				t.Fatalf("wire status = %d, want %d", wire.status, tt.wantStatus)
			}

			assertResponseSizeDatapoint(t, reader, len(wire.body))
		})
	}
}

func TestIntegration_ActiveRequestsDuringRequest(t *testing.T) {
	e, reader := setupTest(t)
	started := make(chan struct{})
	release := make(chan struct{})

	e.GET("/slow", func(c *echo.Context) error {
		close(started)
		<-release

		return c.NoContent(http.StatusOK)
	})

	done := make(chan struct{})

	go func() {
		defer close(done)
		serveGet(e, "/slow")
	}()

	<-started
	inFlight := sumDataPoint[int64](t, collectMetrics(t, reader), defaultActiveRequestsName).Value
	close(release)
	<-done

	if inFlight != 1 {
		t.Fatalf("active requests during request = %d, want 1", inFlight)
	}
	if got := sumDataPoint[int64](t, collectMetrics(t, reader), defaultActiveRequestsName).Value; got != 0 {
		t.Fatalf("active requests after request = %d, want 0", got)
	}
}
