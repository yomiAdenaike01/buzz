package aita

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"time"
)

func speechToText(ctx context.Context, job job, key string) (result, error) {
	r := result{}
	slog.Debug("starting job", slog.String("job", job.path), slog.Int("index", job.index))
	path := job.path
	timeout, cancel := context.WithTimeout(ctx, time.Minute*10)
	defer cancel()
	buffer := new(bytes.Buffer)
	f, err := os.Open(path)
	if err != nil {
		return r, err
	}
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
	req, err := http.NewRequestWithContext(timeout, "POST", "https://openrouter.ai/api/v1/audio/transcriptions", buffer)
	if err != nil {
		return r, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	slog.Debug("awaitng response from transcription service")
	res, err := http.DefaultClient.Do(req)
	if res == nil {
		return r, err
	}
	if err != nil {
		return r, res.Body.Close()
	}
	defer res.Body.Close()
	var response struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(res.Body).Decode(&response); err != nil {
		return r, err
	}
	return result{
		script: response.Text,
		job:    job,
	}, nil
}
