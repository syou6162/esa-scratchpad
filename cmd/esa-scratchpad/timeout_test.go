package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type timeoutRoundTripper func(*http.Request) (*http.Response, error)

func (f timeoutRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type waitForDeadline struct {
	ctx context.Context
}

func (b waitForDeadline) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func (b waitForDeadline) Close() error { return nil }

func TestRequestDeadlines(t *testing.T) {
	for _, tc := range []struct {
		name, method, url, auth string
		timeout                 time.Duration
	}{
		{"get post", http.MethodGet, "https://api.esa.io/v1/teams/demo/posts/729", testToken, time.Minute},
		{"create post", http.MethodPost, "https://api.esa.io/v1/teams/demo/posts", testToken, time.Minute},
		{"upload policy", http.MethodPost, "https://api.esa.io/v1/teams/demo/attachments/policies", testToken, time.Minute},
		{"storage upload", http.MethodPost, "https://storage.example.com/files", "", 5 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				setupCLI(t)
				cfg, err := loadConfig(io.Discard)
				if err != nil {
					t.Fatal(err)
				}
				http.DefaultTransport = timeoutRoundTripper(func(req *http.Request) (*http.Response, error) {
					deadline, ok := req.Context().Deadline()
					if !ok || time.Until(deadline) != tc.timeout {
						t.Fatalf("timeout=%v, want %v", time.Until(deadline), tc.timeout)
					}
					// 90秒かかる送信を仮想時計で再現する。APIは途中で打ち切り、
					// ストレージへの送信にはより長い期限が適用される。
					select {
					case <-req.Context().Done():
						return nil, req.Context().Err()
					case <-time.After(90 * time.Second):
						return &http.Response{StatusCode: http.StatusOK, Body: waitForDeadline{req.Context()}}, nil
					}
				})
				req, err := http.NewRequest(tc.method, tc.url, nil)
				if err != nil {
					t.Fatal(err)
				}
				if tc.auth != "" {
					req.Header.Set("Authorization", tc.auth)
				}
				start := time.Now()
				resp, err := cfg.httpClient.Do(req)
				if tc.auth != "" {
					if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Minute {
						t.Fatalf("API elapsed=%v err=%v", time.Since(start), err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				if time.Since(start) != 90*time.Second {
					t.Fatalf("storage elapsed=%v", time.Since(start))
				}
				// ヘッダー受信後も同じ期限まで本文を読み取れる。
				if _, err := io.ReadAll(resp.Body); !errors.Is(err, context.DeadlineExceeded) ||
					time.Since(start) != 5*time.Minute {
					t.Fatalf("storage response elapsed=%v err=%v", time.Since(start), err)
				}
			})
		})
	}
}

func TestResponseCloseCancelsRequest(t *testing.T) {
	setupCLI(t)
	cfg, err := loadConfig(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var ctx context.Context
	http.DefaultTransport = timeoutRoundTripper(func(req *http.Request) (*http.Response, error) {
		ctx = req.Context()
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	resp, err := cfg.httpClient.Get("https://api.esa.io/v1/teams/demo/posts/729")
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatalf("request canceled before reading response: %v", ctx.Err())
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("request after close: %v", ctx.Err())
	}
}
