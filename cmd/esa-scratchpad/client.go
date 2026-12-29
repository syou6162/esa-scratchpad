package main

import (
	"bytes"
	"encoding/json"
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
	httpClient := &http.Client{Transport: esaTransport{stderr}, Timeout: 60 * time.Second}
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

func (t esaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	// esa-goはレスポンスヘッダーを公開しないため、Rust版と同じ残量警告をここで出す。
	remaining, err := strconv.ParseUint(resp.Header.Get("X-RateLimit-Remaining"), 10, 64)
	if err == nil && remaining < 20 {
		fmt.Fprintln(t.stderr, "Warning: esa.io API rate limit remaining:", remaining)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		resp.Body.Close()
		return nil, errRateLimit
	}
	if req.URL.Query().Has("q") && resp.StatusCode/100 == 2 {
		if err := validateSearchCount(resp); err != nil {
			return nil, err
		}
	}
	return resp, nil
}

// esa-goのSearchResult.TotalCountはintなので、欠落・nullと0を区別できない。
// 新規投稿の判断に使うため、デコード前に件数を確認し、同じ本文をesa-goに渡す。
func validateSearchCount(resp *http.Response) error {
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var result struct {
		TotalCount *int `json:"total_count"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.TotalCount == nil {
		return errors.New("検索結果に有効なtotal_countがありません")
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return nil
}

func apiError(operation string, err error) error {
	if errors.Is(err, errRateLimit) {
		err = errRateLimit
	}
	return fmt.Errorf("API%sエラー: %w", operation, err)
}
