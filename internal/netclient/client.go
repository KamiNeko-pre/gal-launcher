package netclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"gal-launcher-v2/internal/domain"
)

func (c *Client) executeAttempt(
	ctx context.Context,
	method string,
	target *url.URL,
	bodyBytes []byte,
	headers map[string]string,
	timeout time.Duration,
	route routeAttempt,
) ([]byte, int, http.Header, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var bodyReader io.Reader
	if bodyBytes != nil {
		bodyReader = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, target.String(), bodyReader)
	if err != nil {
		return nil, 0, nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent())
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := route.client.Do(req)
	if err != nil {
		return nil, 0, nil, err
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, c.cfg.MaxResponseBytes+1)
	payload, err := io.ReadAll(limited)
	if err != nil {
		return nil, resp.StatusCode, resp.Header, err
	}
	if int64(len(payload)) > c.cfg.MaxResponseBytes {
		return nil, resp.StatusCode, resp.Header, fmt.Errorf("response body exceeded %d bytes", c.cfg.MaxResponseBytes)
	}
	return payload, resp.StatusCode, resp.Header, nil
}

func encodeRequestBody(body any, headers map[string]string, host string) ([]byte, *Outcome) {
	if body == nil {
		return nil, nil
	}
	switch v := body.(type) {
	case []byte:
		return v, nil
	case string:
		return []byte(v), nil
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			out := Outcome{
				Status: domain.NetStatusParseError,
				Diagnostic: Diagnostic{
					Host:      host,
					ErrorKind: "marshal",
					Message:   SanitizeDiagnosticMessage(err.Error()),
				},
				Err: err,
			}
			return nil, &out
		}
		if _, ok := headers["Content-Type"]; !ok {
			headers["Content-Type"] = "application/json"
		}
		return encoded, nil
	}
}

// FetchBytes performs an HTTP request with bounded body reading, domain concurrency
// limiting, proxy->direct->env fallback, and exponential backoff on 429/5xx.
func (c *Client) FetchBytes(
	ctx context.Context,
	method string,
	rawURL string,
	body any,
	opts domain.NetRequestOptions,
) ([]byte, http.Header, Outcome) {
	host := SanitizeHost(rawURL)
	target, err := url.Parse(rawURL)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return nil, nil, Outcome{
			Status:     domain.NetStatusNetworkErr,
			Diagnostic: Diagnostic{Host: host, ErrorKind: "invalid_url", Message: "invalid request URL"},
			Err:        fmt.Errorf("invalid URL"),
		}
	}

	headers := make(map[string]string, len(opts.Headers)+1)
	for k, v := range opts.Headers {
		headers[k] = v
	}
	bodyBytes, encErrOut := encodeRequestBody(body, headers, host)
	if encErrOut != nil {
		return nil, nil, *encErrOut
	}

	if ctx.Err() != nil {
		return nil, nil, Outcome{
			Status:     domain.NetStatusCancelled,
			Diagnostic: Diagnostic{Host: host, ErrorKind: "cancelled", Message: "request cancelled"},
			Err:        ctx.Err(),
		}
	}

	release, err := c.cfg.Limiter.Acquire(ctx, rawURL, c.cfg.MaxConcurrentPerHost)
	if err != nil {
		return nil, nil, Outcome{
			Status:     domain.NetStatusCancelled,
			Diagnostic: Diagnostic{Host: host, ErrorKind: "cancelled", Message: "request cancelled while waiting for domain slot"},
			Err:        err,
		}
	}
	defer release()

	timeout := c.effectiveTimeout(opts)
	maxRetries := c.effectiveRetries(opts)
	routes := c.resolveRoutes(ctx, target)

	var lastOutcome Outcome
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if ctx.Err() != nil {
			return nil, nil, Outcome{
				Status:     domain.NetStatusCancelled,
				Diagnostic: Diagnostic{Host: host, Attempts: attempt, ErrorKind: "cancelled", Message: "request cancelled"},
				Err:        ctx.Err(),
			}
		}

		var (
			respBody   []byte
			httpStatus int
			respHeader http.Header
			reqErr     error
			usedRoute  RouteKind
		)

		for _, route := range routes {
			usedRoute = route.kind
			respBody, httpStatus, respHeader, reqErr = c.executeAttempt(ctx, method, target, bodyBytes, headers, timeout, route)
			if reqErr == nil {
				break
			}
			if ctx.Err() != nil {
				return nil, nil, Outcome{
					Status:     domain.NetStatusCancelled,
					Diagnostic: Diagnostic{Host: host, Route: usedRoute, Attempts: attempt + 1, ErrorKind: "cancelled", Message: "request cancelled"},
					Err:        ctx.Err(),
				}
			}
			if !IsTransportFailure(reqErr) {
				break
			}
		}

		if reqErr == nil && httpStatus >= 200 && httpStatus < 300 {
			return respBody, respHeader, Outcome{
				Status:     domain.NetStatusSuccess,
				HTTPStatus: httpStatus,
				Diagnostic: Diagnostic{Host: host, Route: usedRoute, HTTPStatus: httpStatus, Attempts: attempt + 1},
			}
		}

		if reqErr == nil && httpStatus == http.StatusTooManyRequests {
			retryAfter := parseRetryAfter(respHeader)
			lastOutcome = Outcome{
				Status:            domain.NetStatusRateLimited,
				HTTPStatus:        httpStatus,
				RetryAfterSeconds: retryAfter,
				Diagnostic: Diagnostic{
					Host: host, Route: usedRoute, HTTPStatus: httpStatus,
					Attempts: attempt + 1, RetryAfterSeconds: retryAfter,
					ErrorKind: "rate_limit", Message: "HTTP 429 rate limited",
				},
				Err: fmt.Errorf("HTTP 429"),
			}
			if attempt < maxRetries {
				const maxRetryAfterDelay = 30 * time.Second
				delay := c.cfg.BaseBackoff << attempt
				if retryAfter > 0 {
					ra := time.Duration(retryAfter) * time.Second
					if ra > maxRetryAfterDelay {
						ra = maxRetryAfterDelay
					}
					if ra > delay {
						delay = ra
					}
				}
				if sleepErr := c.cfg.Sleep(ctx, delay); sleepErr != nil {
					return nil, nil, Outcome{
						Status:     domain.NetStatusCancelled,
						Diagnostic: Diagnostic{Host: host, Route: usedRoute, Attempts: attempt + 1, ErrorKind: "cancelled", Message: "cancelled during rate-limit backoff"},
						Err:        sleepErr,
					}
				}
				continue
			}
			return nil, respHeader, lastOutcome
		}

		if reqErr == nil {
			lastOutcome = Outcome{
				Status:     domain.NetStatusNetworkErr,
				HTTPStatus: httpStatus,
				Diagnostic: Diagnostic{
					Host: host, Route: usedRoute, HTTPStatus: httpStatus,
					Attempts: attempt + 1, ErrorKind: "http_status", Message: fmt.Sprintf("HTTP %d", httpStatus),
				},
				Err: fmt.Errorf("HTTP %d", httpStatus),
			}
			if httpStatus >= 500 && attempt < maxRetries {
				if sleepErr := c.cfg.Sleep(ctx, c.cfg.BaseBackoff<<attempt); sleepErr != nil {
					return nil, nil, Outcome{
						Status:     domain.NetStatusCancelled,
						Diagnostic: Diagnostic{Host: host, Route: usedRoute, Attempts: attempt + 1, ErrorKind: "cancelled", Message: "cancelled during backoff"},
						Err:        sleepErr,
					}
				}
				continue
			}
			return respBody, respHeader, lastOutcome
		}

		errKind := "transport"
		if errors.Is(reqErr, context.DeadlineExceeded) {
			errKind = "timeout"
		}
		lastOutcome = Outcome{
			Status:     domain.NetStatusNetworkErr,
			HTTPStatus: httpStatus,
			Diagnostic: Diagnostic{
				Host: host, Route: usedRoute, HTTPStatus: httpStatus,
				Attempts: attempt + 1, ErrorKind: errKind, Message: SanitizeDiagnosticMessage(reqErr.Error()),
			},
			Err: reqErr,
		}
		if attempt < maxRetries && IsTransportFailure(reqErr) {
			if sleepErr := c.cfg.Sleep(ctx, c.cfg.BaseBackoff<<attempt); sleepErr != nil {
				return nil, nil, Outcome{
					Status:     domain.NetStatusCancelled,
					Diagnostic: Diagnostic{Host: host, Route: usedRoute, Attempts: attempt + 1, ErrorKind: "cancelled", Message: "cancelled during retry backoff"},
					Err:        sleepErr,
				}
			}
			continue
		}
		return nil, respHeader, lastOutcome
	}

	return nil, nil, lastOutcome
}

// FetchText executes FetchBytes and returns the response body as a UTF-8 string.
func (c *Client) FetchText(ctx context.Context, method, rawURL string, body any, opts domain.NetRequestOptions) (string, http.Header, Outcome) {
	data, headers, outcome := c.FetchBytes(ctx, method, rawURL, body, opts)
	return string(data), headers, outcome
}

// RequestJSON executes an HTTP request and unmarshals JSON into out, returning
// NetStatusParseError on invalid JSON payloads.
func (c *Client) RequestJSON(ctx context.Context, method, rawURL string, body any, opts domain.NetRequestOptions, out any) Outcome {
	data, _, outcome := c.FetchBytes(ctx, method, rawURL, body, opts)
	if !outcome.OK() || out == nil {
		return outcome
	}
	if err := json.Unmarshal(data, out); err != nil {
		return Outcome{
			Status:     domain.NetStatusParseError,
			HTTPStatus: outcome.HTTPStatus,
			Diagnostic: Diagnostic{
				Host: outcome.Diagnostic.Host, Route: outcome.Diagnostic.Route,
				HTTPStatus: outcome.HTTPStatus, Attempts: outcome.Diagnostic.Attempts,
				ErrorKind: "parse", Message: SanitizeDiagnosticMessage(err.Error()),
			},
			Err: err,
		}
	}
	return outcome
}
