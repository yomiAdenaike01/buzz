package aita

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sync/errgroup"
)

type client struct {
	accountId string
	token     string
}

func (c *client) load(story story, reader io.Reader, suffix string) (string, error) {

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
	if _, err := io.Copy(f, reader); err != nil {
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

func (c *client) runUpload(ctx context.Context, story story, suffix string) error {
	buf := new(bytes.Buffer)
	filename, err := c.load(story, buf, suffix)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("stories/%s/%s", story.Id, filepath.Base(filename))
	url := fmt.Sprintf(`https://api.cloudflare.com/client/v4/accounts/%s/r2/buckets/pipeline-artirfacts/objects/%s`, c.accountId, key)

	req, err := http.NewRequestWithContext(ctx, "PUT", url, buf)
	req.Header.Set("Content-Type", decideContentType(suffix))
	req.Header.Set("Authorization", "Bearer "+c.token)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	if res == nil {
		return errors.New("response is empty")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		data, err := io.ReadAll(res.Body)
		if err != nil {
			return err
		}
		slog.Error("failed to upload artifact", slog.Int("status-code", res.StatusCode), slog.String("res", string(data)))
		return errors.New("request failed")
	}
	return nil

}
func (c *client) Upload(ctx context.Context, stories []story) error {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(len(stories))
	for _, story := range stories {
		g.Go(func() error {
			for _, ext := range []string{"mp3", "json"} {
				timeout, cancel := context.WithTimeout(gctx, time.Minute*5)
				slog.Debug("running upload on story", slog.String("story-id", story.Id), slog.String("story-path", story.path))
				if err := c.runUpload(timeout, story, ext); err != nil {
					slog.Error("failed to upload", slog.String("story-id", story.Id), slog.Any("err", err))
					cancel()
					continue
				}
				cancel()
			}
			return nil
		})

	}
	return g.Wait()
}

func newUploadClient(token string, accountId string) *client {
	return &client{
		token:     token,
		accountId: accountId,
	}
}
