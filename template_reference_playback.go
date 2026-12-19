package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/liangyt123/agentfactory/internal/storyplayback"
	"github.com/liangyt123/agentfactory/videoingest"
)

// Private enrollment belongs to the template owner, once per immutable version.
// It is separate from the closed generation DB and never runs in cue planning.
func runTemplateReviewEnroll(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("template-review-enroll", flag.ContinueOnError)
	db := fs.String("db", "", "closed production SQLite")
	pin := fs.String("pin", "", "exact frozen release pin")
	key := fs.String("rule", "", "exact name@version")
	source := fs.String("source", "", "private original template MP4")
	root := fs.String("library", "", "private review-only library outside any public site or output directory")
	windows := fs.String("windows", "", "optional preselected 30fps half-open intervals (start:end,...) independent of candidates")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *root == "" || !filepath.IsAbs(*root) || *source == "" {
		return errors.New("supply an absolute private review library and the original source")
	}
	ctx, err := bindFrozenTemplate(context.Background(), *db, *pin, *key)
	if err != nil {
		return err
	}
	return enrollPrivateReference(ctx, runtimeRelease(ctx).active, *source, *root, *windows, out)
}

func enrollPrivateReference(ctx context.Context, r releasedRule, source, root, windows string, out io.Writer) error {
	identity, err := videoingest.RoughCutSource(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil || identity.SHA256 != r.rule.TemplateSHA256 {
		return errors.New("review enrollment requires the original bytes of exactly this selected template")
	}
	frames := identity.DurationMS * 30 / 1000
	var spans []storyplayback.Clip
	if windows != "" {
		for _, w := range strings.Split(windows, ",") {
			a, b, ok := strings.Cut(w, ":")
			start, e1 := strconv.ParseInt(a, 10, 64)
			end, e2 := strconv.ParseInt(b, 10, 64)
			if !ok || e1 != nil || e2 != nil {
				return errors.New("expected exact start:end frame pairs")
			}
			spans = append(spans, storyplayback.Clip{Start: start, End: end})
		}
	} else {
		for at := int64(0); at < min(frames, 1800); at += 450 {
			spans = append(spans, storyplayback.Clip{Start: at, End: min(frames, at+450)})
		}
		// Widely separated later witnesses supplement the uninterrupted opening.
		for i := int64(1); i <= 3 && frames > 2280; i++ {
			at := 1800 + (frames-2040)*i/3
			if at >= spans[len(spans)-1].End && at+180 <= frames {
				spans = append(spans, storyplayback.Clip{Start: at, End: at + 180})
			}
		}
	}
	ref := storyplayback.Reference{Schema: "agentfactory.reference-playback/v1", Selector: r.entry.Selector, Source: identity.SHA256, Rule: r.rule.Digest, Profile: r.entry.ProfileSHA, Frames: frames, Clips: spans}
	for i := range ref.Clips {
		ref.Clips[i].SHA = strings.Repeat("0", 64)
	}
	if !ref.Valid() {
		return errors.New("invalid, unordered, or excessive reference windows")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, ".enroll-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var total int
	for i, w := range ref.Clips {
		raw, err := extractPhonePlayback(ctx, source, w.Start, w.End, 900, 365)
		if err != nil {
			return err
		}
		total += len(raw)
		if total > 10<<20 {
			return errors.New("reference witnesses exceed private review budget; use shorter distinct intervals")
		}
		ref.Clips[i].SHA = digest(raw)
		if err := os.WriteFile(filepath.Join(tmp, fmt.Sprintf("%02d.mp4", i)), raw, 0600); err != nil {
			return err
		}
	}
	check, err := videoingest.RoughCutSource(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil || check.SHA256 != ref.Source {
		return errors.New("reference changed during enrollment")
	}
	body, err := json.Marshal(ref)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "manifest.json"), body, 0600); err != nil {
		return err
	}
	dst := filepath.Join(root, ref.Rule)
	if err := os.Rename(tmp, dst); err != nil {
		existing, readErr := os.ReadFile(filepath.Join(dst, "manifest.json"))
		if readErr != nil || !bytes.Equal(existing, body) {
			return errors.New("cannot replace a frozen reference enrollment; create a new version")
		}
	}
	return json.NewEncoder(out).Encode(map[string]string{"selector": ref.Selector, "reference_sha256": ref.Source, "manifest_sha256": ref.Digest()})
}

// Stdio is not evidence of privacy. An explicitly trusted local-only worker
// must also run in a pre-isolated Linux network namespace, with only loopback.
// The operator is responsible for isolation of the trusted worker's IPC and
// filesystem; a configurable command is not an attested model.
func isolatedTemplateReview(p *decisionProvider) bool {
	if p == nil || p.agentPull || p.replay != nil || p.bridge == nil || !p.bridge.privateTemplateReview || !p.bridge.supportsVideo || p.bridge.review == nil {
		return false
	}
	return isolatedReviewNetwork()
}

func isolatedReviewNetwork() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	devs, err := net.Interfaces()
	if err != nil || len(devs) != 1 || devs[0].Flags&net.FlagLoopback == 0 {
		return false
	}
	self, e1 := os.Readlink("/proc/self/ns/net")
	init, e2 := os.Readlink("/proc/1/ns/net")
	return e1 == nil && e2 == nil && self != "" && self != init
}

var errReferencePreflight = errors.New("private automatic template review unavailable")

func preflightReferenceReview(ctx context.Context, p *decisionProvider) error {
	r := runtimeRelease(ctx)
	if r == nil {
		return fmt.Errorf("%w: no closed selected template", errReferencePreflight)
	}
	if localAesthetic(ctx) == nil && !isolatedTemplateReview(p) {
		return fmt.Errorf("%w: no approved isolated local continuous AV comparator; no candidate created", errReferencePreflight)
	}
	if _, _, err := privateReferenceWitnesses(r.active, os.Getenv("AF_PRIVATE_TEMPLATE_REVIEW_LIBRARY")); err != nil {
		return fmt.Errorf("%w: %v", errReferencePreflight, err)
	}
	return nil
}

func privateReferenceWitnesses(r releasedRule, root string) (*storyplayback.Reference, []decisionMedia, error) {
	if !filepath.IsAbs(root) {
		return nil, nil, errors.New("selected template not enrolled for private automatic aesthetic review")
	}
	dir := filepath.Join(root, r.rule.Digest)
	b, err := readDecision(filepath.Join(dir, "manifest.json"))
	var m storyplayback.Reference
	if err != nil || decodeDecision(b, &m) != nil || !m.Valid() || m.Rule != r.rule.Digest || m.Source != r.rule.TemplateSHA256 || m.Profile != r.entry.ProfileSHA || m.Selector != r.entry.Selector {
		return nil, nil, errors.New("selected template lacks an exact enrolled aesthetic baseline")
	}
	var media []decisionMedia
	total := 0
	for i, w := range m.Clips {
		path := filepath.Join(dir, fmt.Sprintf("%02d.mp4", i))
		stat, err := os.Lstat(path)
		if err != nil || !stat.Mode().IsRegular() || stat.Size() < 1000 || stat.Size() > 4<<20 {
			return nil, nil, errors.New("missing or invalid private reference witness")
		}
		raw, err := os.ReadFile(path)
		total += len(raw)
		if err != nil || total > 10<<20 || digest(raw) != w.SHA {
			return nil, nil, errors.New("changed private reference witness")
		}
		media = append(media, decisionMedia{Bytes: raw, Type: "video/mp4", Role: fmt.Sprintf("exact selected TEMPLATE reference, 1x frames [%d,%d); not the candidate", w.Start, w.End)})
	}
	return &m, media, nil
}
