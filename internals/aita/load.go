package aita

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"uuid"
)

type artifact struct {
	Id        string  `json:"id"`
	Contents  string  `json:"contents"`
	Title     string  `json:"title"`
	Mediapath *string `json:"-"`
}

func Load(ctx context.Context, dir string) ([]artifact, error) {
	list := make([]artifact, 0, 20)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if dir == path {
			return nil
		}
		if _, err := uuid.Parse(d.Name()); err == nil && d.IsDir() {
			jsonGlob := path + "/" + "*.json"
			mp3Glob := path + "/" + "*.mp3"

			jsons, _ := filepath.Glob(jsonGlob)

			mp3s, _ := filepath.Glob(mp3Glob)

			var a artifact

			f, err := os.ReadFile(jsons[0])
			if err != nil {
				return err
			}
			if err := json.NewDecoder(bytes.NewReader(f)).Decode(&a); err != nil {
				return err
			}
			if len(mp3s) == 0 || len(jsons) == 0 {
				return fs.SkipDir
			}
			a.Mediapath = new(mp3s[0])
			list = append(list, a)
			return fs.SkipDir

		}
		if strings.HasPrefix(d.Name(), ".") {
			return nil
		}

		return fs.SkipAll
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}
