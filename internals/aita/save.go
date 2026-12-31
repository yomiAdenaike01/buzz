package aita

import (
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"

	"github.com/yomiAdenaike01/buzz-core/internals/utils"
)

func toInsDbStories(videoId string, urls []string, stories []story) []insertDbStory {
	inserts := make(map[string]insertDbStory, len(stories))
	for _, url := range urls {
		storyId := filepath.Base(filepath.Join(url, ".."))
		ext := filepath.Ext(url)
		isJson := ext == ".json"
		isMp3 := ext == ".mp3"
		idx := slices.IndexFunc(stories, func(story story) bool {
			return story.Id == storyId
		})
		if idx < 0 {
			continue
		}
		a, ok := inserts[storyId]
		if !ok {
			ins := insertDbStory{
				story:   stories[idx],
				VideoId: videoId,
			}
			if isJson {
				ins.ContentsUrl = url
			}
			if isMp3 {
				ins.MediaUrl = url
			}

			inserts[storyId] = ins
			continue
		}
		if isJson {
			a.ContentsUrl = url
		}
		if isMp3 {
			a.MediaUrl = url
		}
		inserts[storyId] = a

	}
	return slices.Collect(maps.Values(inserts))
}

func (p *pipeline) save(inss []insertDbStory) error {
	if len(inss) == 0 {
		return fmt.Errorf("failed to save stories, they are empty")
	}
	p.logger.Debug("storing stories", slog.Int("stories-len", len(inss)))
	pks := make([]int, 0, len(inss))
	return p.db.SelectContext(p.ctx, &pks, `
	INSERT INTO processed_stories(title, contents, contents_url, media_url, video_id, id) 
		SELECT 
			value ->> 'title',
			value ->> 'contents',
			value ->> 'contents_url',
			value ->> 'media_url',
			value ->> 'video_id',
			value ->> 'id'
		FROM json_each(?)  
		WHERE true
		ON CONFLICT(id) 
		DO NOTHING
		RETURNING pk
		`, utils.MustJSON(inss))
}
