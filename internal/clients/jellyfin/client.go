package jellyfin

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

type Config struct {
	URL        string
	APIKey     string
	ImageURL   string
	Username   string
	HTTPClient *http.Client
}

type Client struct {
	url        string
	apiKey     string
	imageURL   string
	username   string
	httpClient *http.Client
}

func NewClient(cfg Config) *Client {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 8 * time.Second}
	}

	return &Client{
		url:        cfg.URL,
		apiKey:     cfg.APIKey,
		imageURL:   cfg.ImageURL,
		username:   cfg.Username,
		httpClient: cfg.HTTPClient,
	}
}

func (c *Client) GetSessions(ctx context.Context) ([]SessionInfo, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.url+"/Sessions", nil)

	if err != nil {
		return nil, fmt.Errorf("jellyfin currently playing request creation error: %w", err)
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "MediaBrowser Token="+c.apiKey)

	res, err := c.httpClient.Do(req)

	if err != nil {
		return nil, fmt.Errorf("jellyfin currently playing request call error: %w", err)
	}

	defer func() {
		if err := res.Body.Close(); err != nil {
			slog.WarnContext(ctx, "jellyfin currently playing close body error:", "error", err)
		}
	}()

	// nolint:nilaway
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jellyfin currently playing request status error: %d", res.StatusCode)
	}

	var sessions []SessionInfo

	if err := json.UnmarshalRead(res.Body, &sessions); err != nil {
		return nil, fmt.Errorf("jellyfin currently playing decode response error: %w", err)
	}

	return sessions, nil
}
