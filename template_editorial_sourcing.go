package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/liangyt123/agentfactory/fineassets"
)

type editorialSearchIntent struct {
	Shot        string   `json:"shot"`
	Purpose     string   `json:"purpose"`
	Look        string   `json:"look"`
	LocalQuery  string   `json:"local_query"`
	Alternative []string `json:"allowed_alternatives"`
	PublicTopic string   `json:"public_topic_key,omitempty"`
}
type editorialRights struct {
	AssetSHA string `json:"asset_sha256"`
	Kind     string `json:"kind"`
	License  string `json:"license"`
	Source   string `json:"source"`
	Usage    string `json:"usage"`
	Class    string `json:"asset_class"`
}
type editorialSearchCandidate struct {
	AssetID string `json:"asset_id"`
	SHA     string `json:"sha256"`
	Status  string `json:"status"`
	Source  string `json:"source,omitempty"`
	License string `json:"license,omitempty"`
}
type editorialSearchRequest struct {
	Family       string                     `json:"family"`
	Role         string                     `json:"role"`
	Cue          narrativePresentationCue   `json:"private_cue"`
	Start        int64                      `json:"cue_start_frame"`
	Intent       editorialSearchIntent      `json:"intent"`
	SearchStatus string                     `json:"search_status"`
	Candidates   []editorialSearchCandidate `json:"candidates,omitempty"`
	// Only these two fields may be sent to a network provider.
	ExternalProvider string `json:"external_provider,omitempty"`
	ExternalQuery    string `json:"external_public_query,omitempty"`
}

var errEditorialSourcingRequired = errors.New("replica blocked: sourcing and approval required; do not render a presenter fallback")

func boundedSourcingField(s string) bool {
	return strings.TrimSpace(s) == s && strings.TrimSpace(s) != "" && len(s) <= 384 && !strings.ContainsAny(s, "\r\n\x00")
}
func (x editorialSearchIntent) valid() bool {
	if !boundedSourcingField(x.Shot) || !boundedSourcingField(x.Purpose) || !boundedSourcingField(x.Look) || !boundedSourcingField(x.LocalQuery) || len(x.Alternative) == 0 || len(x.Alternative) > 3 {
		return false
	}
	seen := map[string]bool{}
	for _, v := range x.Alternative {
		if seen[v] || (v != "licensed_photo" && v != "original_illustration" && v != "licensed_motion") {
			return false
		}
		seen[v] = true
	}
	return x.PublicTopic == "" || editorialPublicTopic(x.PublicTopic) != ""
}
func (x editorialSearchIntent) stillAllowed(synthetic bool) bool {
	for _, v := range x.Alternative {
		if (synthetic && v == "original_illustration") || (!synthetic && v == "licensed_photo") {
			return true
		}
	}
	return false
}

// Only reviewed generic concepts may be handed to the existing Wikimedia
// acquisition node. No private cue, query, media digest, asset id or text is
// interpolated into these literal strings.
func editorialPublicTopic(key string) string {
	switch key {
	case "public-library":
		return "public library reading room"
	case "museum-exhibit":
		return "museum exhibition gallery"
	case "generic-vault":
		return "historic bank vault interior"
	case "public-treasury":
		return "United States Treasury building"
	default:
		return ""
	}
}
func validEditorialRights(r editorialRights) bool {
	if !canonicalEditorialHash(r.AssetSHA) || r.Usage != "approved-replica-visual" || !boundedSourcingField(r.Source) {
		return false
	}
	if r.Class != "licensed_photo" && r.Class != "original_illustration" && r.Class != "licensed_motion" {
		return false
	}
	switch r.Kind {
	case "owned":
		return r.License == "owner-authorized"
	case "commons":
		u, e := url.Parse(r.Source)
		return r.Class == "licensed_photo" && e == nil && u.Scheme == "https" && u.Host == "commons.wikimedia.org" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && strings.HasPrefix(u.Path, "/wiki/File:") &&
			(r.License == "CC0" || r.License == "Public domain")
	default:
		return false
	}
}
func editorialPinnedRight(rights []editorialRights, sha string) (editorialRights, bool) {
	found := 0
	var match editorialRights
	for _, r := range rights {
		if r.AssetSHA == sha {
			if !validEditorialRights(r) {
				return editorialRights{}, false
			}
			found++
			match = r
		}
	}
	return match, found == 1
}
func editorialRight(rights []editorialRights, sha string) bool {
	_, ok := editorialPinnedRight(rights, sha)
	return ok
}

func (a editorialCheckInput) sourceRequests(f string, approved map[string]editorialAnchor, missing []string) ([]editorialSearchRequest, error) {
	if len(missing) == 0 || len(missing) > 4 {
		return nil, errors.New("need explicit required visual roles for acquisition")
	}
	expected, _ := editorialRoleContract(f, approved)
	seen := map[string]bool{}
	dst := make([]editorialSearchRequest, 0, len(missing))
	for _, r := range missing {
		x, ok := approved[r]
		if !ok || seen[r] || r == "return" || expected[r] == "" || x.Relation != expected[r] || x.Search == nil || !x.Search.valid() {
			return nil, fmt.Errorf("%s: missing independent exact acquisition intent for role %q", f, r)
		}
		start, err := nativeChapterCue(a.t, x.Cue)
		if err != nil {
			return nil, err
		}
		seen[r] = true
		d := editorialSearchRequest{Family: f, Role: r, Cue: x.Cue, Start: start, Intent: *x.Search, SearchStatus: "needs_rights_checked_asset"}
		if a.searchLocal != nil {
			matches, err := a.searchLocal(context.Background(), *x.Search)
			if err != nil {
				return nil, err
			}
			d.Candidates = matches
			if len(matches) > 0 {
				d.SearchStatus = "local_candidate_needs_fit_approval"
			}
		}
		if len(d.Candidates) == 0 {
			if q := editorialPublicTopic(x.Search.PublicTopic); q != "" && x.Search.stillAllowed(false) && (r == "reaction_base" || r == "shared_object") {
				d.ExternalProvider, d.ExternalQuery = "wikimedia-commons-cc0-public-domain", q
				d.SearchStatus = "external_search_required"
				if a.externalSource != nil {
					items, err := a.externalSource(context.Background(), q, 2)
					if err != nil {
						d.SearchStatus = "external_provider_unavailable"
					} else if len(items) > 2 {
						return nil, errors.New("editorial external provider exceeded retrieval budget")
					} else {
						for _, item := range items {
							o, v := item.Origin, item.Asset
							rc := editorialRights{AssetSHA: v.SHA, Kind: "commons", Class: "licensed_photo", License: o.License, Source: o.Page, Usage: "approved-replica-visual"}
							if o.Provider == "wikimedia-commons" && o.Query == q && validEditorialRights(rc) && fineassets.ValidImage(v.SHA, v.JPEG) {
								d.Candidates = append(d.Candidates, editorialSearchCandidate{AssetID: v.ID, SHA: v.SHA, Status: "external_unapproved_needs_rights_and_fit", Source: rc.Source, License: rc.License})
							}
						}
						d.SearchStatus = "external_search_found_no_reviewable_match"
						if len(d.Candidates) > 0 {
							d.SearchStatus = "external_candidates_need_rights_and_fit"
						}
					}
				}

			} else {
				d.ExternalProvider = "curated-licensed-source-or-original-commission"
			}
		}
		dst = append(dst, d)
	}
	return dst, nil
}
func matchEditorialLocal(lib fineassets.Library, rights []editorialRights, x editorialSearchIntent) ([]editorialSearchCandidate, error) {
	if !x.valid() {
		return nil, errors.New("invalid editorial local query")
	}
	selected := fineassets.Library{Schema: lib.Schema, Assets: []fineassets.Asset{}}
	for _, v := range lib.Assets {
		if approved, ok := editorialPinnedRight(rights, v.SHA); ok && approved.Class != "licensed_motion" && (!v.Synthetic || approved.Class == "original_illustration") && x.stillAllowed(approved.Class == "original_illustration") {
			selected.Assets = append(selected.Assets, v)
		}
	}
	if len(selected.Assets) == 0 {
		return nil, nil
	}
	// The matcher has a 60–90 frame query contract; source cue time stays on
	// the request, separate from this ordinal search scope. Never remap footage.
	q := []fineassets.Query{{Start: 0, End: 60, Text: x.LocalQuery}}
	matches, err := fineassets.Match(selected, q, fineassets.Ledger{Schema: fineassets.Schema, Method: "lexical", Queries: q})
	if err != nil {
		return nil, err
	}
	out := []editorialSearchCandidate{}
	for _, m := range matches {
		out = append(out, editorialSearchCandidate{AssetID: m.ID, SHA: m.SHA, Status: "rights_reviewed_needs_fit_approval"})
	}
	return out, nil
}
