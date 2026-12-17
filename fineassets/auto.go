package fineassets

import (
	"context"
	"errors"
	"sort"
	"strings"
)

// PublicTopic is an intentionally small, reviewable vocabulary. Never pass
// source sentences, names from a private transcript, numbers or arbitrary
// search strings to an external provider. Expand using separately reviewed data.
type PublicTopic struct {
	Search    string
	Terms     []string
	TitleTerm string
}

var topics = []PublicTopic{
	{"United States Treasury building", []string{"美国财政部", "美债", "us treasury", "treasury building"}, "treasury"},
	{"United States Federal Reserve building", []string{"美联储", "federal reserve"}, "federal reserve"},
	{"United States Capitol building", []string{"美国国会", "国会大厦", "us capitol"}, "capitol"},
	{"Container cargo ship", []string{"集装箱", "货轮", "container ship"}, "container"},
	{"Solar panels", []string{"太阳能板", "光伏组件", "solar panel"}, "solar"},
	{"Wind turbine", []string{"风力发电", "风电机组", "wind turbine"}, "wind turbine"},
	{"Rabbit animal", []string{"兔子", "rabbit"}, "rabbit"},
}

func publicTopics(q []Query) []PublicTopic {
	out := []PublicTopic{}
	for _, topic := range topics {
		for _, cue := range q {
			found := false
			for _, term := range topic.Terms {
				found = found || strings.Contains(strings.ToLower(cue.Text), term)
			}
			if found {
				out = append(out, topic)
				break
			}
		}
		if len(out) == 3 {
			break
		}
	}
	return out
}

// Provider is a typed, bounded acquisition contract, not a general URL fetcher
// or shell. Future generative providers must explicitly identify synthetic art.
type Provider interface {
	Search(context.Context, string, int) ([]Acquired, error)
}

type Acquisition struct {
	Topic  string   `json:"topic"`
	Status string   `json:"status"`
	Items  []Origin `json:"items"`
}

func Acquire(ctx context.Context, p Provider, q []Query, base Library) (Library, []Acquisition, error) {
	if p == nil || len(q) > MaxQueries {
		return base, nil, errors.New("invalid acquisition request")
	}
	if len(base.Assets) != 0 {
		if err := base.Validate(); err != nil {
			return base, nil, err
		}
	}
	base.Schema = Schema
	base.Assets = append([]Asset{}, base.Assets...)
	seen, ids := map[string]bool{}, map[string]bool{}
	for _, a := range base.Assets {
		seen[a.SHA], ids[a.ID] = true, true
	}
	log := []Acquisition{}
	for _, topic := range publicTopics(q) {
		if ctx.Err() != nil {
			log = append(log, Acquisition{Topic: topic.Search, Status: "budget_exhausted", Items: []Origin{}})
			break
		}
		if len(base.Assets) >= MaxAssets {
			break
		}
		entry := Acquisition{Topic: topic.Search, Status: "no_match", Items: []Origin{}}
		items, err := p.Search(ctx, topic.Search, 2)
		if err != nil {
			entry.Status = "provider_unavailable"
			log = append(log, entry)
			continue
		}
		if len(items) > 2 {
			return base, log, errors.New("provider exceeded result budget")
		}
		for _, v := range items {
			if len(base.Assets) >= MaxAssets {
				break
			}
			a := v.Asset
			if !idPattern.MatchString(a.ID) || !hashPattern.MatchString(a.OriginalSHA) || !validDescription(a.Description) || !ValidImage(a.SHA, a.JPEG) || seen[a.SHA] || ids[a.ID] {
				continue
			}
			// Only trust explicit Commons provenance under this provider profile.
			o := v.Origin
			if o.Provider != "wikimedia-commons" || o.Query != topic.Search || (o.License != "CC0" && o.License != "Public domain") || !commonsURL(o.Page, "commons.wikimedia.org", "/wiki/File:") || !commonsURL(o.Download, "upload.wikimedia.org", "/wikipedia/commons/") {
				continue
			}
			// Require a topic cue in the real title before adding bilingual
			// aliases. Never treat a search result as a verified fact.
			if !strings.Contains(strings.ToLower(a.Description), topic.TitleTerm) {
				continue
			}
			a.Description += " " + strings.Join(topic.Terms, " ")
			if !validDescription(a.Description) {
				continue
			}
			o.AssetID, o.AssetSHA = a.ID, a.SHA
			base.Assets = append(base.Assets, a)
			seen[a.SHA], ids[a.ID] = true, true
			entry.Items = append(entry.Items, o)
			entry.Status = "acquired"
			break // one title-confirmed image per concept
		}
		log = append(log, entry)
	}
	sort.Slice(base.Assets, func(i, j int) bool { return base.Assets[i].ID < base.Assets[j].ID })
	if len(base.Assets) > 0 {
		return base, log, base.Validate()
	}
	return base, log, nil
}

// ValidateEditorialOrigins verifies that every acquired photo used by an
// exact-cue assignment has a single licensed receipt bound to its image.
func ValidateEditorialOrigins(l Library, logs []Acquisition) error {
	photos := make(map[string]string)
	for _, a := range l.Assets {
		if !a.Synthetic {
			photos[a.ID] = a.SHA
		}
	}
	if len(logs) != len(photos) {
		return errors.New("missing exact stock-photo provenance")
	}
	for _, log := range logs {
		if log.Status != "acquired" || len(log.Items) != 1 {
			return errors.New("invalid stock-photo acquisition")
		}
		o := log.Items[0]
		known := false
		for _, t := range topics {
			known = known || t.Search == o.Query
		}
		if !known || o.Query != log.Topic || photos[o.AssetID] != o.AssetSHA || o.AssetSHA == "" ||
			o.Provider != "wikimedia-commons" || (o.License != "CC0" && o.License != "Public domain") ||
			!commonsURL(o.Page, "commons.wikimedia.org", "/wiki/File:") || !commonsURL(o.Download, "upload.wikimedia.org", "/wikipedia/commons/") {
			return errors.New("invalid stock-photo provenance")
		}
		delete(photos, o.AssetID)
	}
	return nil
}
