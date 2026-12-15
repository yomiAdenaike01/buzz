package serviceClients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// nomic-embed-text is trained with task prefixes. The query side (a host's
// description) uses search_query, stored content (questions) uses search_document.
const (
	queryPrefix    = "search_query: "
	documentPrefix = "search_document: "
)

type EmbedClient interface {
	// EmbedQuery embeds a host's description (used for cache lookup and question search).
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
	// EmbedDocuments embeds stored content (questions) in one batched call.
	EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error)
	// Model is stored next to every vector: vectors from different models can't be compared.
	Model() string
}

type ollamaEmbedder struct {
	baseURL string
	model   string
	http    *http.Client
}

type ollamaEmbedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type ollamaEmbedResponse struct {
	Embeddings [][]float32 `json:"embeddings"`
}

func (o *ollamaEmbedder) Model() string { return o.model }

func (o *ollamaEmbedder) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	vecs, err := o.embed(ctx, []string{queryPrefix + text})
	if err != nil {
		return nil, err
	}
	return vecs[0], nil
}

func (o *ollamaEmbedder) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	prefixed := make([]string, len(texts))
	for i, t := range texts {
		prefixed[i] = documentPrefix + t
	}
	return o.embed(ctx, prefixed)
}

func (o *ollamaEmbedder) embed(ctx context.Context, inputs []string) ([][]float32, error) {
	body, err := json.Marshal(ollamaEmbedRequest{Model: o.model, Input: inputs})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.baseURL+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := o.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama embed: %w", err)
	}
	defer res.Body.Close() // before the status check, so error bodies are closed too

	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return nil, fmt.Errorf("ollama embed: status %d: %s", res.StatusCode, msg)
	}
	var out ollamaEmbedResponse
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("ollama embed: decode: %w", err)
	}
	if len(out.Embeddings) != len(inputs) {
		return nil, fmt.Errorf("ollama embed: sent %d inputs, got %d embeddings", len(inputs), len(out.Embeddings))
	}
	return out.Embeddings, nil
}

func NewEmbed(baseURL, model string) EmbedClient {
	return &ollamaEmbedder{
		baseURL: baseURL,
		model:   model,
		http:    &http.Client{Timeout: 30 * time.Second},
	}
}
