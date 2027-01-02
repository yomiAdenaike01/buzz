package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/r2"
	"golang.org/x/sync/errgroup"
)

type fileContents struct {
	Contents string `json:"contents"`
	Title    string `json:"title"`
}
type indexJson struct {
	Id       string `json:"id"`
	MediaUrl string `json:"media_url"`
	fileContents
	ContentsUrl string `json:"contents_url"`
}

const (
	INDEX_JSON_PATH = "stories/index.json"
	BASE_DIR        = "stories/"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, os.Interrupt, os.Kill)
	defer cancel()
	_, cfg := config.New()
	l := slog.Default()

	// grab all keys in r2 and build json

	client := r2.New(cfg.CLOUDFLARE_R2_BUCKETNAME, r2.Config{
		Bearer:    cfg.CLOUDFLARE_BEARER_TOKEN,
		PublicUrl: cfg.CLOUDFLARE_R2_URL,
		AccountId: cfg.CLOUDFLARE_ACCOUNT_ID,
	})

	response, err := client.List(ctx)
	if err != nil {
		log.Fatalf("failed to fetch list %v", err)
		return
	}
	indexfile, err := client.Get(ctx, INDEX_JSON_PATH)
	indexNotFound := errors.Is(err, r2.ERR_NOT_FOUND)

	// real error
	if err != nil && !indexNotFound {
		return
	}
	if indexfile != nil || len(indexfile) > 0 {
		// consolidate indexfile
	}

	// build [storyId][]{mediaUrl, contents, key}
	errGrp, errCtx := errgroup.WithContext(ctx)
	errGrp.SetLimit(10)
	mu := sync.Mutex{}
	indexEntries := map[string]indexJson{}

	for _, result := range response.Result {
		errGrp.Go(func() error {
			storyId := strings.TrimPrefix(filepath.Dir(result.Key), BASE_DIR)
			filename := filepath.Base(result.Key)

			ext := filepath.Ext(filename)
			url := client.Url(result.Key)

			var contents fileContents
			if ext == ".json" {
				data, err := client.Get(errCtx, result.Key)
				if err != nil {
					return err
				}
				if err = json.Unmarshal(data, &contents); err != nil {
					return nil
				}

			}
			mu.Lock()
			defer mu.Unlock()
			entry := indexEntries[storyId]
			entry.Id = storyId
			switch ext {
			case ".mp3":
				entry.MediaUrl = url
			case ".json":
				entry.fileContents = contents
				entry.ContentsUrl = url
			}
			indexEntries[storyId] = entry
			return nil
		})
	}
	if err = errGrp.Wait(); err != nil {
		l.Error("failed on group", slog.Any("err", err))
		return
	}
	if indexNotFound {
		// create index
		rawEntries, err := json.Marshal(slices.Collect(maps.Values(indexEntries)))
		if err != nil {
			return
		}
		url, err := client.Put(ctx, rawEntries, INDEX_JSON_PATH)
		if err != nil {
			return
		}
		l.Debug(url)
	}
}
