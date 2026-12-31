package aita

import (
	"context"
	"encoding/json"

	"github.com/jmoiron/sqlx"
)

func Load(ctx context.Context, db *sqlx.DB) (stories []serviceStory, err error) {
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
	err = json.Unmarshal(data, &stories)
	return
}
