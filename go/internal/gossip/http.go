package gossip

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// HTTPPeer reaches another node's POST /sync.
type HTTPPeer struct {
	URL    string // base URL, e.g. http://bob:8080
	Client *http.Client
}

// Sync sends m to the peer and returns its reply.
func (p HTTPPeer) Sync(ctx context.Context, m Message) (Message, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return Message{}, err
	}
	url := strings.TrimRight(p.URL, "/") + "/sync"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return Message{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := p.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return Message{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Message{}, fmt.Errorf("sync %s: %s", p.URL, resp.Status)
	}
	var reply Message
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return Message{}, fmt.Errorf("sync %s: %w", p.URL, err)
	}
	return reply, nil
}
