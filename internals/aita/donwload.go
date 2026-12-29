package aita

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"path/filepath"
	"time"
)

func (p *pipeline) download(videoUrl string, retriesLeft int) (string, error) {
	for attempt := 1; ; attempt++ {
		start := time.Now()
		slog.Debug("starting download", slog.Int("retries-left", retriesLeft), slog.String("url", videoUrl), slog.String("dir", p.baseDir))
		defer func() {
			slog.Debug("download operation completed", slog.Float64("duration(s)", time.Since(start).Seconds()))
		}()

		timeout, cancel := context.WithTimeout(p.ctx, time.Minute*10)
		defer cancel()
		url, err := url.Parse(videoUrl)
		if err != nil {
			return "", err
		}

		videoId := url.Query().Get("v")
		if videoId == "" {
			return "", errors.New("no video id in url")
		}
		dir := filepath.Join(p.baseDir, videoId)
		if doneFileExists(dir, DOWNLOAD_DONE) {
			return videoId, nil
		}
		results, err := p.dl.Run(timeout, videoUrl)
		if err != nil && attempt < MAX_RETRIES {
			select {
			case <-time.After(RETRY_DELAY):
			case <-p.ctx.Done():
			}
			continue
		}

		info, err := results.GetExtractedInfo()
		if err != nil {
			return "", err
		}
		if len(info) == 0 {
			return "", errors.New("info is empty")
		}
		err = writeDoneFile(dir, DOWNLOAD_DONE)
		if err != nil {
			return "", err
		}
		return info[0].ID, nil
	}

}
