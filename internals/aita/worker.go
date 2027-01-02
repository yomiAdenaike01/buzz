package aita

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/lrstanley/go-ytdlp"
	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/r2"
	"golang.org/x/sync/errgroup"
)

type job struct {
	index int
	path  string
	id    string
}
type result struct {
	script string
	job
}

const (
	BATCH_SIZE = 3
)

type Config struct {
	config.AppConfig
	BaseDir    string
	Bucketname string
	BucketDir  string
}

type pipeline struct {
	baseDir    string
	ffmpegPath string
	dl         *ytdlp.Command
	ctx        context.Context
	openrouter *openrouter
	bucket     *bucket
	logger     *slog.Logger
}

func Run(ctx context.Context, config Config) {
	start := time.Now()
	baseCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	logger := slog.Default().With(slog.Group("aita-pipeline"))
	toolLocations := installTools(baseCtx, logger)
	if toolLocations == nil {
		return
	}

	pendingVideos := []string{
		"https://www.youtube.com/watch?v=gKJ6odJyXC8",
		"https://www.youtube.com/watch?v=m7FLVv2LN04&list=PLsfrDILu-T6OP0UrbeHVC4U_JXg_glk9J",
		"https://www.youtube.com/watch?v=0nsutjHKziw",
	}
	group, groupctx := errgroup.WithContext(baseCtx)
	group.SetLimit(BATCH_SIZE)

	lastIndex := 0
	nextStart := max(0, lastIndex) * BATCH_SIZE
	nextEnd := min(len(pendingVideos), nextStart+BATCH_SIZE)

	r2Client := r2.New(config.Bucketname, r2.Config{
		Bearer:    config.CLOUDFLARE_BEARER_TOKEN,
		AccountId: config.CLOUDFLARE_ACCOUNT_ID,
		PublicUrl: config.CLOUDFLARE_R2_URL,
	})
	batch := pendingVideos[nextStart:nextEnd]

	logger.Info("download batch", slog.Any("batch", batch))

	p := &pipeline{
		baseDir:    config.BaseDir,
		ffmpegPath: toolLocations[FFMPEG],
		ctx:        groupctx,
		logger:     logger,
		dl:         ytdlp.New().ExtractAudio().NoPlaylist().AudioFormat("mp3").Output(filepath.Join(config.BaseDir, "%(id)s", "%(id)s.%(ext)s")).PrintJSON(),
		openrouter: newOpenrouter(config.OPENROUTER_APIKEY),
		bucket:     newBucket(config.BucketDir, r2Client),
	}

	for _, videoUrl := range batch {
		group.Go(func() error {
			logger.Info("started processing", slog.String("url", videoUrl))
			return p.process(videoUrl)
		})
	}

	if err := group.Wait(); err != nil {
		logger.Error("failure in pipeline", slog.Any("err", err))
	}
	cancel()
	logger.Info("run complete", slog.Float64("duration(s)", time.Since(start).Seconds()))

}

func (p *pipeline) process(videoUrl string) error {
	start := time.Now()
	id, err := p.download(videoUrl, 3)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	tracks, err := p.splitChunks(id)
	if err != nil {
		return fmt.Errorf("split chunks: %w", err)
	}
	separated, err := p.tracksToStories(id, tracks)
	if err != nil {
		return fmt.Errorf("tracks to stories: %w", err)
	}
	stories, err := p.cacheStories(id, separated.Stories)
	if err != nil {
		return fmt.Errorf("save stories: %w", err)
	}
	if err := p.enhanceStoriesSpeech(id, stories); err != nil {
		return err
	}
	urls, err := p.upload(id, stories)
	if err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	if len(urls) > 0 {
		entries, err := toIndexEntries(urls, stories)
		if err != nil {
			return err
		}
		p.logger.Debug("built index entries")
		err = p.mergeIndex(context.Background(), entries)
		if err != nil {
			return err
		}
	}

	slog.Info("completed pipeline for entry", slog.String("entry-id", id), slog.Float64("duration(s)", time.Since(start).Seconds()))

	return nil
}

func (p *pipeline) upload(id string, stories []story) ([]string, error) {
	ytIdDir := filepath.Join(p.baseDir, id)
	if doneFileExists(ytIdDir, UPLOAD_DONE) {
		return nil, nil
	}
	urls, err := p.bucket.upload(p.ctx, stories)
	if err != nil {
		return nil, err
	}
	if err = writeDoneFile(ytIdDir, UPLOAD_DONE); err != nil {
		return nil, err
	}
	return urls, nil
}

func (p *pipeline) cacheDir(id string) string {
	return filepath.Join(p.baseDir, id, "cache")
}

func (p *pipeline) cacheStories(id string, stories []story) ([]story, error) {

	storiesWithPaths := stories[:0]
	for index, story := range stories {
		data, err := json.Marshal(story)
		if err != nil {
			return nil, err
		}
		dir := filepath.Join(p.baseDir, story.Id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		story.path = filepath.Join(dir, fmt.Sprintf("%s-story-%d.json", id, index))
		if err := os.WriteFile(story.path, data, 0o644); err != nil {
			return nil, err
		}
		storiesWithPaths = append(storiesWithPaths, story)
	}

	return storiesWithPaths, nil
}
