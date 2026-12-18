package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const bgmCapability = "video_bgm_mix"

type musicRights struct {
	Schema  string `json:"schema"`
	SHA     string `json:"sha256"`
	Source  string `json:"source"`
	Creator string `json:"creator"`
	Rights  string `json:"rights"`
	Usage   string `json:"usage"`
	Kind    string `json:"kind"`
	Recipe  string `json:"recipe_sha256"`
}
type backgroundMusic struct {
	Path, Pin string
	Rights    musicRights
}
type bgmFlags struct{ WAV, Approval, Pin *string }

func addBGMFlags(fs *flag.FlagSet) bgmFlags {
	return bgmFlags{fs.String("bgm-music", "", "approved original instrumental WAV"),
		fs.String("bgm-approval", "", "separately approved local music rights YAML"), fs.String("bgm-approval-sha256", "", "independent exact SHA-256 of music approval")}
}
func (f bgmFlags) load() (*backgroundMusic, error) {
	if *f.WAV == "" && *f.Approval == "" && *f.Pin == "" {
		return nil, nil
	}
	b := backgroundMusic{Pin: *f.Pin}
	if *f.WAV == "" || *f.Approval == "" || !canonicalEditorialHash(b.Pin) {
		return nil, errors.New("BGM requires a WAV, approved rights manifest and exact independent SHA-256 pin")
	}
	v, e := readScopedAssetLocal(*f.Approval, 8<<10)
	if e != nil || digest(v) != b.Pin || strictyaml.Decode(v, 8<<10, &b.Rights) != nil {
		return nil, errors.New("BGM approval absent, changed or not strictly typed")
	}
	x := b.Rights
	if x.Schema != "agentfactory.music-approval/v1" || x.Source != "original-generated-local" || x.Rights != "authorized-original-background" || x.Usage != "video-background" || x.Kind != "instrumental" ||
		!canonicalEditorialHash(x.SHA) || !canonicalEditorialHash(x.Recipe) || !boundedSourcingField(x.Creator) {
		return nil, errors.New("BGM requires specifically authorized original instrumental source and exact provenance")
	}
	b.Path, e = filepath.Abs(*f.WAV)
	if e != nil {
		return nil, e
	}
	if st, err := os.Lstat(b.Path); err != nil || !st.Mode().IsRegular() || st.Size() < 44 || st.Size() > 24<<20 {
		return nil, errors.New("BGM source WAV must be a bounded regular local file")
	}
	return &b, nil
}

type musicCandidateInput struct{ Path, SHA string }
type musicCandidateResult struct {
	Directory string                      `json:"relative_directory"`
	Approval  musicRights                 `json:"approved_music"`
	Receipt   videoingest.MusicMixReceipt `json:"mix_measurement"`
}

// This registration is shared by the complete production path and by the
// bounded render-only candidate path. Neither hands a new sound mix an old verdict.
func executeBGMNode(ctx context.Context, store artifact.Store, res productionResources, in productionValues) (productionValues, error) {
	raw, e := capabilityRef(in, "dry_film")
	if e != nil || res.BGM == nil {
		return nil, errors.New("music node has no approved source or dry film")
	}
	src, e := artifact.ReadJSON[musicCandidateInput](ctx, store, raw, maxArtifact)
	if e != nil || !canonicalEditorialHash(src.SHA) || !filepath.IsAbs(src.Path) {
		return nil, errors.New("music node requires a verified dry film input")
	}
	path, err := filepath.EvalSymlinks(src.Path)
	if err != nil || path != src.Path {
		return nil, errors.New("dry film changed location")
	}
	allowed := false
	for _, root := range append(res.mediaRoots(), res.renderRoot()) {
		if root == "" {
			continue
		}
		r, e := filepath.Rel(root, path)
		if e == nil && r != "." && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, errors.New("dry film is outside the authorized run roots")
	}
	dir, e := os.MkdirTemp(res.renderRoot(), "music-mix-")
	if e != nil {
		return nil, e
	}
	report, e := videoingest.MixBackgroundMusic(ctx, videoingest.FFmpegToolchain{}, path, res.BGM.Path, dir, src.SHA, res.BGM.Rights.SHA, res.BGM.Pin)
	if e != nil {
		return nil, e
	}
	out := musicCandidateResult{Directory: filepath.Base(dir), Approval: res.BGM.Rights, Receipt: report}
	ref, e := saveJSON(ctx, store, out)
	if e != nil {
		return nil, e
	}
	return capabilityOutput("music_mix", ref)
}

func runBGMMixNode(ctx context.Context, store artifact.Store, res productionResources, src musicCandidateInput) (musicCandidateResult, error) {
	var empty musicCandidateResult
	if res.BGM == nil {
		return empty, errors.New("BGM is required but not approved")
	}
	in, e := saveJSON(ctx, store, src)
	if e != nil {
		return empty, e
	}
	payload, e := capabilityOutput("dry_film", in)
	if e != nil {
		return empty, e
	}
	handlers := applicationProductionCatalog(store, res)
	for _, h := range handlers {
		d := h.Descriptor
		if d.Domain != "video" || d.ID != bgmCapability {
			continue
		}
		p := recipeProposal{Inputs: d.Inputs, Steps: []recipeStep{{ID: "music", Owner: "plugin", Execution: "tool", CapabilityID: d.ID, Inputs: d.Inputs, Outputs: d.Outputs, Bindings: []recipeBinding{{Input: "dry_film", Source: "request", Output: "dry_film"}}}}}
		results, _, e := executeVideoProductionGraph(ctx, p, payload, handlers)
		if e != nil {
			return empty, e
		}
		ref, e := capabilityRef(results["music"], "music_mix")
		if e != nil {
			return empty, e
		}
		result, e := artifact.ReadJSON[musicCandidateResult](ctx, store, ref, maxArtifact)
		if e != nil || result.Receipt.DrySHA != src.SHA || result.Receipt.MusicSHA != res.BGM.Rights.SHA || result.Receipt.ApprovalSHA != res.BGM.Pin || !result.Receipt.Validate(result.Receipt.VideoSHA, result.Receipt.Frames) {
			return empty, errors.New("missing output of mandatory music node")
		}
		return result, nil
	}
	return empty, errors.New("approved background music capability is not registered")
}

func attachBGMMix(ctx context.Context, store artifact.Store, res productionResources, ref artifact.Ref) (artifact.Ref, error) {
	if res.BGM == nil {
		return ref, nil
	}
	render, e := artifact.ReadJSON[hfRenderRecord](ctx, store, ref, maxArtifact)
	if e != nil || render.Receipt.Status != "rendered_structural_checks_passed" || render.Receipt.Narration == nil || render.Receipt.Narration.Mode != "exact_aac_copy" {
		return artifact.Ref{}, errors.New("approved BGM needs a locked unmodified-original render")
	}
	if render.Receipt.Music != nil {
		if render.Receipt.Music.Validate(render.Receipt.VideoSHA256, render.Receipt.VideoFrames) && render.Receipt.Music.ApprovalSHA == res.BGM.Pin && render.Receipt.Music.MusicSHA == res.BGM.Rights.SHA {
			return ref, nil
		}
		return artifact.Ref{}, errors.New("movie already has a different background mix")
	}
	dry, e := containedMediaPath(res.renderRoot(), filepath.Join(filepath.FromSlash(render.Directory), "final.mp4"))
	if e != nil {
		return artifact.Ref{}, e
	}
	mixed, e := runBGMMixNode(ctx, store, res, musicCandidateInput{dry, render.Receipt.VideoSHA256})
	if e != nil {
		return artifact.Ref{}, e
	}
	if mixed.Receipt.Frames != render.Receipt.VideoFrames || mixed.Receipt.Narration != *render.Receipt.Narration {
		return artifact.Ref{}, errors.New("music node changed originally accepted narration or timeline")
	}
	render.Directory = mixed.Directory
	render.Receipt.Music = &mixed.Receipt
	render.Receipt.VideoSHA256 = mixed.Receipt.VideoSHA
	return saveJSON(ctx, store, render)
}

func runVideoBGMReview(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("video-bgm-review", flag.ContinueOnError)
	video := fs.String("video", "", "local source-bound dry review MP4")
	sha := fs.String("video-sha256", "", "exact approved dry MP4 SHA-256")
	output := fs.String("output", "", "new private output directory")
	bgm := addBGMFlags(fs)
	if e := fs.Parse(args); e != nil {
		return e
	}
	if fs.NArg() != 0 || *video == "" || *output == "" || !canonicalEditorialHash(*sha) {
		return errors.New("video-bgm-review requires exact dry MP4, approval and new output root")
	}
	music, e := bgm.load()
	if e != nil {
		return e
	}
	if music == nil {
		return errors.New("music review must request approved music")
	}
	dry, e := filepath.Abs(*video)
	if e != nil {
		return e
	}
	out, e := filepath.Abs(*output)
	if e != nil {
		return e
	}
	if e = os.Mkdir(out, 0700); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	store, e := artifact.NewFilesystem(filepath.Join(out, "private-cas"), maxArtifact)
	if e != nil {
		return e
	}
	r, e := runBGMMixNode(ctx, store, productionResources{OutputRoot: out, MediaRoots: []string{filepath.Dir(dry)}, BGM: music}, musicCandidateInput{dry, *sha})
	if e != nil {
		return e
	}
	source, e := containedMediaPath(out, filepath.Join(r.Directory, "final.mp4"))
	if e != nil {
		return e
	}
	final := filepath.Join(out, "review.mp4")
	if e = copyAcceptedVideoVerified(source, final, r.Receipt.VideoSHA); e != nil {
		return e
	}
	review := struct {
		Status    string `json:"status"`
		Candidate string `json:"candidate"`
		musicCandidateResult
	}{"music_review_candidate_only_no_release_verdict", final, r}
	b, e := json.MarshalIndent(review, "", "  ")
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(out, "music-review.json"), b, 0600); e != nil {
		return e
	}
	fmt.Fprintln(w, string(b))
	return nil
}
