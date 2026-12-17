package fineassets

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCommonsLicenseAndHostBoundary(t *testing.T) {
	c, err := NewCommons("AgentFactory test (example.invalid)")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 64, 64)), nil); err != nil {
		t.Fatal(err)
	}
	makePage := func(id int64, license, host string) commonsPage {
		return commonsPage{ID: id, Title: "File:Example photograph", Images: []commonsImage{{ThumbURL: "https://" + host + "/wikipedia/commons/example.jpg", Page: "https://commons.wikimedia.org/wiki/File:Example", Mime: "image/jpeg", Meta: map[string]commonsMeta{"LicenseShortName": {license}, "Copyrighted": {"False"}}}}}
	}
	data, _ := json.Marshal(map[string]any{"query": map[string]any{"pages": []commonsPage{makePage(1, "CC BY-SA 4.0", "upload.wikimedia.org"), makePage(2, "CC0", "example.invalid"), makePage(3, "CC0", "upload.wikimedia.org")}}})
	downloads := 0
	c.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var payload []byte
		switch r.URL.Host {
		case "commons.wikimedia.org":
			if !strings.Contains(r.URL.Query().Get("gsrsearch"), "public topic") {
				t.Fatal("query missing")
			}
			payload = data
		case "upload.wikimedia.org":
			downloads++
			payload = b.Bytes()
		default:
			t.Fatal("untrusted host requested")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(payload)), Header: make(http.Header)}, nil
	})
	a, err := c.Search(context.Background(), "public topic", 2)
	if err != nil || len(a) != 1 || downloads != 1 || a[0].Asset.ID != "commons-3" || !ValidImage(a[0].Asset.SHA, a[0].Asset.JPEG) {
		t.Fatal(len(a), downloads, err)
	}
	if a[0].Origin.License != "CC0" || a[0].Origin.Page == "" {
		t.Fatal("provenance missing")
	}
}
