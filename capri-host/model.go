package main

// Optional access to the owner's own local model server (Ollama's HTTP API).
// Jobs never get this address. The Pi asks over the paired connection, only under a grant that includes it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

var modelHTTP = &http.Client{Transport: &http.Transport{Proxy: nil}} // loopback traffic must never go through a proxy

func listModels(base string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/api/tags", nil)
	if err != nil {
		return nil
	}
	r, err := modelHTTP.Do(req)
	if err != nil {
		return nil
	}
	defer r.Body.Close()
	var t struct {
		Models []struct{ Name string }
	}
	json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&t)
	out := []string{}
	for _, m := range t.Models {
		out = append(out, m.Name)
	}
	return out
}
func modelReachable(base string) bool { return listModels(base) != nil }

type ChatMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type ModelChat struct {
	GrantID  string    `json:"grant_id"`
	Model    string    `json:"model"`
	Messages []ChatMsg `json:"messages"`
	JSON     bool      `json:"json"`
}

func (a *App) chat(ctx context.Context, c ModelChat) (string, error) {
	if !slices.Contains(listModels(a.cfg.ModelURL), c.Model) {
		return "", fmt.Errorf("the model %q is not installed on this computer", c.Model)
	}
	body := map[string]any{"model": c.Model, "messages": c.Messages, "stream": false, "options": map[string]any{"temperature": 0.1, "num_ctx": 16384}}
	if c.JSON {
		body["format"] = "json"
	}
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(a.cfg.ModelURL, "/")+"/api/chat", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	r, err := modelHTTP.Do(req)
	if err != nil {
		return "", errors.New("the local model server did not answer")
	}
	defer r.Body.Close()
	rb, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if r.StatusCode != 200 {
		return "", fmt.Errorf("the local model server returned %d", r.StatusCode)
	}
	var out struct{ Message ChatMsg }
	if err := json.Unmarshal(rb, &out); err != nil {
		return "", err
	}
	return out.Message.Content, nil
}
