package wikidata

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"aretheydeadornot-api/internal/models"
	"aretheydeadornot-api/internal/service"
)

const userAgent = "AreTheyDeadOrNot-DeathSync/1.0 (https://github.com/pixelandpen/aretheydeadornot)"

type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("Wikidata rate-limited request; retry after %.0fs.", e.RetryAfter.Seconds())
}

type DeathClient struct {
	httpClient *http.Client
	baseURL    string
}

func NewDeathClient(httpClient *http.Client) *DeathClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &DeathClient{
		httpClient: httpClient,
		baseURL:    "https://www.wikidata.org/w/api.php",
	}
}

func (c *DeathClient) FetchDeathDates(ctx context.Context, qids []string) (map[string]models.DateOnly, error) {
	if len(qids) == 0 {
		return map[string]models.DateOnly{}, nil
	}

	limit := len(qids)
	if limit > 50 {
		limit = 50
	}
	joinedIDs := strings.Join(qids[:limit], "|")
	reqURL := fmt.Sprintf("%s?action=wbgetentities&ids=%s&props=claims&format=json", c.baseURL, url.QueryEscape(joinedIDs))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
		return nil, &RateLimitError{RetryAfter: retryAfter}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("wikidata api returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	return service.ParseDeathDates(string(body))
}

func parseRetryAfter(header string) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 30 * time.Second
	}
	if secs, err := strconv.Atoi(header); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(header); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 30 * time.Second
}
