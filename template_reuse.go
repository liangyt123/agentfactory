package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const templateReusePolicy = "agentfactory.template-reuse/v1"

var templateRevision = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/@-]{0,95}$`)

type templateReuseContext struct {
	Template, Revision, Agent, Renderer, Entry, Route, BridgeConfig, FFmpeg, FFprobe string
}
type templateReuseRecord struct {
	Policy, Key string
	Profile     artifact.Ref
}

func fileReuseHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 256<<20 {
		return "", errors.New("invalid pinned executable for template reuse")
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, (256<<20)+1))
	if err != nil {
		return "", err
	}
	if n != st.Size() {
		return "", errors.New("pinned executable changed while hashing")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func newTemplateReuseContext(sha, revision, executable, entry string, p *decisionProvider) (templateReuseContext, error) {
	out := templateReuseContext{Template: sha, Revision: revision, Route: "file"}
	if !templateRevision.MatchString(revision) || p == nil || p.kind != "external" {
		return out, errors.New("template reuse requires a pinned external-reviewer revision")
	}
	agent, err := os.Executable()
	if err != nil {
		return out, err
	}
	out.Agent, err = fileReuseHash(agent)
	if err == nil {
		_, revision, e := configuredPaddle()
		if e != nil {
			return out, e
		}
		if revision != "" {
			out.Agent = digest([]byte(out.Agent + revision))
		}
	}
	if err != nil {
		return out, err
	}
	executable, err = exec.LookPath(executable)
	if err != nil {
		return out, err
	}
	out.Renderer, err = fileReuseHash(executable)
	if err != nil {
		return out, err
	}
	if entry != "" {
		out.Entry, err = fileReuseHash(entry)
		if err != nil {
			return out, err
		}
	}
	for _, tool := range []struct {
		name   string
		digest *string
	}{{"ffmpeg", &out.FFmpeg}, {"ffprobe", &out.FFprobe}} {
		path, err := exec.LookPath(tool.name)
		if err != nil {
			return out, err
		}
		*tool.digest, err = fileReuseHash(path)
		if err != nil {
			return out, err
		}
	}
	if p.bridge != nil {
		out.Route = p.bridge.routeName()
		if !validDecisionSHA256(p.bridge.configDigest) {
			return out, errors.New("template reuse requires verified decision bridge configuration")
		}
		out.BridgeConfig = p.bridge.configDigest
		for _, kind := range []string{"image/jpeg", "audio/wav", "video/mp4"} {
			if p.bridge.supportsAttachment(kind) {
				out.Route += "/" + kind
			}
		}
	}
	return out, nil
}

func (t templateReuseContext) key() string {
	raw, _ := json.Marshal(struct {
		Policy  string
		Context templateReuseContext
	}{templateReusePolicy, t})
	return digest(raw)
}

func readStudyArtifact(ctx context.Context, store artifact.Store, ref artifact.Ref) error {
	if ref.Validate() != nil || ref.Size <= 0 || ref.Size > 4<<20 {
		return errors.New("invalid cached reference evidence bounds")
	}
	r, err := store.Open(ctx, ref)
	if err != nil {
		return err
	}
	defer r.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(r, (4<<20)+1))
	if err != nil || n != ref.Size || hex.EncodeToString(h.Sum(nil)) != ref.SHA256 {
		return errors.New("cached reference evidence differs from its content address")
	}
	return nil
}

// Only the immutable reference measurement and reviewed attachments. Wiki,
// research history, source-specific storyboard, render and holdout are not reused.
func reusableTemplateStudy(p templateReference) templateReference {
	return templateReference{Rhythm: p.Rhythm, Cuts: p.Cuts, ShotFrames: p.ShotFrames, ShotCadence: p.ShotCadence, FlashCount: p.FlashCount, Visual: p.Visual, Motion: p.Motion}
}

func validateReusableTemplate(ctx context.Context, store artifact.Store, p templateReference, sha string) error {
	if sha != p.Rhythm.SourceSHA || p.Rhythm.Samples < 4 || p.ShotFrames < 12 || p.Wiki != nil || len(p.Evidence)+len(p.KnowledgeFacts)+len(p.Unknowns)+len(p.Failures) > 0 {
		return errors.New("reference cache contains mismatched or order-specific evidence")
	}
	if _, err := readLearningWiki(ctx, store, p.LearningWiki); err != nil {
		return err
	}
	if err := validateVideoTemplateCheckpoint("motion", p, false); err != nil {
		return err
	}
	if len(p.Visual.Stills) != 18 || p.Visual.ReviewProtocol != "template-finding-review/v1" || p.Motion.ReviewProtocol != "template-finding-review/v1" || p.Motion.AudioStatus != "reviewed" {
		return errors.New("reference reuse requires current complete visual and synchronized audio evidence")
	}
	for _, s := range p.Visual.Stills {
		if err := readStudyArtifact(ctx, store, s.Image); err != nil {
			return err
		}
	}
	for _, c := range p.Motion.Clips {
		if err := readStudyArtifact(ctx, store, c.FrameSheet); err != nil {
			return err
		}
		if p.Motion.AudioStatus == "reviewed" {
			if err := readStudyArtifact(ctx, store, c.Audio); err != nil {
				return err
			}
		}
		if c.Media != nil {
			if err := readStudyArtifact(ctx, store, *c.Media); err != nil {
				return err
			}
		}
	}
	return nil
}

func loadReusableTemplate(ctx context.Context, store artifact.Store, root string, t templateReuseContext) (templateReference, bool, error) {
	var empty templateReference
	key := t.key()
	raw, err := readVideoResumeFile(filepath.Join(root, key+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return empty, false, nil
	}
	if err != nil {
		return empty, false, err
	}
	var rec templateReuseRecord
	if json.Unmarshal(raw, &rec) != nil || rec.Policy != templateReusePolicy || rec.Key != key || rec.Profile.Validate() != nil {
		return empty, false, errors.New("invalid template reuse receipt")
	}
	p, err := artifact.ReadJSON[templateReference](ctx, store, rec.Profile, maxArtifact)
	if err != nil {
		return empty, false, err
	}
	if err := validateReusableTemplate(ctx, store, p, t.Template); err != nil {
		return empty, false, err
	}
	return p, true, nil
}

func saveReusableTemplate(ctx context.Context, store artifact.Store, root string, t templateReuseContext, p templateReference) error {
	p = reusableTemplateStudy(p)
	if err := validateReusableTemplate(ctx, store, p, t.Template); err != nil {
		return err
	}
	ref, err := saveJSON(ctx, store, p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	key := t.key()
	raw, err := json.Marshal(templateReuseRecord{templateReusePolicy, key, ref})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(root, ".template-study-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, err = f.Write(raw)
	if e := errors.Join(err, f.Sync(), f.Close()); e != nil {
		return e
	}
	err = os.Link(tmp, filepath.Join(root, key+".json"))
	if errors.Is(err, os.ErrExist) {
		_, _, err = loadReusableTemplate(ctx, store, root, t)
		return err
	}
	if err != nil {
		return fmt.Errorf("write template reuse receipt: %w", err)
	}
	return nil
}
