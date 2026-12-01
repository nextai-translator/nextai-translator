package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// readModelList reads an OpenAI-style {"data": [...]} model list into out
// (a pointer to a slice). A rejected key or a server without the endpoint
// gives the server's own message, as readModelList in
// src/common/engines/model-list.ts.
func readModelList(resp *http.Response, out any) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var body map[string]json.RawMessage
	parsed := json.Unmarshal(data, &body) == nil
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	if ok && parsed {
		if list, has := body["data"]; has && strings.HasPrefix(strings.TrimSpace(string(list)), "[") {
			return json.Unmarshal(list, out)
		}
	}
	message := ""
	if parsed {
		var s string
		var obj struct {
			Message *string `json:"message"`
		}
		switch e := body["error"]; {
		case string(e) != "null" && json.Unmarshal(e, &s) == nil:
			message = s
		case json.Unmarshal(e, &obj) == nil && obj.Message != nil:
			message = *obj.Message
		default:
			_ = json.Unmarshal(body["message"], &message)
		}
	}
	if message == "" {
		status := strconv.Itoa(resp.StatusCode)
		if text := strings.TrimSpace(strings.TrimPrefix(resp.Status, status)); text != "" {
			status += " " + text
		}
		message = "Could not load the model list (HTTP " + status + ")"
	}
	return &APIError{Status: resp.StatusCode, Message: message}
}

// getModelList GETs an OpenAI-style model list.
func getModelList(ctx context.Context, client *http.Client, url string, header http.Header, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if header != nil {
		req.Header = header.Clone()
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return readModelList(resp, out)
}
