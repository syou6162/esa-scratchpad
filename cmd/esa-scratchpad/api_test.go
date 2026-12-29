package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	testToken               = "test-access-token"
	testURL                 = "https://demo.esa.io/posts/729"
	postsPath               = "/v1/teams/demo/posts"
	searchRequest           = "GET " + postsPath
	getRequest              = "GET " + postsPath + "/729"
	revisionsRequest        = getRequest + "/revisions"
	revisionRequest         = revisionsRequest + "/7"
	previousRevisionRequest = revisionsRequest + "/6"
	firstRevisionRequest    = revisionsRequest + "/1"
	createRequest           = "POST " + postsPath
	updateRequest           = "PATCH " + postsPath + "/729"
	rollbackRequest         = "POST " + postsPath + "/729/revisions/7/rollback"
)

// fakeESA は直前の POST/PATCH を記事番号による取得に反映する。
// searchBody だけを固定すれば検索インデックスの遅延を再現できる。
// APIの送信内容は esa-go の型を使わず、実際のJSONで検証する。
type fakeESA struct {
	requests                                  []string
	query                                     string
	newerChild                                bool
	post, lastWrite                           map[string]any
	mergeBody                                 func(body string, original map[string]any) string
	searchBody, updateBody                    string
	revisionBody, previousBody, revisionQuery string
	revisionStatus                            int
	searchReader                              io.Reader
	searchStatus, getStatus, writeStatus      int
	remaining                                 string
	networkErr                                error
	timeout                                   time.Duration
}

// CLIが使う通信をすべてメモリ内で受ける。環境変数とtransportを変えるため並列実行しない。
func setupCLI(t *testing.T) *fakeESA {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("ESA_TEAM_NAME", "demo")
	t.Setenv("ESA_SCRATCHPAD_ACCESS_TOKEN", testToken)
	t.Setenv("ESA_CATEGORY_PREFIX", "日報/ラクガキ帳")
	t.Setenv("ESA_POST_NAME", "")
	if err := os.Unsetenv("ESA_POST_NAME"); err != nil {
		t.Fatal(err)
	}
	api := &fakeESA{}
	old := http.DefaultTransport
	http.DefaultTransport = api
	t.Cleanup(func() { http.DefaultTransport = old })
	return api
}

func (api *fakeESA) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	if deadline, ok := r.Context().Deadline(); ok {
		api.timeout = time.Until(deadline)
	}
	request := r.Method + " " + r.URL.Path
	api.requests = append(api.requests, request)
	if r.URL.Scheme != "https" || r.URL.Host != "api.esa.io" || r.Header.Get("Authorization") != "Bearer "+testToken {
		return nil, errors.New("unexpected esa endpoint or authorization")
	}
	if api.networkErr != nil {
		return nil, api.networkErr
	}
	var reply any
	var raw string
	status := http.StatusOK
	switch request {
	case searchRequest:
		api.query = r.URL.Query().Get("q")
		if api.searchStatus != 0 {
			status = api.searchStatus
		}
		raw = api.searchBody
		posts := []map[string]any{}
		if api.post != nil {
			posts = append(posts, api.post)
		}
		if api.newerChild && strings.HasPrefix(api.query, "category:") {
			posts = []map[string]any{{"number": 730, "category": category + "/振り返り"}}
		}
		reply = map[string]any{"posts": posts, "total_count": len(posts)}
	case "GET " + postsPath + "/728":
		status = http.StatusNotFound
	case getRequest:
		reply = api.post
		if api.getStatus != 0 {
			status = api.getStatus
		} else if api.post == nil {
			status = http.StatusNotFound
		}
	case revisionsRequest, revisionRequest, previousRevisionRequest, firstRevisionRequest:
		api.revisionQuery = r.URL.RawQuery
		raw = api.revisionBody
		if request == previousRevisionRequest {
			raw = api.previousBody
		}
		if api.revisionStatus != 0 {
			status = api.revisionStatus
		} else if raw == "" {
			status = http.StatusNotFound
		}
	case createRequest, updateRequest, rollbackRequest:
		if api.writeStatus != 0 {
			status = api.writeStatus
		}
		if r.Header.Get("Content-Type") != "application/json" || r.Body == nil {
			return nil, errors.New("missing JSON payload")
		}
		var payload map[string]map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			return nil, err
		}
		if len(payload) != 1 || payload["post"] == nil {
			return nil, errors.New("missing post")
		}
		api.lastWrite = payload["post"]
		if request == rollbackRequest {
			raw = api.updateBody
			break
		}
		if status < 300 {
			if request == createRequest {
				api.post = map[string]any{"number": 729, "url": testURL, "updated_by": map[string]any{"screen_name": "editor"}}
			}
			if api.post == nil {
				return nil, errors.New("update without existing post")
			}
			fields := maps.Clone(api.lastWrite)
			original, _ := fields["original_revision"].(map[string]any)
			delete(fields, "original_revision")
			if api.mergeBody != nil {
				fields["body_md"] = api.mergeBody(fields["body_md"].(string), original)
			}
			maps.Copy(api.post, fields)
			rev, _ := api.post["revision_number"].(int)
			api.post["revision_number"] = rev + 1
		}
		if request == updateRequest && status < 300 {
			raw = api.updateBody
		}
		reply = api.post
	default:
		return nil, fmt.Errorf("unexpected request: %s", request)
	}
	if status >= 400 {
		reply = map[string]string{"error": "test response"}
	}
	if raw == "" {
		data, err := json.Marshal(reply)
		if err != nil {
			return nil, err
		}
		raw = string(data)
	}
	h := http.Header{}
	if api.remaining != "" {
		h.Set("X-RateLimit-Remaining", api.remaining)
	}
	var body io.Reader = strings.NewReader(raw)
	if request == searchRequest && api.searchReader != nil {
		body = api.searchReader
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(body), Request: r}, nil
}

func (api *fakeESA) wantRequests(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(api.requests, want) {
		t.Fatalf("requests = %v, want %v", api.requests, want)
	}
}

func invoke(t *testing.T, wantCode int, args ...string) (string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := run(args, &out, &errs)
	if strings.Contains(out.String()+errs.String(), testToken) {
		t.Fatal("credentials present in output")
	}
	if code != wantCode || (code != 0 && out.Len() != 0) {
		t.Fatalf("run(%q) = %d, want %d, stdout=%q stderr=%q", args, code, wantCode, out.String(), errs.String())
	}
	return out.String(), errs.String()
}
