package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/syou6162/esa-go/esa"
)

type config struct {
	client   *esa.Client
	prefix   string
	postName string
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
		Transport: esaTransport{stderr}, Timeout: 60 * time.Second,
		// リダイレクト先への画像の再送や、GETの成功をアップロード成功とみなすことを防ぐ。
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return config{
		client:   esa.NewClient(team, token, esa.WithHTTPClient(httpClient)),
		prefix:   prefix,
		postName: name,
	}, nil
}

func missingEnv(name, example string) error {
	return fmt.Errorf("Required environment variable %s is not set. Hint: export %s=%q", name, name, example)
}

type esaTransport struct {
	stderr io.Writer
}

var errRateLimit = errors.New("rate limit exceeded")

// esa-go のエラー文字列を解析せず、作成リクエスト自身の HTTP ステータスを参照する。
type createStatusKey struct{}

type createStatus int

func (s createStatus) rejected() bool {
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
	// 画像の送信先はアップロードポリシーで指定される。
	if req.URL.Scheme != "https" {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, errors.New("HTTPS以外の送信先は使用できません")
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if status, ok := req.Context().Value(createStatusKey{}).(*createStatus); ok {
		*status = createStatus(resp.StatusCode)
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
