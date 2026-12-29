package aita

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
)

type artifact struct {
	Id        string  `json:"id"`
	Contents  string  `json:"contents"`
	Title     string  `json:"title"`
	Mediapath *string `json:"media_url"`
}

func Load(ctx context.Context, config Config) ([]artifact, error) {
	slog.Debug("loading stored artifacts")
	r2 := newR2Client(config.CLOUDFLARE_BEARER_TOKEN, config.CLOUDFLARE_ACCOUNT_ID)
	response, err := r2.list(ctx)
	if err != nil {
		return nil, err
	}

	artifactsMap := make(map[string]artifact, len(response.Result))
	urlsMap := make(map[string]string, len(response.Result))

	for _, result := range response.Result {

		key := filepath.Dir(result.Key)

		switch filepath.Ext(result.Key) {
		case ".mp3":
			urlsMap[key] = fmt.Sprintf("https://pub-97d26eb1727b47d1acec04dba43ee670.r2.dev/%s", result.Key)
		case ".json":
			object, err := r2.get(ctx, result.Key)
			if err != nil || len(object) == 0 {
				continue
			}

			var a artifact
			if err := json.Unmarshal(object, &a); err != nil {
				continue
			}
			artifactsMap[key] = a

		}

	}
	for key, url := range urlsMap {
		a, ok := artifactsMap[key]
		if !ok {
			continue
		}
		a.Mediapath = new(url)
		delete(artifactsMap, key)
		artifactsMap[a.Id] = a
	}
	slog.Debug("loaded stored artifacts", slog.Int("loaded items", len(artifactsMap)))
	return slices.Collect(maps.Values(artifactsMap)), nil
}
