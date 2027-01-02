package aita

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
)

type IndexEntry struct {
	story
	ContentsUrl string `json:"contents_url"`
	MediaUrl    string `json:"media_url"`
}

func (p *pipeline) mergeIndex(ctx context.Context, stories []IndexEntry) error {
	p.logger.Debug("merging index")
	entries, err := p.bucket.getIndexContents(ctx)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		entries = make([]IndexEntry, 0, len(stories))
	}
	complete := make(map[string]IndexEntry, len(entries)+len(stories))
	allEntries := append(entries, stories...)
	for _, e := range allEntries {
		complete[e.Id] = e
	}
	data, err := json.Marshal(slices.Collect(maps.Values(complete)))
	if err != nil {
		return err
	}
	p.logger.Debug("updating index")
	_, err = p.bucket.putIndex(ctx, data)
	return err
}

type urlType struct {
	Json string
	Mp3  string
}

func toIndexEntries(urls []string, stories []story) ([]IndexEntry, error) {
	urlsMap := make(map[string]urlType, len(urls))
	indexEntries := make([]IndexEntry, 0, len(urls))
	if len(urls) != (len(stories) * 2) {
		return nil, fmt.Errorf("failed to build index")
	}
	for _, u := range urls {
		storyId := filepath.Base(filepath.Join(u, "../"))
		ext := filepath.Ext(u)
		entry, _ := urlsMap[storyId]
		if ext == ".json" {
			entry.Json = u
		}
		if ext == ".mp3" {
			entry.Mp3 = u
		}
		urlsMap[storyId] = entry
	}
	for _, st := range stories {
		var indexentry IndexEntry
		entry, ok := urlsMap[st.Id]
		if !ok {
			continue
		}
		indexentry.story = st
		indexentry.ContentsUrl = entry.Json
		indexentry.MediaUrl = entry.Mp3
		indexEntries = append(indexEntries, indexentry)
	}
	return indexEntries, nil
}
