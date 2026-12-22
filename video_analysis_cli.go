package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func runVideoAnalysis(command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	from := fs.String("from", "", "video ingestion report or baseline template reference")
	timeline := fs.String("timeline", "", "source-bound video timeline reference")
	holdout := fs.String("holdout", "", "distinct video template reference")
	topic := fs.String("topic", "", "template topic")
	maxFrames := fs.Int("max-frames", 0, "explicit frame analysis budget")
	vision := fs.String("vision", "", "trusted local vision executable (JPEG stdin, JSON stdout)")
	visionArgs := fs.String("vision-args", "", "JSON array of trusted vision executable arguments")
	visionID := fs.String("vision-id", "", "vision provider and model version")
	paddle := fs.String("paddle-script", "", "absolute PaddleOCR provider.py path; -ocr specifies Python")
	ocr := fs.String("ocr", "", "trusted local Tesseract executable")
	ocrID := fs.String("ocr-id", "", "OCR provider and language-data version")
	language := fs.String("ocr-language", "chi_sim+eng", "local Tesseract language data")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *from == "" {
		return errors.New("video command requires -from")
	}
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	ref, err := parseRecipeArtifactRef(*from)
	if err != nil || ref == nil {
		return errors.New("invalid source reference")
	}
	var result any
	switch command {
	case "video-analyze":
		t, err := parseRecipeArtifactRef(*timeline)
		if err != nil || t == nil || (*vision == "" && *ocr == "") ||
			(*vision != "" && *visionID == "") || (*paddle != "" && (*ocr == "" || *ocrID != "")) || (*paddle == "" && *ocr != "" && *ocrID == "") {
			return errors.New("analysis requires timeline, explicit trusted provider identities and frame budget")
		}
		var vp videoingest.VisionProvider
		var op videoingest.OCRProvider
		if *vision != "" {
			var argv []string
			if *visionArgs != "" && json.Unmarshal([]byte(*visionArgs), &argv) != nil {
				return errors.New("vision arguments must be a JSON string array")
			}
			vp = videoingest.CommandVision{Executable: *vision, Args: argv, Version: *visionID}
		}
		if *paddle != "" {
			op = videoingest.PaddleOCR{Python: *ocr, Script: *paddle}
		} else if *ocr != "" {
			op = videoingest.TesseractOCR{Executable: *ocr, Language: *language, Version: *ocrID}
		}
		report, err := artifact.ReadJSON[videoingest.Report](ctx, store, *ref, maxArtifact)
		if err != nil {
			return err
		}
		if report.Analysis != nil {
			return errors.New("analyze the original immutable ingestion report, not an enriched report")
		}
		analysis, err := videoingest.AnalyzeFrames(ctx, store, report, *t, *maxFrames, vp, op)
		if err != nil {
			return err
		}
		a, err := saveJSON(ctx, store, analysis)
		if err != nil {
			return err
		}
		report.Analysis = &a
		if _, err := videoingest.AnalysisEvidence(ctx, store, report); err != nil {
			return err
		}
		result = report
	case "video-template":
		t, err := videoingest.CompileTemplate(ctx, store, *ref, *topic)
		if err != nil {
			return err
		}
		result = t
	case "video-template-evaluate":
		held, err := parseRecipeArtifactRef(*holdout)
		if err != nil || held == nil {
			return errors.New("independent holdout template required")
		}
		base, err := artifact.ReadJSON[videoingest.Template](ctx, store, *ref, maxArtifact)
		if err != nil {
			return err
		}
		candidate, err := artifact.ReadJSON[videoingest.Template](ctx, store, *held, maxArtifact)
		if err != nil {
			return err
		}
		// Never accept stored aggregate metrics without recomputing them.
		for _, item := range []videoingest.Template{base, candidate} {
			rebuilt, err := videoingest.CompileTemplate(ctx, store, item.Report, item.Topic)
			if err != nil || !sameRecipeJSON(item, rebuilt) {
				return errors.New("template differs from source evidence")
			}
		}
		comparison, err := videoingest.CompareTemplates(base, candidate)
		if err != nil {
			return err
		}
		result = struct {
			Baseline   artifact.Ref                   `json:"baseline"`
			Holdout    artifact.Ref                   `json:"holdout"`
			Comparison videoingest.TemplateEvaluation `json:"comparison"`
		}{*ref, *held, comparison}
	default:
		return errors.New("unknown video analysis command")
	}
	out, err := saveJSON(ctx, store, result)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}
