package fineassets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
)

// ImageGenerator is host configured, never selected or configured by transcript text.
type ImageGenerator interface {
	Generate(context.Context, string) ([]byte, error)
	Identity() string
}

type ImageConfig struct {
	Provider string
	Endpoint string
	Model    string
	Key      string
}

type imageClient struct {
	cfg    ImageConfig
	client *http.Client
	local  bool
}

func NewImageGenerator(c ImageConfig) (ImageGenerator, error) {
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || !validDescription(c.Model) || len(c.Model) > 128 {
		return nil, errors.New("invalid image provider configuration")
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	if c.Provider == "comfyui" {
		if !local || u.Scheme != "http" || c.Key != "" || strings.ContainsAny(c.Model, "/\\:") {
			return nil, errors.New("ComfyUI requires loopback HTTP and a checkpoint filename")
		}
	} else if c.Provider == "images-api" {
		if (u.Scheme != "https" && !(local && u.Scheme == "http")) || (!local && c.Key == "") {
			return nil, errors.New("remote Images API requires HTTPS and an environment API key")
		}
	} else {
		return nil, errors.New("unknown image provider")
	}
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second}
	if local {
		transport.Proxy = nil
	}
	c.Endpoint = strings.TrimSuffix(c.Endpoint, "/")
	return &imageClient{cfg: c, local: local, client: &http.Client{Transport: transport, Timeout: 180 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("image redirects forbidden") }}}, nil
}

func (c *imageClient) Identity() string { return c.cfg.Provider + ":" + c.cfg.Model }
func (c *imageClient) request(ctx context.Context, method, route string, payload any, limit int64) ([]byte, error) {
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(ctx, method, c.cfg.Endpoint+route, body)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if c.cfg.Key != "" {
		r.Header.Set("Authorization", "Bearer "+c.cfg.Key)
	}
	res, err := c.client.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image provider HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("image response exceeds budget or unreadable")
	}
	return b, nil
}

func (c *imageClient) Generate(ctx context.Context, prompt string) ([]byte, error) {
	if !validDescription(prompt) {
		return nil, errors.New("invalid bounded illustration prompt")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if c.cfg.Provider == "comfyui" {
		return c.comfy(ctx, prompt)
	}
	// GPT Image compatible endpoint: embedded bytes only, never follow model-supplied URLs.
	b, err := c.request(ctx, http.MethodPost, "/v1/images/generations", map[string]any{"model": c.cfg.Model, "prompt": prompt, "n": 1, "size": "1536x1024", "quality": "low", "output_format": "jpeg"}, 12<<20)
	if err != nil {
		return nil, err
	}
	var response struct {
		Data []struct {
			Image []byte `json:"b64_json"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &response) != nil || len(response.Data) != 1 || len(response.Data[0].Image) == 0 || len(response.Data[0].Image) > 8<<20 {
		return nil, errors.New("missing bounded embedded image")
	}
	return response.Data[0].Image, nil
}

func (c *imageClient) comfy(ctx context.Context, prompt string) ([]byte, error) {
	// Fixed built-in SD1.5-compatible graph; no downloaded workflows, custom nodes or tools.
	node := func(class string, in map[string]any) any { return map[string]any{"class_type": class, "inputs": in} }
	link := func(id string, slot int) []any { return []any{id, slot} }
	graph := map[string]any{
		"1": node("CheckpointLoaderSimple", map[string]any{"ckpt_name": c.cfg.Model}),
		"2": node("CLIPTextEncode", map[string]any{"text": prompt, "clip": link("1", 1)}),
		"3": node("CLIPTextEncode", map[string]any{"text": "text, watermark, logo, blurry, distorted, documentary photo, graph with numbers", "clip": link("1", 1)}),
		"4": node("EmptyLatentImage", map[string]any{"width": 768, "height": 512, "batch_size": 1}),
		"5": node("KSampler", map[string]any{"seed": 42, "steps": 20, "cfg": 7, "sampler_name": "euler", "scheduler": "normal", "denoise": 1, "model": link("1", 0), "positive": link("2", 0), "negative": link("3", 0), "latent_image": link("4", 0)}),
		"6": node("VAEDecode", map[string]any{"samples": link("5", 0), "vae": link("1", 2)}),
		"7": node("SaveImage", map[string]any{"images": link("6", 0), "filename_prefix": "agentfactory-illustration"}),
	}
	b, err := c.request(ctx, http.MethodPost, "/prompt", map[string]any{"prompt": graph}, 1<<20)
	if err != nil {
		return nil, err
	}
	var queued struct {
		ID string `json:"prompt_id"`
	}
	if json.Unmarshal(b, &queued) != nil || queued.ID == "" || len(queued.ID) > 80 || strings.ContainsAny(queued.ID, "/\\?#%") {
		return nil, errors.New("invalid ComfyUI prompt ID")
	}
	for {
		b, err = c.request(ctx, http.MethodGet, "/history/"+url.PathEscape(queued.ID), nil, 1<<20)
		if err != nil {
			return nil, err
		}
		var history map[string]struct {
			Status struct {
				Status    string `json:"status_str"`
				Completed bool   `json:"completed"`
			} `json:"status"`
			Outputs map[string]struct {
				Images []struct {
					Filename  string `json:"filename"`
					Subfolder string `json:"subfolder"`
					Type      string `json:"type"`
				} `json:"images"`
			} `json:"outputs"`
		}
		if json.Unmarshal(b, &history) != nil {
			return nil, errors.New("invalid ComfyUI history")
		}
		if h, ok := history[queued.ID]; ok {
			if h.Status.Status == "error" {
				return nil, errors.New("ComfyUI generation failed")
			}
			if h.Status.Completed {
				images := h.Outputs["7"].Images
				if len(images) != 1 {
					return nil, errors.New("missing ComfyUI image")
				}
				im := images[0]
				if im.Type != "output" || im.Subfolder != "" || path.Base(im.Filename) != im.Filename || strings.ContainsAny(im.Filename, "/\\:") || !strings.HasPrefix(im.Filename, "agentfactory-illustration_") {
					return nil, errors.New("unexpected ComfyUI output path")
				}
				q := url.Values{"filename": {im.Filename}, "type": {"output"}}
				return c.request(ctx, http.MethodGet, "/view?"+q.Encode(), nil, 8<<20)
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// ImageQuality is a cheap rejection gate, not an aesthetic or semantic model.
func ImageQuality(b []byte) bool {
	im, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil || im.Bounds().Dx() != Width || im.Bounds().Dy() != Height {
		return false
	}
	var sum, sum2, n float64
	for y := 0; y < Height; y += 8 {
		for x := 0; x < Width; x += 8 {
			r, g, bl, _ := im.At(x, y).RGBA()
			v := float64((r + g + bl) / 3 >> 8)
			sum += v
			sum2 += v * v
			n++
		}
	}
	return sum/n > 12 && sum/n < 245 && sum2/n-(sum/n)*(sum/n) >= 64
}

// GenerateAI fills uncovered slots. Remote mode sends only approved public concepts;
// explicit local open-domain mode may send the verbatim caption to a trusted loopback service.
// A failed attempt is recorded, counts toward the budget, and leaves the existing fallback intact.
func GenerateAI(ctx context.Context, g ImageGenerator, q []Query, base Library, budget int, openDomain bool) (Library, []Acquisition, error) {
	if g == nil || budget < 1 || budget > 8 || len(q) > MaxQueries {
		return base, nil, errors.New("invalid image generation budget")
	}
	if openDomain {
		c, ok := g.(*imageClient)
		if !ok || !c.local {
			return base, nil, errors.New("open-domain generation requires loopback provider")
		}
	}
	if len(base.Assets) > 0 {
		if err := base.Validate(); err != nil {
			return base, nil, err
		}
	}
	base.Schema = Schema
	base.Assets = append([]Asset{}, base.Assets...)
	log := []Acquisition{}
	seen := map[string]bool{}
	for _, cue := range q {
		if len(log) >= budget || len(base.Assets) >= MaxAssets || ctx.Err() != nil {
			break
		}
		topic, desc := "", ""
		for _, t := range publicTopics([]Query{cue}) {
			topic, desc = t.Search, strings.Join(t.Terms, " ")
			break
		}
		if openDomain && topic == "" && validDescription(cue.Text) {
			topic, desc = cue.Text, cue.Text
		}
		if topic == "" || seen[topic] {
			continue
		}
		seen[topic] = true
		covered := false
		for _, a := range base.Assets {
			if lexical(a.Description, cue.Text) >= .24 && ImageQuality(a.JPEG) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		prompt := "Editorial conceptual illustration, clearly stylized, wide landscape, no text, numbers, logos or documentary claims. Concept: " + topic
		e := Acquisition{Topic: topic, Status: "image_generation_failed", Items: []Origin{}}
		raw, err := g.Generate(ctx, prompt)
		if err == nil && len(raw) <= 8<<20 {
			b, err := normalize(raw)
			if err == nil && ImageQuality(b) {
				sha := Digest(b)
				id := "ai-" + sha[:16]
				duplicate := false
				for _, a := range base.Assets {
					if a.ID == id || a.SHA == sha {
						duplicate = true
					}
				}
				if !duplicate {
					base.Assets = append(base.Assets, Asset{ID: id, Description: desc, OriginalSHA: Digest(raw), SHA: sha, JPEG: b, Synthetic: true})
					e.Status = "generated_ai"
					e.Items = append(e.Items, Origin{AssetID: id, AssetSHA: sha, Provider: g.Identity(), Query: topic})
				}
			}
		}
		log = append(log, e)
		if err != nil {
			break // do not queue more jobs after a provider failure or timeout
		}
	}
	sort.Slice(base.Assets, func(i, j int) bool { return base.Assets[i].ID < base.Assets[j].ID })
	if len(base.Assets) > 0 {
		return base, log, base.Validate()
	}
	return base, log, nil
}
