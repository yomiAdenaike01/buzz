package aita

import (
	"context"
	"encoding/json"

	"github.com/jmoiron/sqlx"
)

func Load(ctx context.Context, db *sqlx.DB) (stories []story, err error) {
	var dbStories []dbStory
	err = db.SelectContext(ctx, &dbStories, `
		SELECT 
			title,
			contents,
			id,
			media_url
		FROM 
			processed_stories
	`)
	data, err := json.Marshal(dbStories)
	if err != nil {
		return nil, err
	}
	var f []story
	err = json.Unmarshal(data, &f)
	return
}
