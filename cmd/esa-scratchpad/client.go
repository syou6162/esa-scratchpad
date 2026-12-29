package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/syou6162/esa-go/esa"
)

type config struct {
	client     *esa.Client
	httpClient *http.Client
	token      string
	prefix     string
	postName   string
}

func loadConfig(stderr io.Writer) (config, error) {
	team, ok := os.LookupEnv("ESA_TEAM_NAME")
	if !ok {
		return config{}, missingEnv("ESA_TEAM_NAME", "your-team-name")
	}
	token, ok := os.LookupEnv("ESA_SCRATCHPAD_ACCESS_TOKEN")
	if !ok {
		return config{}, fmt.Errorf("%w\n      Get your token at https://%s.esa.io/user/tokens",
			missingEnv("ESA_SCRATCHPAD_ACCESS_TOKEN", "your-token-here"), team)
	}
	prefix, ok := os.LookupEnv("ESA_CATEGORY_PREFIX")
	if !ok {
		return config{}, missingEnv("ESA_CATEGORY_PREFIX", "日報/ラクガキ帳")
	}
	if err := validatePrefix(prefix); err != nil {
		return config{}, err
	}
	name, ok := os.LookupEnv("ESA_POST_NAME")
	if !ok {
		name = "ラクガキ帳"
	}
	httpClient := &http.Client{
		Transport: esaTransport{stderr},
		// リダイレクト先への添付ファイルの再送や、GETの成功をアップロード成功とみなすことを防ぐ。
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return config{
		client:     esa.NewClient(team, token, esa.WithHTTPClient(httpClient)),
		httpClient: httpClient,
		token:      token,
		prefix:     prefix,
		postName:   name,
	}, nil
}

func missingEnv(name, example string) error {
	return fmt.Errorf("Required environment variable %s is not set. Hint: export %s=%q", name, name, example)
}

type esaTransport struct {
	stderr io.Writer
}

const (
	apiTimeout    = time.Minute
	uploadTimeout = 5 * time.Minute
)

// 本文の読み取りが終わるまで通信の期限を有効にする。
type deadlineBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b deadlineBody) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}

var errRateLimit = errors.New("rate limit exceeded")

// esa-go のエラー文字列を解析せず、書き込みリクエストの HTTP ステータスを参照する。
type writeStatusKey struct{}

type writeStatus int

func (s writeStatus) rejected() bool {
	switch s {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
		http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusTooManyRequests:
		return true
	default:
		// 応答なし、5xx、成功応答の読み取り失敗では作成済みの可能性が残る。
		return false
	}
}

func (t esaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// 添付ファイルの送信先はアップロードポリシーで指定される。
	if req.URL.Scheme != "https" {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, errors.New("HTTPS以外の送信先は使用できません")
	}
	// esa-goは認証付きの記事・アップロードポリシーAPIと、
	// 認証を付けないストレージへのPOSTで同じhttp.Clientを使う。
	timeout := apiTimeout
	if req.Method == http.MethodPost && req.Header.Get("Authorization") == "" {
		timeout = uploadTimeout
	}
	ctx, cancel := context.WithTimeout(req.Context(), timeout)
	resp, err := http.DefaultTransport.RoundTrip(req.WithContext(ctx))
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.Body != nil {
		resp.Body = deadlineBody{ReadCloser: resp.Body, cancel: cancel}
	} else {
		cancel()
	}
	if status, ok := req.Context().Value(writeStatusKey{}).(*writeStatus); ok {
		*status = writeStatus(resp.StatusCode)
	}
	// esa-goはレスポンスヘッダーを公開しないため、APIの残量警告をここで出す。
	remaining, err := strconv.ParseUint(resp.Header.Get("X-RateLimit-Remaining"), 10, 64)
	if err == nil && remaining < 20 {
		fmt.Fprintln(t.stderr, "Warning: esa.io API rate limit remaining:", remaining)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		resp.Body.Close()
		return nil, errRateLimit
	}
	return resp, nil
}

func apiError(operation string, err error) error {
	if errors.Is(err, errRateLimit) {
		err = errRateLimit
	}
	return fmt.Errorf("API%sエラー: %w", operation, err)
}

// esa-go の改名は wip=false を固定し、本文更新では original_revision を
// 指定できない。この2操作は更新対象の項目を明示する。
func (cfg config) patchPost(ctx context.Context, number int, fields map[string]any) (*esa.Post, error) {
	body, err := json.Marshal(map[string]any{"post": fields})
	if err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("https://api.esa.io/v1/teams/%s/posts/%d", url.PathEscape(cfg.client.TeamName()), number)
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.token)
	req.Header.Set("Content-Type", "application/json")
	uncertain := fmt.Errorf("記事 #%d の更新結果を確認できません。再送せず list-revisions -p %d で履歴を確認してください。-c を使った場合は同じ値を指定してください", number, number)
	resp, err := cfg.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, errRateLimit) {
			return nil, errRateLimit
		}
		return nil, uncertain
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("status %d: %w", resp.StatusCode, uncertain)
	}
	var post esa.Post
	dec := json.NewDecoder(resp.Body)
	if dec.Decode(&post) != nil || dec.Decode(&struct{}{}) != io.EOF {
		return nil, uncertain
	}
	return &post, nil
}
