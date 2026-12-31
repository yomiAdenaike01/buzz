package aita

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
)

type r2 struct {
	token         string
	bucket        string
	logger        *slog.Logger
	bucketbaseUrl string
}

type listresponse struct {
	Success  bool     `json:"success"`
	Errors   []string `json:"errors"`
	Messages []string `json:"messages"`
	Result   []struct {
		Key string `json:"key"`
	} `json:"result"`
}

func (c *r2) load(story story, w io.Writer, suffix string) (string, error) {

	glob := filepath.Dir(story.path) + "/" + fmt.Sprintf("*.%s", suffix)
	matches, err := filepath.Glob(glob)
	if err != nil {
		return "", err
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("too many mp3 files in dir %s", story.path)
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("no many mp3 files in dir %s", story.path)
	}
	transcription := matches[0]
	f, err := os.Open(transcription)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(w, f); err != nil {
		return "", err
	}
	return f.Name(), nil

}

func decideContentType(suffix string) string {
	if suffix == "mp3" {
		return "audio/mpeg"
	}
	return "application/json"
}
func (r *r2) applyDefaultHeaders(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+r.token)
}
func (r *r2) list(ctx context.Context) (listresponse, error) {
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

func (c *r2) runUpload(ctx context.Context, story story, suffix string, index int) (string, error) {
	var url string
	for attempt := 1; ; attempt++ {

		buf := new(bytes.Buffer)
		filename, err := c.load(story, buf, suffix)
		if err != nil {
			return url, err
		}
		key := fmt.Sprintf("stories/%s/%s", story.Id, filepath.Base(filename))
		url := fmt.Sprintf(`%s/objects/%s`, c.bucket, key)

		req, err := http.NewRequestWithContext(ctx, "PUT", url, buf)
		req.Header.Set("Content-Type", decideContentType(suffix))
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
			case <-time.After(time.Duration(RETRY_DELAY) * time.Duration(attempt*index)):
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
		url = fmt.Sprintf("%s/%s", c.bucketbaseUrl, key)
		return url, nil
	}

}
func (c *r2) Upload(ctx context.Context, stories []story) ([]string, error) {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(3)
	var mu sync.Mutex
	urls := make([]string, 0, len(stories)*2)
	for index, story := range stories {
		g.Go(func() error {
			for _, ext := range []string{"mp3", "json"} {
				timeout, cancel := context.WithTimeout(gctx, time.Minute*5)
				slog.Debug("running upload on story", slog.String("story-id", story.Id), slog.String("story-path", story.path))
				url, err := c.runUpload(timeout, story, ext, index)
				if err != nil {
					slog.Error("failed to upload", slog.String("story-id", story.Id), slog.Any("err", err))
					cancel()
					continue
				}
				mu.Lock()
				urls = append(urls, url)
				mu.Unlock()
				cancel()
			}
			return nil
		})

	}
	err := g.Wait()
	if err != nil {
		return nil, err
	}
	return urls, nil
}

func (r *r2) get(ctx context.Context, key string) ([]byte, error) {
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
		return nil, fmt.Errorf("r2 %s %d: %s", key, res.StatusCode, data)
	}
	r.logger.Debug("succesfully fetched", slog.String("key", key))
	return data, nil

}

type r2Config struct {
	bearer    string
	publicUrl string
	accountId string
}

func newR2Client(cfg r2Config) *r2 {
	return &r2{
		bucketbaseUrl: cfg.publicUrl,
		token:         cfg.bearer,
		logger:        slog.Default().With(slog.String("client", "r2")),
		bucket:        fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/r2/buckets/processed-stories", cfg.accountId),
	}
}
