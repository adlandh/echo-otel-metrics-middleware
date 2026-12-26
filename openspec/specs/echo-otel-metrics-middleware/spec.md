## Purpose

Define the expected behavior, configuration surface, and documentation requirements for the Echo v5 OpenTelemetry metrics middleware.

## Requirements

### Requirement: Middleware records default HTTP metrics
The middleware SHALL record OpenTelemetry HTTP server metrics for each non-skipped Echo v5 request using default instruments for request count, request duration, request body size, response body size, and active requests. Completed request instruments, including response body size, SHALL record at most one measurement per request.

#### Scenario: Successful request records metrics
- **WHEN** a configured Echo v5 route handles a request successfully
- **THEN** the middleware records one completed request, one duration measurement, one request size measurement when known, one response size measurement when known, and active request state for the request lifetime

#### Scenario: Unknown request size is not recorded
- **WHEN** a request body is sent without a declared length, such as with chunked transfer encoding
- **THEN** the middleware records no request body size measurement for that request and still records the other completed-request metrics

#### Scenario: Multi-write response records one response size measurement
- **WHEN** a handler writes a response body in multiple chunks during one request
- **THEN** the middleware records one response body size measurement whose value is the final number of response body bytes sent for that request

#### Scenario: Handler error records metrics
- **WHEN** a downstream Echo handler returns an error
- **THEN** the middleware still records completed request metrics using the final response status available to Echo

#### Scenario: Error handler response size is included
- **WHEN** Echo's central error handler writes an error response body in a single write after the downstream handler returns an error
- **THEN** the middleware records one response body size measurement that includes the error-handler-written bytes

#### Scenario: HEAD request records an empty response body
- **WHEN** a `HEAD` request completes, with or without a handler error, even if the handler wrote a body
- **THEN** the middleware records exactly one response body size measurement with value 0

### Requirement: Middleware uses OpenTelemetry metrics APIs
The middleware SHALL emit metrics through OpenTelemetry `metric` instruments and SHALL NOT require Prometheus client collectors or an embedded scrape endpoint.

#### Scenario: Custom meter provider is used
- **WHEN** configuration provides a custom OpenTelemetry meter provider
- **THEN** the middleware creates instruments from that provider instead of relying on a concrete exporter or Prometheus registry

#### Scenario: No exporter is configured by middleware
- **WHEN** an application installs the middleware without configuring an OpenTelemetry SDK exporter
- **THEN** the middleware does not start a metrics endpoint or exporter on its own

### Requirement: Middleware provides bounded default attributes
The middleware SHALL attach bounded default attributes that identify HTTP method, route pattern, status code, normalized scheme, and error state without using raw URL paths, query strings, host headers, user IDs, client IPs, or other unbounded values by default. The HTTP method SHALL be recorded as received only when it is one of `CONNECT`, `DELETE`, `GET`, `HEAD`, `OPTIONS`, `PATCH`, `POST`, `PUT`, `QUERY`, or `TRACE`, and as `_OTHER` otherwise.

#### Scenario: Route pattern is recorded instead of raw path
- **WHEN** a request matches an Echo v5 route with path parameters
- **THEN** the route attribute uses the Echo v5 route pattern rather than the concrete request path

#### Scenario: Unmatched route avoids raw path
- **WHEN** a request does not resolve to an Echo route pattern
- **THEN** the middleware uses a bounded fallback route value and does not record the raw request path

#### Scenario: Unrecognized methods share one value
- **WHEN** clients send requests with several different unrecognized methods
- **THEN** both the active-request and completed-request metrics record the method attribute as `_OTHER` for all of them

### Requirement: Middleware is configurable
The middleware SHALL allow applications to configure meter provider, meter name, meter version, metric names, enabled instruments, skipped requests, and custom attribute extraction. Custom attribute extraction MUST be isolated from request handling failures: if an extractor panics, the middleware SHALL recover, log the recovered value through the configured Echo logger, omit custom attributes for that extraction, and continue request handling and default metric recording.

#### Scenario: Request is skipped
- **WHEN** a configured skipper matches the incoming Echo v5 context
- **THEN** the middleware calls the next handler without recording any metrics for that request

#### Scenario: Instrument is disabled
- **WHEN** configuration disables a specific default instrument
- **THEN** the middleware does not create or record that instrument while keeping other enabled instruments functional

#### Scenario: Disabled instrument remains disabled across partial options
- **WHEN** configuration disables a specific default instrument and a later option changes that instrument's name, description, or unit without explicitly enabling it
- **THEN** the middleware keeps that instrument disabled and does not create or record it

#### Scenario: Custom attributes are added
- **WHEN** configuration provides an attribute extraction function
- **THEN** the middleware adds the returned attributes to recorded measurements along with the default attributes

#### Scenario: Custom attribute extractor panic is isolated
- **WHEN** a configured attribute extraction function panics during a request
- **THEN** the middleware recovers the panic, logs the recovered value through the Echo logger, records default metrics without custom attributes from that failed extraction, and preserves the handler response

### Requirement: Middleware exposes an Echo-compatible handler
The middleware SHALL expose an API that can be installed with Echo v5's middleware registration flow and wraps `echo.HandlerFunc` from `github.com/labstack/echo/v5` without changing handler behavior.

#### Scenario: Handler response is preserved
- **WHEN** an application registers the middleware around an Echo v5 handler
- **THEN** requests and responses behave the same as they would without the middleware, aside from metrics side effects

#### Scenario: Middleware initializes with defaults
- **WHEN** an application creates middleware without custom configuration
- **THEN** the middleware initializes successfully with default metric names, instruments, and attribute behavior

### Requirement: Middleware behavior is tested and documented
The project SHALL include tests, godoc examples, and a `README.md` that together demonstrate default metrics, custom configuration, skipped requests, route pattern attributes, error handling, bounded custom attribute extraction, extension panic isolation, end-to-end OpenTelemetry SDK wiring with a concrete exporter, and use of the error-returning constructors with explicit error handling.

#### Scenario: Tests validate recorded data
- **WHEN** tests run with an in-memory OpenTelemetry metric reader
- **THEN** they verify the expected instruments and attributes are recorded for representative Echo v5 requests

#### Scenario: Tests validate defensive extension behavior
- **WHEN** tests run for custom attributes and instrument configuration
- **THEN** they verify extractor panic isolation, completed custom attributes are extracted once per request, and disabled instruments remain disabled across later partial options

#### Scenario: Example shows SDK wiring
- **WHEN** users read the godoc examples in `example_test.go`
- **THEN** they can see how to configure an OpenTelemetry meter provider separately from installing the Echo middleware

#### Scenario: README documents recorded instruments and attributes
- **WHEN** users read `README.md`
- **THEN** they find a table listing every default instrument with its name, kind, unit, and description, and a table listing every default attribute with its key and bounded value source

#### Scenario: README shows end-to-end exporter wiring
- **WHEN** users read `README.md`
- **THEN** they find at least one complete, copy-pasteable example that wires the middleware to an OpenTelemetry SDK meter provider with a concrete exporter so that recorded metrics are observable

#### Scenario: README documents skipper and bounded custom-attributes recipes
- **WHEN** users read `README.md`
- **THEN** they find a recipe showing how to install a `Skipper` to bypass instrumentation for selected routes, and a recipe showing how to attach custom attributes by mapping request-derived values through a bounded allowlist before recording them

#### Scenario: README warns against unbounded attributes
- **WHEN** users read `README.md`
- **THEN** they find an explicit warning, with concrete bounded-versus-unbounded examples, against using raw paths, query strings, host headers, client IP addresses, user IDs, or request-specific IDs as metric attributes

#### Scenario: Godoc examples back the README recipes
- **WHEN** users browse the package on `pkg.go.dev`
- **THEN** they find executable godoc examples for the default installation, custom meter provider wiring, skipper configuration, and bounded custom attribute extraction

#### Scenario: README demonstrates the error-returning constructor
- **WHEN** users read `README.md` near the constructor-variants reference
- **THEN** they find a copy-pasteable snippet that calls `New(...)` and handles the returned error explicitly with `if err != nil`, and prose noting when `NewWithConfig`/`NewRecorderWithConfig` with a programmatically built `Config` is preferable to the variadic-options form

#### Scenario: Godoc example backs the error-returning constructor recipe
- **WHEN** users browse the package on `pkg.go.dev`
- **THEN** they find an executable `ExampleNew` godoc example that constructs the middleware with `New(...)`, handles the returned error explicitly, and installs the resulting middleware on an Echo instance

### Requirement: Middleware records custom per-request metrics
The middleware SHALL allow applications to register zero or more custom metric recorders at initialization through the existing functional-options API. Each registered recorder MUST be invoked exactly once per non-skipped request, after the downstream handler has returned or panicked and the response status has been resolved, with the Echo context, the final status code, the handler error (nil on success, non-nil when the handler panicked), the measured request duration, and the same completed-request bounded attribute slice the default completed-request instruments receive for that request.

#### Scenario: Single recorder is invoked at request completion
- **WHEN** an application installs the middleware with a single custom recorder registered through the initialization option
- **THEN** the middleware invokes that recorder exactly once for the request, after the handler returns, with the final status, handler error, request duration, and the same attribute slice used by the default request count and duration instruments

#### Scenario: Recorder is invoked for a panicking request
- **WHEN** a handler panics and the panic passes through the middleware
- **THEN** each registered recorder is invoked exactly once with the recorded status and a non-nil error, and a panic inside a recorder does not replace the original panic

#### Scenario: Multiple recorders are invoked in registration order
- **WHEN** an application registers more than one custom recorder at initialization
- **THEN** the middleware invokes each recorder exactly once per request in the order they were registered

#### Scenario: Recorders share the default and custom attribute set
- **WHEN** the middleware is configured with a custom attribute extractor and one or more custom recorders
- **THEN** each recorder receives an attribute slice containing both the default attributes (HTTP method, route pattern, status code, normalized scheme, error state) and the additional attributes returned by the completed-request extractor call

#### Scenario: Completed custom attributes are extracted after handler completion
- **WHEN** a handler stores request-scoped context data before returning successfully and custom attributes are configured to read that data
- **THEN** the completed default instruments and custom recorders use custom attributes extracted after the handler has returned

#### Scenario: Completed custom attributes are extracted once
- **WHEN** a request completes successfully and custom attributes are configured
- **THEN** the middleware calls the extractor once for the completed-request metric path and reuses that custom attribute set for completed default instruments and custom recorders

#### Scenario: Skipped request bypasses custom recorders
- **WHEN** the configured skipper returns true for a request
- **THEN** the middleware does not invoke any custom recorder for that request, in addition to not recording default instruments

### Requirement: Middleware allows registering custom recorders after construction
The middleware SHALL provide a public, concurrency-safe API to register additional custom metric recorders after the middleware has been constructed and while it is serving requests. Recorders registered after construction MUST be invoked for all subsequent non-skipped requests under the same contract as recorders registered at initialization.

#### Scenario: Recorder added after construction is invoked on subsequent requests
- **WHEN** an application registers a custom recorder after middleware construction
- **THEN** every subsequent non-skipped request invokes that recorder under the same contract as recorders registered at initialization

#### Scenario: Concurrent registration and serving is safe
- **WHEN** an application registers a custom recorder while requests are being served concurrently
- **THEN** registration completes without data races and in-flight requests either invoke the new recorder or do not, but never observe a partial or corrupted recorder list

### Requirement: Middleware isolates custom recorder failures
The middleware SHALL recover from any panic raised by a custom recorder so that the panic neither aborts the request, prevents subsequent recorders from running, nor blocks the default instruments from recording. Recovered panics MUST be logged through the configured Echo logger so that operators can observe recorder failures.

#### Scenario: Panic in one recorder does not abort the request
- **WHEN** a custom recorder panics during a request
- **THEN** the request continues to a normal response, default instruments still record, and the response observed by the client is unchanged from the no-panic case

#### Scenario: Panic in one recorder does not skip subsequent recorders
- **WHEN** a custom recorder panics during a request and additional recorders are registered after it
- **THEN** the middleware invokes every subsequent recorder for that same request

#### Scenario: Recovered panics are logged
- **WHEN** a custom recorder panics during a request
- **THEN** the middleware logs the recovered value through the Echo logger at error level so that the failure is observable

### Requirement: Middleware exposes the configured meter
The middleware SHALL expose the configured OpenTelemetry `metric.Meter` so that applications can construct their own instruments under the same instrumentation scope (meter provider, meter name, meter version) without re-deriving them. The exposed meter MUST be the same meter used internally to create the default instruments.

#### Scenario: Application creates a custom instrument using the exposed meter
- **WHEN** an application retrieves the meter through the public accessor and creates a custom counter
- **THEN** the resulting counter is bound to the same meter provider, meter name, and meter version that the middleware uses for its default instruments

#### Scenario: Exposed meter is non-nil for default and custom configurations
- **WHEN** an application retrieves the meter from a middleware constructed with default configuration or with a custom meter provider
- **THEN** the returned meter is non-nil in both cases

### Requirement: Custom metrics extension preserves backward compatibility
The middleware SHALL keep the existing `Middleware()`, `New()`, and `NewWithConfig()` constructor signatures and behaviors unchanged. The custom-metrics extension MUST be additive only and MUST be reachable through a separate constructor that returns a richer value exposing post-construction registration and meter access.

#### Scenario: Existing constructors keep their signatures and behavior
- **WHEN** an application uses `Middleware()`, `New()`, or `NewWithConfig()` exactly as before this change
- **THEN** the constructors compile, return the same types, and behave identically to before, with no requirement to opt into the custom-metrics API

#### Scenario: Custom-metrics-aware constructor coexists with existing ones
- **WHEN** an application uses the custom-metrics-aware constructor to obtain post-construction registration and meter access
- **THEN** the resulting middleware behaves identically to one built with `New()` for default and recorder-free requests, and additionally supports recorder registration and meter retrieval

### Requirement: Custom-metrics behavior is documented and exemplified
The project SHALL include godoc examples and `README.md` content that demonstrate registering a custom recorder at initialization, registering a custom recorder after construction, retrieving the exposed meter to build a user-owned instrument, and the panic-isolation guarantee.

#### Scenario: Godoc example for initialization-time registration exists
- **WHEN** users browse the package on `pkg.go.dev`
- **THEN** they find an executable godoc example that registers a custom recorder at initialization and uses it to record a value through a user-defined instrument

#### Scenario: Godoc example for post-construction registration exists
- **WHEN** users browse the package on `pkg.go.dev`
- **THEN** they find an executable godoc example that constructs the middleware first and registers a custom recorder afterward

#### Scenario: README documents custom-metrics recipe and panic guarantee
- **WHEN** users read `README.md`
- **THEN** they find a recipe section that shows both registration paths, an explanation of the shared attribute set, a note that recorder panics are recovered and logged, and the meter accessor for building user-owned instruments

### Requirement: Recorded status matches the resolved response status
The middleware SHALL record the committed response status when the response is already committed. Otherwise, for a handler error, it SHALL record the status code the error carries, including when that error is wrapped, and SHALL record 500 when the error carries no status code.

#### Scenario: Unmatched route is recorded as 404
- **WHEN** a request matches no route and Echo responds with 404
- **THEN** the completed-request metrics record status code 404

#### Scenario: Disallowed method is recorded as 405
- **WHEN** a request uses a method that is not registered for a matching path and Echo responds with 405
- **THEN** the completed-request metrics record status code 405

#### Scenario: Predefined Echo error keeps its status
- **WHEN** a handler returns a predefined Echo error such as the unauthorized error
- **THEN** the completed-request metrics record that error's status code

#### Scenario: Application error with a status code keeps its status
- **WHEN** a handler returns an application-defined error that exposes an HTTP status code to Echo, directly or wrapped in another error
- **THEN** the completed-request metrics record that status code

#### Scenario: Error without a status code is recorded as 500
- **WHEN** a handler returns an error that carries no status code and the response is not committed
- **THEN** the completed-request metrics record status code 500

#### Scenario: Committed status wins over a later error
- **WHEN** a handler sends a response and then returns an error
- **THEN** the completed-request metrics record the status that was sent, with the error attribute set to true

### Requirement: Panicking requests are recorded
When a downstream panic passes through the middleware, the middleware SHALL record exactly one request count and one duration with the error attribute set to true, SHALL record body sizes under the same rules as for a handler error, SHALL return the active request count to its previous value, and SHALL let the original panic continue unchanged. The recorded status SHALL be the committed status, or 500 when nothing was committed.

#### Scenario: Panic recovered by an outer middleware
- **WHEN** a handler panics before responding and a recovery middleware registered outside this middleware turns the panic into a 500 response
- **THEN** one completed request is recorded with status code 500 and the error attribute set to true, and the active request count returns to 0

#### Scenario: Panic recovered by an inner middleware
- **WHEN** a handler panics and a recovery middleware registered inside this middleware converts the panic to an error
- **THEN** exactly one completed request is recorded, under the same rules as any handler error

#### Scenario: Panic after the response was committed
- **WHEN** a handler sends a 200 response and then panics
- **THEN** the completed request is recorded with status code 200 and the error attribute set to true

#### Scenario: Original panic value is preserved
- **WHEN** a handler panics with a given value
- **THEN** code outside the middleware that recovers the panic receives that same value

### Requirement: Request duration histogram uses second-scale buckets
The request duration instrument SHALL advise the bucket boundaries 0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, and 10 seconds. Bucket boundaries that the application configures in its OpenTelemetry SDK SHALL take precedence.

#### Scenario: Default boundaries are applied
- **WHEN** a request is recorded with an SDK that has no custom histogram configuration
- **THEN** the exported duration histogram uses the advised boundaries

#### Scenario: Renamed duration instrument keeps the boundaries
- **WHEN** configuration changes only the name of the duration instrument
- **THEN** the renamed histogram uses the advised boundaries

#### Scenario: Application view overrides the boundaries
- **WHEN** the application configures an SDK view with different explicit boundaries for the duration instrument
- **THEN** the exported duration histogram uses the application's boundaries

### Requirement: Metrics are verified against real HTTP responses
The project SHALL include automated tests that send requests over a real HTTP connection and compare the recorded status code and response body size with what the client received. These tests MUST NOT add dependencies to the library module.

#### Scenario: Status mismatch fails the tests
- **WHEN** the middleware records a status code different from the one the client received for a tested request
- **THEN** the test run fails

#### Scenario: In-flight request is observable
- **WHEN** metrics are collected while a handler is still running
- **THEN** the tests verify that the active request count is 1, and that it is 0 after the request completes

### Requirement: Exporter integration is verified end to end
The project SHALL include end-to-end tests, isolated in their own module, that serve requests through the middleware and verify the metrics scraped from a Prometheus endpoint. The tests MUST run without external services, and CI SHALL run them.

#### Scenario: Scraped metrics describe served requests
- **WHEN** a client sends requests to a parameterized route and to an unknown path, and then scrapes the metrics endpoint
- **THEN** the scrape output contains the request counter with the route pattern and status 200, the request counter with the unknown route and status 404, and second-scale duration buckets

#### Scenario: Skipped scrape endpoint is absent
- **WHEN** the application configures a skipper for the metrics endpoint and the endpoint is scraped twice
- **THEN** the second scrape contains no series for the metrics endpoint route

#### Scenario: Library users do not receive test dependencies
- **WHEN** an application adds the library module as a dependency
- **THEN** the end-to-end test dependencies are not part of the library's module requirements

### Requirement: README programs compile
Every complete Go program in `README.md` SHALL compile against the dependency versions the project tests with, and an automated check SHALL enforce this.

#### Scenario: Broken README program fails the check
- **WHEN** a complete program in `README.md` uses an identifier that does not exist in the tested Echo version
- **THEN** the automated check fails and identifies the compile error

### Requirement: Measurement limits are documented
`README.md` SHALL describe the cases where recorded values can differ from the wire response, and SHALL state which default instruments are not defined by the OpenTelemetry semantic conventions.

#### Scenario: Custom error handler limits are documented
- **WHEN** users read the error semantics section
- **THEN** they learn that a status chosen only inside a custom error handler is not visible to the middleware, that errors should carry their status code instead, and that an error body sent in several writes is measured up to the first write

#### Scenario: Unit override is documented
- **WHEN** users read the instrument configuration recipe
- **THEN** they learn that changing an instrument's unit changes only the label and does not convert recorded values
