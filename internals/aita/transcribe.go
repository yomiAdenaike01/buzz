package aita

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"os"
	"time"
)

func (o *openrouter) speechToText(ctx context.Context, job job) (result, error) {
	r := result{}
	slog.Debug("starting job", slog.String("job", job.path), slog.Int("index", job.index))
	path := job.path
	buffer := new(bytes.Buffer)
	f, err := os.Open(path)
	if err != nil {
		return r, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return r, err
	}
	if info.Size() > (1024*1024)*25 {
		return r, errors.New("file size too large")
	}
	mw := multipart.NewWriter(buffer)

	if err := mw.WriteField("model", "fish-audio/transcribe-2-pro:free"); err != nil {
		return r, err
	}
	writer, err := mw.CreateFormFile("file", f.Name())
	if err != nil {
		return r, err
	}
	if _, err := io.Copy(writer, f); err != nil {
		return r, err
	}
	if err := mw.Close(); err != nil {
		return r, err
	}
	slog.Debug("awaitng response from transcription service")
	data, err := o.send(ctx, openrouterRequest{
		path:        "/audio/transcriptions",
		contentType: mw.FormDataContentType(),
		body:        buffer.Bytes(),
		timeout:     time.Minute * 10,
	})
	if err != nil {
		return r, err
	}
	var response struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return r, err
	}
	return result{
		script: response.Text,
		job:    job,
	}, nil
}
