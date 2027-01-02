package r2

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"
)

type Client struct {
	token   string
	bucket  string
	logger  *slog.Logger
	baseUrl string
}

type listresponse struct {
	Success  bool     `json:"success"`
	Errors   []string `json:"errors"`
	Messages []string `json:"messages"`
	Result   []struct {
		Key string `json:"key"`
	} `json:"result"`
}

const (
	MAX_RETRIES = 3
	RETRY_DELAY = time.Second * 10
)

var (
	ERR_NOT_FOUND = errors.New("object not found")
)

func decideContentType(suffix string) string {
	if suffix == "mp3" {
		return "audio/mpeg"
	}
	return "application/json"
}
func (r *Client) applyDefaultHeaders(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+r.token)
}

func (r *Client) List(ctx context.Context) (listresponse, error) {
	r.logger.Debug("fetching bucket")
	var l listresponse
	url := fmt.Sprintf("%s/objects?per_page=1000", r.bucket)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return l, err
	}
	r.applyDefaultHeaders(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return l, err
	}
	if res == nil {
		return l, errors.New("response empty")
	}
	defer res.Body.Close()

	if err := json.NewDecoder(res.Body).Decode(&l); err != nil {
		return l, err
	}

	return l, nil
}

func (c *Client) runUpload(ctx context.Context, data []byte, key string) (string, error) {
	for attempt := 1; ; attempt++ {
		var url string
		uploadUrl := fmt.Sprintf(`%s/objects/%s`, c.bucket, key)

		req, err := http.NewRequestWithContext(ctx, "PUT", uploadUrl, bytes.NewReader(data))
		req.Header.Set("Content-Type", decideContentType(filepath.Ext(key)))
		req.Header.Set("Authorization", "Bearer "+c.token)
		if err != nil {
			return url, err
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return url, err
		}
		if res == nil {
			return url, errors.New("response is empty")
		}
		if res.StatusCode == http.StatusTooManyRequests && attempt < MAX_RETRIES {
			slog.Debug("TOO MANY REQUESTS, waiting to retry")
			select {
			case <-time.After(RETRY_DELAY):
			case <-ctx.Done():
				return url, nil
			}
			if res.Body != nil {
				res.Body.Close()
			}
			continue
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			data, err := io.ReadAll(res.Body)
			if err != nil {
				return url, err
			}
			slog.Error("failed to upload artifact", slog.Int("status-code", res.StatusCode), slog.String("res", string(data)))
			return url, errors.New("request failed")
		}
		url = fmt.Sprintf("%s/%s", c.baseUrl, key)
		return url, nil
	}

}
func (c *Client) Put(ctx context.Context, data []byte, key string) (string, error) {
	slog.Debug("uploading", slog.String("key", key), slog.String("bucket", c.bucket))
	url, err := c.runUpload(ctx, data, key)
	if err != nil {
		slog.Error("failed to upload", slog.String("key", key), slog.Any("err", err))
	}

	return url, nil
}

func (r *Client) Get(ctx context.Context, key string) ([]byte, error) {
	r.logger.Debug("fetching", slog.String("key", key))
	url := fmt.Sprintf("%s/objects/%s", r.bucket, key)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	r.applyDefaultHeaders(req)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		r.logger.Error("failed to fetch", slog.String("key", key))
		if res.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%w: key %s", ERR_NOT_FOUND, key)
		}
		return nil, fmt.Errorf("r2 %s %d: %s", key, res.StatusCode, data)
	}
	r.logger.Debug("succesfully fetched", slog.String("key", key))
	return data, nil

}

func (r *Client) Url(key string) string {
	return fmt.Sprintf("%s/%s", r.baseUrl, key)
}

type Config struct {
	Bearer    string
	PublicUrl string
	AccountId string
}

func New(bucketName string, cfg Config) *Client {
	return &Client{
		baseUrl: cfg.PublicUrl,
		token:   cfg.Bearer,
		logger:  slog.Default().With(slog.String("client", "r2")),
		bucket:  fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/r2/buckets/%s", cfg.AccountId, bucketName),
	}
}
