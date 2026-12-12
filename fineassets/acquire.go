package fineassets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// Acquisition is an optional stage before indexing. The caller supplies a
// public topic, not the private transcript. Search results are untrusted.
type Origin struct {
	AssetID  string `json:"asset_id,omitempty"`
	AssetSHA string `json:"asset_sha256,omitempty"`
	Provider string `json:"provider"`
	Query    string `json:"query"`
	Page     string `json:"page"`
	Download string `json:"download"`
	License  string `json:"license"`
}
type Acquired struct {
	Asset  Asset  `json:"asset"`
	Origin Origin `json:"origin"`
}

// Commons only accepts public-domain/CC0 metadata at this initial boundary.
// This is a metadata filter, not a legal certification or relevance review.
type Commons struct {
	UserAgent string
	client    *http.Client
}

func NewCommons(userAgent string) (*Commons, error) {
	if strings.TrimSpace(userAgent) == "" || strings.ContainsAny(userAgent, "\r\n") || len(userAgent) > 256 {
		return nil, errors.New("configure a descriptive Wikimedia user agent with operator contact")
	}
	return &Commons{UserAgent: userAgent, client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirects forbidden") }}}, nil
}
func commonsURL(raw, host, prefix string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == host && u.User == nil && u.Fragment == "" && strings.HasPrefix(u.Path, prefix)
}
func (c *Commons) get(ctx context.Context, raw, host, prefix string, limit int64) ([]byte, error) {
	if c == nil || c.client == nil || !commonsURL(raw, host, prefix) {
		return nil, errors.New("unexpected Commons URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	res, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Commons HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, errors.New("Commons response too large")
	}
	return b, nil
}

type commonsMeta struct {
	Value string `json:"value"`
}
type commonsImage struct {
	ThumbURL string                 `json:"thumburl"`
	Page     string                 `json:"descriptionurl"`
	Mime     string                 `json:"mime"`
	Meta     map[string]commonsMeta `json:"extmetadata"`
}
type commonsPage struct {
	ID     int64          `json:"pageid"`
	Title  string         `json:"title"`
	Images []commonsImage `json:"imageinfo"`
}

func (c *Commons) Search(ctx context.Context, publicTopic string, maxResults int) ([]Acquired, error) {
	publicTopic = strings.TrimSpace(publicTopic)
	if !utf8.ValidString(publicTopic) || len(publicTopic) == 0 || utf8.RuneCountInString(publicTopic) > 80 || strings.ContainsAny(publicTopic, "\r\n\x00") || maxResults < 1 || maxResults > 4 {
		return nil, errors.New("require public topic and 1..4 result budget")
	}
	v := url.Values{"action": {"query"}, "generator": {"search"}, "gsrsearch": {publicTopic + " filetype:bitmap"}, "gsrnamespace": {"6"}, "gsrlimit": {"8"}, "prop": {"imageinfo"}, "iiprop": {"url|mime|extmetadata"}, "iiurlwidth": {"640"}, "iiextmetadatafilter": {"LicenseShortName|Copyrighted|Restrictions"}, "format": {"json"}, "formatversion": {"2"}}
	b, err := c.get(ctx, "https://commons.wikimedia.org/w/api.php?"+v.Encode(), "commons.wikimedia.org", "/w/api.php", 1<<20)
	if err != nil {
		return nil, err
	}
	var res struct {
		Error *struct {
			Code string `json:"code"`
		} `json:"error"`
		Query struct {
			Pages []commonsPage `json:"pages"`
		} `json:"query"`
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, err
	}
	if res.Error != nil {
		return nil, errors.New("Commons search rejected")
	}
	out := []Acquired{}
	seen := map[string]bool{}
	downloads := 0
	for _, p := range res.Query.Pages {
		if len(out) >= maxResults || downloads >= 8 {
			break
		}
		if p.ID <= 0 || len(p.Images) != 1 || !strings.HasPrefix(p.Title, "File:") {
			continue
		}
		im := p.Images[0]
		license := strings.TrimSpace(im.Meta["LicenseShortName"].Value)
		if license != "CC0" && license != "Public domain" {
			continue
		}
		if im.Meta["Copyrighted"].Value != "False" || strings.TrimSpace(im.Meta["Restrictions"].Value) != "" {
			continue
		}
		if (im.Mime != "image/jpeg" && im.Mime != "image/png") || !commonsURL(im.Page, "commons.wikimedia.org", "/wiki/File:") || !commonsURL(im.ThumbURL, "upload.wikimedia.org", "/wikipedia/commons/") {
			continue
		}
		downloads++
		raw, err := c.get(ctx, im.ThumbURL, "upload.wikimedia.org", "/wikipedia/commons/", 8<<20)
		if err != nil {
			continue
		}
		norm, err := normalize(raw)
		if err != nil {
			continue
		}
		sha := Digest(norm)
		if seen[sha] {
			continue
		}
		seen[sha] = true
		desc := strings.TrimSpace(strings.TrimPrefix(p.Title, "File:"))
		if !validDescription(desc) {
			continue
		}
		out = append(out, Acquired{Asset: Asset{ID: fmt.Sprintf("commons-%d", p.ID), Description: desc, OriginalSHA: Digest(raw), SHA: sha, JPEG: norm}, Origin: Origin{Provider: "wikimedia-commons", Query: publicTopic, Page: im.Page, Download: im.ThumbURL, License: license}})
	}
	return out, nil
}
