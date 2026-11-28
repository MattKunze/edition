package lunaroute

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type systemOneQuestion struct {
	Type         string `json:"type"`
	Instructions string `json:"instructions"`
}

type systemOneQuestionsRequest struct {
	Model     string                       `json:"model"`
	State     string                       `json:"state"`
	Questions map[string]systemOneQuestion `json:"questions"`
}

type systemOneField struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

type systemOneFieldsRequest struct {
	Model  string                    `json:"model"`
	State  string                    `json:"state"`
	Fields map[string]systemOneField `json:"fields"`
}

type systemOneResponse struct {
	Answers map[string]json.RawMessage `json:"answers"`
}

// Decide scores each prompt against a shared state with a System One model.
// clairic models answer boolean fields and return their confidence as the
// probability of true; all other models answer noul questions directly. All
// prompts travel in a single HTTP request.
func (c *Client) Decide(ctx context.Context, model, state string, prompts map[string]string) (map[string]float64, error) {
	if isClairicModel(model) {
		return c.decideFields(ctx, model, state, prompts)
	}
	return c.decideQuestions(ctx, model, state, prompts)
}

func isClairicModel(model string) bool {
	return model == "clairic-flash" || strings.HasPrefix(model, "clairic")
}

func (c *Client) decideQuestions(ctx context.Context, model, state string, prompts map[string]string) (map[string]float64, error) {
	questions := make(map[string]systemOneQuestion, len(prompts))
	for key, prompt := range prompts {
		questions[key] = systemOneQuestion{Type: "noul", Instructions: prompt}
	}

	var resp systemOneResponse
	request := systemOneQuestionsRequest{Model: model, State: state, Questions: questions}
	if err := c.postJSON(ctx, "/systemone", request, &resp); err != nil {
		return nil, err
	}

	probabilities := make(map[string]float64, len(prompts))
	for key := range prompts {
		raw, ok := resp.Answers[key]
		if !ok {
			return nil, fmt.Errorf("lunaroute: systemone response missing answer for %q", key)
		}
		var answer struct {
			NOUL *float64 `json:"noul"`
		}
		if err := json.Unmarshal(raw, &answer); err != nil {
			return nil, fmt.Errorf("lunaroute: systemone answer for %q is invalid: %w", key, err)
		}
		if answer.NOUL == nil {
			return nil, fmt.Errorf("lunaroute: systemone answer for %q has no noul value", key)
		}
		probabilities[key] = *answer.NOUL
	}
	return probabilities, nil
}

func (c *Client) decideFields(ctx context.Context, model, state string, prompts map[string]string) (map[string]float64, error) {
	fields := make(map[string]systemOneField, len(prompts))
	for key, prompt := range prompts {
		fields[key] = systemOneField{Type: "boolean", Description: prompt}
	}

	var resp systemOneResponse
	request := systemOneFieldsRequest{Model: model, State: state, Fields: fields}
	if err := c.postJSON(ctx, "/systemone", request, &resp); err != nil {
		return nil, err
	}

	probabilities := make(map[string]float64, len(prompts))
	for key := range prompts {
		raw, ok := resp.Answers[key]
		if !ok {
			return nil, fmt.Errorf("lunaroute: systemone response missing answer for %q", key)
		}
		var answer struct {
			Value      *bool    `json:"value"`
			Confidence *float64 `json:"confidence"`
		}
		if err := json.Unmarshal(raw, &answer); err != nil {
			return nil, fmt.Errorf("lunaroute: systemone answer for %q is invalid: %w", key, err)
		}
		if answer.Value == nil || answer.Confidence == nil {
			return nil, fmt.Errorf("lunaroute: systemone answer for %q is missing value or confidence", key)
		}
		if *answer.Value {
			probabilities[key] = *answer.Confidence
		} else {
			probabilities[key] = 1 - *answer.Confidence
		}
	}
	return probabilities, nil
}
