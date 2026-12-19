package main

import (
	"github.com/liangyt123/agentfactory/internal/frameproof"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Nominal artifact contracts distinguish domain objects with the same JSON
// representation. Registration and domain validators remain authoritative.
func isArtifactContract(kind string) bool {
	return strings.HasPrefix(kind, "artifact-") && recipeIdentifier.MatchString(kind) && len(kind) > len("artifact-")
}

type productionResources struct {
	BGM                *backgroundMusic
	FrameAcceptance    *frameproof.Locked
	Source             string
	OutputRoot         string
	RenderRoot         string
	MediaRoots         []string
	RuntimeCatalog     string
	GameImage          string
	ASRPython          string
	ASRModel           string
	HFExecutable       string
	HFEntry            string
	hfRenderer         hfRenderer
	ReplicaApproval    *artifact.Ref
	FineAssets         *fineAssetConfig
	ParagraphPlan      *artifact.Ref
	PhotoMattes        *artifact.Ref
	NativeRoute        *artifact.Ref
	LedgerContinuity   bool
	OpeningExhibit     *artifact.Ref
	ProjectAuthor      *directorProjectAuthor
	ProjectDB          string
	AuthorSourceTables bool
	ReviewRender       *templateCandidateQualityCheckpoint
	ReadingRepair      *templaterules.YAMLRecord
	ProjectCoverage    *artifact.Ref
	RetakeGate         bool
	TemplateProfile    *artifact.Ref
	TemplateRuleDB     string
	TemplateRule       *artifact.Ref
	TemplateModel      *decisionProvider
	ExperienceRoot     string
	SourceOnlyCaptions bool
	SourceCaptionRef   *artifact.Ref
	CaptionPreflight   *artifact.Ref
	CaptionResolution  *artifact.Ref
	ObservedReveal     *observedRevealExperiment
}

func (r productionResources) renderRoot() string {
	if r.RenderRoot != "" {
		return r.RenderRoot
	}
	return r.OutputRoot
}

func (r productionResources) mediaRoots() []string {
	roots := make([]string, 0, 1+len(r.MediaRoots))
	if r.OutputRoot != "" {
		roots = append(roots, r.OutputRoot)
	}
	for _, root := range r.MediaRoots {
		if root == "" {
			continue
		}
		duplicate := false
		for _, existing := range roots {
			if filepath.Clean(existing) == filepath.Clean(root) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			roots = append(roots, root)
		}
	}
	return roots
}

func contractField(name, kind string) recipeField {
	return recipeField{Name: name, Type: kind, Required: true, Description: name}
}

func capabilityRef(in productionValues, key string) (artifact.Ref, error) {
	var ref artifact.Ref
	if json.Unmarshal(in[key], &ref) != nil || ref.Validate() != nil || ref.MediaType != "application/json" {
		return ref, errors.New("invalid artifact input: " + key)
	}
	return ref, nil
}

func capabilityOutput(key string, ref artifact.Ref) (productionValues, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(ref)
	if err != nil {
		return nil, err
	}
	return productionValues{key: raw}, nil
}

type cutDecisionArtifact struct {
	SchemaVersion string                  `json:"schema_version"`
	Plan          artifact.Ref            `json:"plan"`
	Approval      artifact.Ref            `json:"approval"`
	EDL           videoingest.RoughCutEDL `json:"edl"`
}

func loadCutDecision(ctx context.Context, store artifact.Store, ref artifact.Ref) (cutDecisionArtifact, videoingest.RoughCutPlan, videoingest.CutApproval, error) {
	var plan videoingest.RoughCutPlan
	var approval videoingest.CutApproval
	out, err := artifact.ReadJSON[cutDecisionArtifact](ctx, store, ref, maxArtifact)
	if err != nil {
		return out, plan, approval, err
	}
	if out.SchemaVersion != "agentfactory.cut-decision/v1" {
		return out, plan, approval, errors.New("invalid cut decision schema")
	}
	plan, approval, err = loadCutDecisionInputs(ctx, store, out.Plan, out.Approval)
	if err != nil {
		return out, plan, approval, err
	}
	edl, err := videoingest.BuildRoughCutEDL(plan, approval.IDs)
	if err != nil || !sameRecipeJSON(edl, out.EDL) {
		return out, plan, approval, errors.New("cut decision differs from approved EDL")
	}
	return out, plan, approval, nil
}

func loadCutDecisionInputs(ctx context.Context, store artifact.Store, planRef, approvalRef artifact.Ref) (videoingest.RoughCutPlan, videoingest.CutApproval, error) {
	var approval videoingest.CutApproval
	plan, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, planRef, maxArtifact)
	if err != nil {
		return plan, approval, err
	}
	approval, err = artifact.ReadJSON[videoingest.CutApproval](ctx, store, approvalRef, maxArtifact)
	if err != nil || approval.Plan != planRef || approval.IDs == nil {
		return plan, approval, errors.New("approval is not bound to cut plan")
	}
	speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, plan.Transcript, maxArtifact)
	if err != nil {
		return plan, approval, err
	}
	tokens, err := videoingest.CutTokens(speech, plan.Source)
	if err != nil || !sameRecipeJSON(tokens, plan.Tokens) {
		return plan, approval, errors.New("cut plan differs from original token ledger")
	}
	return plan, approval, nil
}

// Trusted registrations are assembled by the host, not by model output.
// Pure artifact transformations are available without a local media path.
// Effectful capabilities require explicit operator configuration.
func applicationProductionCatalog(store artifact.Store, resources productionResources) []productionHandler {
	out := builtinProductionCatalog()
	add := func(domain, id, purpose string, in, result []recipeField, replay, reuse bool, fn func(context.Context, productionValues) (productionValues, error)) {
		out = append(out, productionHandler{
			ReplaySafe: replay, Reusable: reuse,
			Descriptor: productionCapabilityDescriptor{Domain: domain, ID: id, Version: "v1", Purpose: purpose, Inputs: in, Outputs: result},
			Execute: func(ctx context.Context, values productionValues) (productionValues, error) {
				if store == nil {
					return nil, errors.New("artifact store required")
				}
				return fn(ctx, values)
			},
		})
	}
	addVersion := func(version, domain, id, purpose string, in, result []recipeField, replay, reuse bool, fn func(context.Context, productionValues) (productionValues, error)) {
		add(domain, id, purpose, in, result, replay, reuse, fn)
		out[len(out)-1].Descriptor.Version = version
	}
	decision := contractField("decision", "artifact-cut-decision")
	add("video", "roughcut_decision", "Compile an explicit approved roughcut EDL; structural only",
		[]recipeField{contractField("plan", "artifact-roughcut-plan"), contractField("approval", "artifact-cut-approval")}, []recipeField{decision}, true, true,
		func(ctx context.Context, in productionValues) (productionValues, error) {
			p, err := capabilityRef(in, "plan")
			if err != nil {
				return nil, err
			}
			a, err := capabilityRef(in, "approval")
			if err != nil {
				return nil, err
			}
			plan, approval, err := loadCutDecisionInputs(ctx, store, p, a)
			if err != nil {
				return nil, err
			}
			edl, err := videoingest.BuildRoughCutEDL(plan, approval.IDs)
			if err != nil {
				return nil, err
			}
			ref, err := saveJSON(ctx, store, cutDecisionArtifact{"agentfactory.cut-decision/v1", p, a, edl})
			if err != nil {
				return nil, err
			}
			return capabilityOutput("decision", ref)
		})
	add("video", "roughcut_subtitles", "Map approved retained tokens onto the output timeline",
		[]recipeField{decision}, []recipeField{contractField("subtitles", "artifact-subtitle-plan")}, true, true,
		func(ctx context.Context, in productionValues) (productionValues, error) {
			ref, err := capabilityRef(in, "decision")
			if err != nil {
				return nil, err
			}
			d, plan, _, err := loadCutDecision(ctx, store, ref)
			if err != nil {
				return nil, err
			}
			srt, err := videoingest.RoughCutSubtitles(plan, d.EDL)
			if err != nil {
				return nil, err
			}
			result, err := saveJSON(ctx, store, map[string]any{"schema_version": "agentfactory.subtitle-plan/v1", "decision": ref, "srt": srt})
			if err != nil {
				return nil, err
			}
			return capabilityOutput("subtitles", result)
		})
	add("video", "template_compile", "Derive a candidate template profile from evidence-linked video analysis",
		[]recipeField{contractField("report", "artifact-video-report"), contractField("topic", "string")}, []recipeField{contractField("template", "artifact-video-template")}, true, true,
		func(ctx context.Context, in productionValues) (productionValues, error) {
			ref, err := capabilityRef(in, "report")
			if err != nil {
				return nil, err
			}
			var topic string
			if err := json.Unmarshal(in["topic"], &topic); err != nil {
				return nil, err
			}
			t, err := videoingest.CompileTemplate(ctx, store, ref, topic)
			if err != nil {
				return nil, err
			}
			result, err := saveJSON(ctx, store, t)
			if err != nil {
				return nil, err
			}
			return capabilityOutput("template", result)
		})
	add("game", "game_inspect", "Validate immutable browser-game candidate files without executing them",
		[]recipeField{contractField("candidate", "artifact-game-candidate")}, []recipeField{contractField("manifest", "artifact-game-manifest")}, true, true,
		func(ctx context.Context, in productionValues) (productionValues, error) {
			ref, err := capabilityRef(in, "candidate")
			if err != nil {
				return nil, err
			}
			files, err := loadGameCandidateFiles(ctx, store, ref)
			if err != nil {
				return nil, err
			}
			hashes := map[string]string{}
			for name, raw := range files {
				hashes[name] = digest(raw)
			}
			result, err := saveJSON(ctx, store, map[string]any{"schema_version": "agentfactory.game-manifest/v1", "candidate": ref, "files": hashes})
			if err != nil {
				return nil, err
			}
			return capabilityOutput("manifest", result)
		})
	if resources.Source != "" && resources.OutputRoot != "" {
		add("video", "roughcut_render", "Render a source-bound approved EDL using operator-authorized local media",
			[]recipeField{decision}, []recipeField{contractField("export", "artifact-roughcut-export"), contractField("media", "artifact-rendered-media")}, false, false,
			func(ctx context.Context, in productionValues) (productionValues, error) {
				ref, err := capabilityRef(in, "decision")
				if err != nil {
					return nil, err
				}
				d, plan, approval, err := loadCutDecision(ctx, store, ref)
				if err != nil {
					return nil, err
				}
				speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, plan.Transcript, maxArtifact)
				if err != nil {
					return nil, err
				}
				tools := videoingest.FFmpegToolchain{}
				fresh, err := rebuildRoughCutPlan(ctx, store, resources.Source, tools, speech, plan)
				if err != nil || !sameRecipeJSON(fresh, plan) {
					return nil, errors.New("roughcut plan does not match authorized source")
				}
				if err := checkRuntimeApproval(ctx, store, resources.RuntimeCatalog, approval, plan); err != nil {
					return nil, err
				}
				dir, err := os.MkdirTemp(resources.OutputRoot, "roughcut-")
				if err != nil {
					return nil, err
				}
				renderCut := videoingest.RenderRoughCut
				if resources.ObservedReveal != nil {
					renderCut = videoingest.PreserveNormalizedKeepRoughCut
				}
				receipt, err := renderCut(ctx, resources.Source, filepath.Join(dir, "export"), tools, plan, approval.IDs)
				if err != nil {
					return nil, err
				}
				result, err := saveJSON(ctx, store, roughCutExport{Plan: d.Plan, Approval: d.Approval, Receipt: receipt})
				if err != nil {
					return nil, err
				}
				media, err := saveJSON(ctx, store, compositionMedia{
					SchemaVersion: "agentfactory.rendered-media/v1", Export: result,
					Directory:   filepath.ToSlash(filepath.Join(filepath.Base(dir), "export")),
					VideoSHA256: receipt.VideoSHA256, SubtitleSHA256: receipt.SubtitleSHA256,
				})
				if err != nil {
					return nil, err
				}
				values, err := capabilityOutput("export", result)
				if err != nil {
					return nil, err
				}
				m, err := capabilityOutput("media", media)
				if err != nil {
					return nil, err
				}
				values["media"] = m["media"]
				return values, nil
			})
		add("video", "roughcut_verify", "Check rendered media, independent output ASR and acoustic splices",
			[]recipeField{contractField("media", "artifact-rendered-media"), contractField("transcript", "artifact-speech")},
			[]recipeField{contractField("receipt", "artifact-roughcut-verification")}, false, false,
			func(ctx context.Context, in productionValues) (productionValues, error) {
				m, err := capabilityRef(in, "media")
				if err != nil {
					return nil, err
				}
				s, err := capabilityRef(in, "transcript")
				if err != nil {
					return nil, err
				}
				return verifyCompositionMediaFromRoots(ctx, store, resources.mediaRoots(), resources.Source, m, s, nil)
			})
		if resources.SourceOnlyCaptions {
			add("video", "roughcut_project_original", "Project retained original words through the verified rendered EDL without ASR",
				[]recipeField{contractField("media", "artifact-rendered-media")}, []recipeField{contractField("transcript", "artifact-speech")}, false, false,
				func(ctx context.Context, in productionValues) (productionValues, error) {
					media, err := capabilityRef(in, "media")
					if err != nil {
						return nil, err
					}
					return projectCompositionMedia(ctx, store, resources, media)
				})
		} else if resources.ASRModel != "" && resources.ASRPython != "" {
			addVersion("v2", "video", "roughcut_reasr", "Transcribe the rendered video using the explicitly configured offline ASR and preserve execution diagnostics",
				[]recipeField{contractField("media", "artifact-rendered-media")}, []recipeField{contractField("transcript", "artifact-speech")}, false, false,
				func(ctx context.Context, in productionValues) (productionValues, error) {
					m, err := capabilityRef(in, "media")
					if err != nil {
						return nil, err
					}
					if resources.ObservedReveal != nil && resources.ObservedReveal.ExactCache != nil {
						result, err := resources.ObservedReveal.reuseExact(ctx, store, resources, m)
						if err == nil {
							fmt.Fprintln(os.Stderr, "Exact-byte independent prior re-ASR cache hit; no final verification reused")
						}
						return result, err
					}
					return transcribeCompositionMedia(ctx, store, resources, m)
				})
		}
	}
	if verifierImagePattern.MatchString(resources.GameImage) {
		add("game", "game_verify", "Run an independently supplied browser suite in the authorized verifier image",
			[]recipeField{contractField("candidate", "artifact-game-candidate"), contractField("suite", "artifact-runtime-suite")},
			[]recipeField{contractField("receipt", "artifact-game-runtime-receipt")}, false, false,
			func(ctx context.Context, in productionValues) (productionValues, error) {
				c, err := capabilityRef(in, "candidate")
				if err != nil {
					return nil, err
				}
				s, err := capabilityRef(in, "suite")
				if err != nil {
					return nil, err
				}
				suite, err := artifact.ReadJSON[runtimeSuite](ctx, store, s, 128<<10)
				if err != nil {
					return nil, err
				}
				result, _, status, err := verifyGameCandidate(ctx, store, c, s, suite, resources.GameImage, runIsolatedBrowser)
				if err != nil {
					return nil, err
				}
				if status != "passed" {
					return nil, errors.New("independent browser suite failed; receipt " + result.SHA256)
				}
				return capabilityOutput("receipt", result)
			})
	}
	if resources.TemplateRuleDB != "" {
		add("video", "resolve_template_rule", "Resolve and verify an immutable application rule and its evidence",
			[]recipeField{contractField(ruleSelectionField, "string")}, []recipeField{contractField(ruleResolutionField, "artifact-template-rule")}, true, false,
			func(ctx context.Context, in productionValues) (productionValues, error) {
				var raw string
				if err := json.Unmarshal(in[ruleSelectionField], &raw); err != nil {
					return nil, err
				}
				sel, err := templaterules.Parse(raw)
				if err != nil {
					return nil, err
				}
				rule, err := templaterules.Resolve(ctx, resources.TemplateRuleDB, sel)
				if err != nil {
					return nil, err
				}
				evidence, err := prepareProductionTemplate(ctx, store, rule)
				if err != nil {
					return nil, err
				}
				ref, err := saveJSON(ctx, store, evidence)
				if err != nil {
					return nil, err
				}
				return capabilityOutput(ruleResolutionField, ref)
			})
	}
	if resources.OutputRoot != "" {
		planInputs := []recipeField{contractField("media", "artifact-rendered-media"), contractField("transcript", "artifact-speech"), contractField("title", "string"), contractField("layout", "string")}
		prepareCaptions := func(ctx context.Context, in productionValues) (hfPlanRecord, error) {
			media, err := capabilityRef(in, "media")
			if err != nil {
				return hfPlanRecord{}, err
			}
			transcript, err := capabilityRef(in, "transcript")
			if err != nil {
				return hfPlanRecord{}, err
			}
			var title, layout string
			if json.Unmarshal(in["title"], &title) != nil || json.Unmarshal(in["layout"], &layout) != nil {
				return hfPlanRecord{}, errors.New("invalid editing layout or title")
			}
			export, source, _, _, err := loadCompositionMediaFromRoots(ctx, store, resources.mediaRoots(), media)
			if err != nil {
				return hfPlanRecord{}, err
			}
			if resources.RetakeGate {
				if err := gateResidualRetakes(ctx, store, resources.OutputRoot, source, transcript); err != nil {
					return hfPlanRecord{}, err
				}
			}
			if resources.ObservedReveal != nil {
				transcript, err = resources.ObservedReveal.apply(ctx, store, source, transcript)
				if err != nil {
					return hfPlanRecord{}, err
				}
			}

			if resources.SourceOnlyCaptions {
				if resources.SourceCaptionRef == nil {
					return hfPlanRecord{}, errors.New("missing bound original caption review")
				}
				b := sourceCaptionBinding{Media: media, Plan: export.Plan, Approval: export.Approval, SourceEvidence: *resources.SourceCaptionRef}
				record, err := compileHFPlan(ctx, store, source, transcript, &media, title, layout)
				if err != nil {
					return hfPlanRecord{}, err
				}
				return buildSourceCaptionDecision(ctx, store, record, b)
			}
			record, err := compileHFPlan(ctx, store, source, transcript, &media, title, layout)
			if err == nil && resources.TemplateProfile != nil && resources.ObservedReveal == nil {
				hypotheses, measureErr := measureCaptionHypotheses(ctx, store, record, export)
				if measureErr != nil {
					return hfPlanRecord{}, measureErr
				}
				var preflightRef artifact.Ref
				if resources.CaptionPreflight != nil {
					preflightRef = *resources.CaptionPreflight
				} else {
					_, preflightRef, err = buildCaptionPreflight(ctx, store, resources.TemplateModel, record, hypotheses, source, resources.OutputRoot, resources.ASRPython, resources.ASRModel)
				}
				if err == nil {
					var ref artifact.Ref
					if resources.CaptionResolution != nil {
						ref = *resources.CaptionResolution
					} else {
						ref, err = resolveCaptionPreflight(ctx, store, resources.TemplateModel, record, hypotheses, preflightRef, resources.OutputRoot)
					}
					if err == nil {
						record, err = buildAutomatedCaptionDecision(ctx, store, record, hypotheses, preflightRef, ref, source, resources.OutputRoot, resources.ASRPython, resources.ASRModel)
					}
				}
			}
			return record, err
		}
		addVersion("v8", "video", "hyperframes_plan", "Compile source-bound captions and validated typed infographic scene layers for controlled vertical layout",
			planInputs, []recipeField{contractField("editing_plan", "artifact-editing-plan")}, false, false,
			func(ctx context.Context, in productionValues) (productionValues, error) {
				record, err := prepareCaptions(ctx, in)

				if err == nil {
					record, err = prepareParagraphAndAssets(ctx, store, record, resources)
				}
				if err == nil && resources.ObservedReveal != nil {
					record.TemplateRule = resources.TemplateRule
					record.ReplicaApproval = new(artifact.Ref)
					*record.ReplicaApproval, err = buildObservedRevealApproval(ctx, store, record, resources.ObservedReveal.Facts, resources.ObservedReveal.Windows)
					if err == nil {
						record, err = buildTemplateScenes(ctx, store, record, *resources.TemplateProfile, nil)
					}
					if err == nil {
						_, err = verifyHFInputBinding(ctx, store, record)
					}
				}

				if err == nil && resources.TemplateProfile != nil && resources.ObservedReveal == nil {
					if resources.TemplateModel == nil {
						return nil, errors.New("template planning requires an authorized decision provider")
					}
					record.TemplateRule = resources.TemplateRule
					record.ReplicaApproval = resources.ReplicaApproval
					record, err = buildTemplateScenes(ctx, store, record, *resources.TemplateProfile, resources.TemplateModel)
				}
				if err != nil {
					return nil, err
				}

				if resources.ReplicaApproval != nil {
					record.ReplicaApproval = resources.ReplicaApproval
					if _, err := verifyHFInputBinding(ctx, store, record); err != nil {
						return nil, err
					}
				}
				result, err := saveJSON(ctx, store, record)
				if err != nil {
					return nil, err
				}
				return capabilityOutput("editing_plan", result)
			})
		if paragraphStageRequired(resources) {
			captionOut := contractField("caption_plan", "artifact-caption-plan")
			paragraphOut := contractField("paragraph_plan", "artifact-paragraph-plan")
			add("video", "video_caption_prepare", "Prepare the approved narration and caption clock", planInputs, []recipeField{captionOut}, false, false,
				func(ctx context.Context, in productionValues) (productionValues, error) {
					record, err := prepareCaptions(ctx, in)
					if err != nil {
						return nil, err
					}
					ref, err := saveJSON(ctx, store, record)
					if err != nil {
						return nil, err
					}
					return capabilityOutput(captionOut.Name, ref)
				})
			add("video", "paragraph_visual_plan", "Assign a visual obligation and fill-in recipe to each approved narration paragraph", []recipeField{captionOut}, []recipeField{paragraphOut}, false, false,
				func(ctx context.Context, in productionValues) (productionValues, error) {
					base, err := readPlanningStage(ctx, store, in, captionOut.Name)
					if err != nil {
						return nil, err
					}
					base, err = runParagraphVisualStage(ctx, store, base, resources)
					if err != nil {
						return nil, err
					}
					ref, err := saveJSON(ctx, store, base)
					if err != nil {
						return nil, err
					}
					return capabilityOutput(paragraphOut.Name, ref)
				})
			preparedOut := contractField("prepared_assets", "artifact-prepared-editorial-assets")
			lockedOut := contractField("locked_assets", "artifact-locked-editorial-assets")
			editorialStage := func(id, title string, input, output recipeField, stage func(context.Context, hfPlanRecord) (hfPlanRecord, error)) {
				add("video", id, title, []recipeField{input}, []recipeField{output}, false, false,
					func(ctx context.Context, in productionValues) (productionValues, error) {
						record, err := readPlanningStage(ctx, store, in, input.Name)
						if err != nil {
							return nil, err
						}
						record, err = stage(ctx, record)
						if err != nil {
							return nil, err
						}
						ref, err := saveJSON(ctx, store, record)
						if err != nil {
							return nil, err
						}
						return capabilityOutput(output.Name, ref)
					})
			}
			editorialStage("video_editorial_assets_prepare", "Stage required visuals against the approved paragraph plan", paragraphOut, preparedOut,
				func(ctx context.Context, base hfPlanRecord) (hfPlanRecord, error) {
					return prepareStoryboardAssets(ctx, store, base, resources)
				})
			editorialStage("video_editorial_assets_lock", "Verify required placements and lock the exact visual inputs", preparedOut, lockedOut,
				func(ctx context.Context, base hfPlanRecord) (hfPlanRecord, error) {
					return lockPreparedStoryboard(ctx, store, base, resources)
				})
			editorialStage("video_storyboard_from_prepared_assets", "Plan the source-bound storyboard from locked visual inputs", lockedOut, contractField("editing_plan", "artifact-editing-plan"),
				func(ctx context.Context, base hfPlanRecord) (hfPlanRecord, error) {
					return storyboardFromPreparedAssets(ctx, store, base, resources)
				})
		}

		if resources.HFExecutable != "" {
			addVersion("v16", "video", "hyperframes_render", "Render source-bound HyperFrames compositions with single-caption template overlays and inspect the actual MP4",
				[]recipeField{contractField("editing_plan", "artifact-editing-plan")},
				[]recipeField{contractField("render", "artifact-hyperframes-render")}, false, false,
				func(ctx context.Context, in productionValues) (productionValues, error) {
					plan, err := capabilityRef(in, "editing_plan")
					if err != nil {
						return nil, err
					}
					record, err := artifact.ReadJSON[hfPlanRecord](ctx, store, plan, maxArtifact)
					if err != nil || record.Media == nil {
						return nil, errors.New("composition requires an editing plan bound to rendered media")
					}
					if paragraphStageRequired(resources) {
						if err := requireRequestedAssetLock(record, resources); err != nil {
							return nil, err
						}
					}
					if resources.ObservedReveal != nil && record.ReplicaApproval == nil {
						return nil, errors.New("observed experiment renderer missing its source-bound reveal approval")
					}

					if resources.ReplicaApproval != nil && (record.ReplicaApproval == nil || *record.ReplicaApproval != *resources.ReplicaApproval) {
						return nil, errors.New("requested replica approval did not survive into the compiled editing plan")
					}
					_, source, _, _, err := loadCompositionMediaFromRoots(ctx, store, resources.mediaRoots(), *record.Media)
					if err != nil {
						return nil, err
					}
					dir, err := os.MkdirTemp(resources.renderRoot(), "hyperframes-")
					if err != nil {
						return nil, err
					}
					render := resources.hfRenderer
					if render == nil {
						render = videoingest.RenderHyperFrames
					}
					receipt, err := renderHFPlanWithRenderer(ctx, store, plan, record, source, filepath.Join(dir, "project"), videoingest.HyperFrames{Executable: resources.HFExecutable, Entry: resources.HFEntry}, render)
					if err != nil {
						return nil, err
					}
					receipt.Directory = filepath.ToSlash(filepath.Join(filepath.Base(dir), "project"))
					result, err := saveJSON(ctx, store, receipt)
					if err != nil {
						return nil, err
					}
					return capabilityOutput("render", result)
				})
		}
	}
	if resources.Source != "" && resources.HFExecutable != "" {
		add("video", "hyperframes_measure", "Collect a source-bound HyperFrames probe, cuts or look observation",
			[]recipeField{contractField("kind", "string")}, []recipeField{contractField("measurement", "artifact-hyperframes-measurement")}, false, false,
			func(ctx context.Context, in productionValues) (productionValues, error) {
				var kind string
				if json.Unmarshal(in["kind"], &kind) != nil {
					return nil, errors.New("invalid measurement kind")
				}
				m, err := videoingest.MeasureHyperFrames(ctx, videoingest.HyperFrames{Executable: resources.HFExecutable, Entry: resources.HFEntry}, resources.Source, kind)
				if err != nil {
					return nil, err
				}
				ref, err := saveJSON(ctx, store, m)
				if err != nil {
					return nil, err
				}
				return capabilityOutput("measurement", ref)
			})
	}
	if resources.BGM != nil {
		add("video", bgmCapability, "Verify approved instrumental and produce a bounded voice-safe mix before release",
			[]recipeField{contractField("dry_film", "artifact-dry-film")}, []recipeField{contractField("music_mix", "artifact-approved-background-mix")}, false, false,
			func(ctx context.Context, in productionValues) (productionValues, error) {
				return executeBGMNode(ctx, store, resources, in)
			})
	}
	return out
}

func checkRuntimeApproval(ctx context.Context, store artifact.Store, path string, approval videoingest.CutApproval, plan videoingest.RoughCutPlan) error {
	if approval.RuntimePolicy == nil && approval.RuntimeCatalog == nil {
		return nil
	}
	if plan.Policy.RecallRetakeSequences {
		return errors.New("experimental adjacent retake recall requires explicit review, not a legacy runtime approval")
	}
	if path == "" {
		return errors.New("runtime catalog required for runtime-bound approval")
	}
	catalog, head, err := loadCutRuntimeCatalog(ctx, store, path)
	if err != nil || head == nil || approval.RuntimePolicy == nil || approval.RuntimeCatalog == nil ||
		*head != *approval.RuntimeCatalog || catalog.Active != *approval.RuntimePolicy {
		return errors.New("runtime approval is stale or does not bind the active policy")
	}
	p, err := loadCutRuntimePolicy(ctx, store, catalog.Active)
	if err != nil || !sameRecipeJSON(approval.IDs, selectRuntimeCuts(plan, p)) {
		return errors.New("runtime approval differs from active policy selection")
	}
	return nil
}
