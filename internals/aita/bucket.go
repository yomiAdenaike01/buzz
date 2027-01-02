package aita

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/yomiAdenaike01/buzz-core/internals/r2"
	"golang.org/x/sync/errgroup"
)

type bucket struct {
	client *r2.Client
	dir    string
}

func (c *bucket) getIndexContents(ctx context.Context) (entries []IndexEntry, err error) {
	data, err := c.client.Get(ctx, "stories/index.json")
	if err != nil {
		if errors.Is(err, r2.ERR_NOT_FOUND) {
			return nil, nil
		}
		return nil, err
	}
	err = json.NewDecoder(bytes.NewReader(data)).Decode(&entries)
	return
}

func (c *bucket) load(story story, w io.Writer, suffix string) (string, error) {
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

func (c *bucket) paramsFromFile(story story, suffix string) (string, []byte, error) {
	buf := new(bytes.Buffer)
	filename, err := c.load(story, buf, suffix)
	if err != nil {
		return "", nil, err
	}
	key := fmt.Sprintf("%s/%s/%s", c.dir, story.Id, filepath.Base(filename))
	return key, buf.Bytes(), nil

}
func (c *bucket) putIndex(ctx context.Context, data []byte) (string, error) {
	return c.client.Put(ctx, data, "stories/index.json")
}
func (c *bucket) upload(ctx context.Context, stories []story) ([]string, error) {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(3)
	var mu sync.Mutex
	urls := make([]string, 0, len(stories)*2)
	for _, story := range stories {
		g.Go(func() error {
			for _, ext := range []string{"mp3", "json"} {
				slog.Debug("running upload on story", slog.String("story-id", story.Id), slog.String("story-path", story.path))
				key, fileContents, err := c.paramsFromFile(story, ext)
				if err != nil {
					continue
				}
				url, err := c.client.Put(gctx, fileContents, key)
				if err != nil {
					slog.Error("failed to upload", slog.String("story-id", story.Id), slog.Any("err", err))
					continue
				}
				mu.Lock()
				urls = append(urls, url)
				mu.Unlock()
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

func newBucket(dir string, client *r2.Client) *bucket {
	return &bucket{
		client: client,
		dir:    dir,
	}
}
