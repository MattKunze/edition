package lunaroute

import (
	"context"
	"fmt"
)

type embeddingsRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embeddingItem struct {
	Index     int       `json:"index"`
	Embedding []float32 `json:"embedding"`
}

type embeddingsResponse struct {
	Data []embeddingItem `json:"data"`
}

// Embed returns one vector per input text using the named embeddings model.
// The vectors are returned in input order even when the API responds out of
// order.
func (c *Client) Embed(ctx context.Context, model string, texts []string) ([][]float32, error) {
	var resp embeddingsResponse
	if err := c.postJSON(ctx, "/embeddings", embeddingsRequest{Model: model, Input: texts}, &resp); err != nil {
		return nil, err
	}

	if len(resp.Data) != len(texts) {
		return nil, fmt.Errorf("lunaroute: embeddings response has %d vectors for %d inputs", len(resp.Data), len(texts))
	}

	vectors := make([][]float32, len(texts))
	seen := make([]bool, len(texts))
	dimensions := 0
	for _, item := range resp.Data {
		if item.Index < 0 || item.Index >= len(texts) {
			return nil, fmt.Errorf("lunaroute: embeddings response index %d out of range for %d inputs", item.Index, len(texts))
		}
		if seen[item.Index] {
			return nil, fmt.Errorf("lunaroute: embeddings response repeats index %d", item.Index)
		}
		seen[item.Index] = true
		if len(item.Embedding) == 0 {
			return nil, fmt.Errorf("lunaroute: embeddings response index %d has an empty vector", item.Index)
		}
		if dimensions == 0 {
			dimensions = len(item.Embedding)
		} else if len(item.Embedding) != dimensions {
			return nil, fmt.Errorf("lunaroute: embeddings response index %d has dimension %d, want %d", item.Index, len(item.Embedding), dimensions)
		}
		vectors[item.Index] = item.Embedding
	}
	return vectors, nil
}
