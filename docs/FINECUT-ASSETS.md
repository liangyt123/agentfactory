# Fine-cut illustrations (V4)

This incremental change targets V3 commit `0346e8e952288ea02687abefe32d6f9d88de48fc`. Asset-enhanced production remains an explicit experimental profile. It does not change the approved fine-cut runtime catalog or require user-supplied images.

## Local run

Windows PowerShell, using the existing `produce.ps1` launcher:

```powershell
.\tools\video\produce.ps1 -Source "E:\video\raw.mp4" -Layout explain-semantic -Cuts pauses -AutoAssets
```

With public-topic search enabled, use your own descriptive Wikimedia user agent and contact. A locally installed Ollama embedding model is optional but useful for cross-language matching of Chinese captions and English asset metadata:

```powershell
.\tools\video\produce.ps1 -Source "E:\video\raw.mp4" -Layout explain-semantic -Cuts pauses -AssetCommonsUserAgent "AgentFactory/0.1 (your actual contact)" -AssetModel "nomic-embed-text:latest"
```

Use the exact installed model tag. Omit `-AssetModel` for lexical matching without extra model installation. No private transcript is sent to Wikimedia; only fixed public-topic strings may leave the process. Network access is opt-in and bounded. When no appropriate online image is acquired, a bounded programmatic illustration can be generated for a recognized topic. If it does not pass relevance matching or no approved topic is recognized, the semantic cards and captions remain unchanged. Generated drawings are marked 示意图. Network failures are recorded; there is no mandatory remote image generation. The initial Commons filter accepts only public-domain or CC0 metadata with no reported restrictions; this is not independent copyright clearance or evidence that an image is factually relevant.

Optional local library (the video-only path does not require it):

```json
[{"id":"building","file":"building.jpg","description":"美国财政部大楼 US Treasury building"}]
```

```sh
go run . finecut-assets-index -root /private/assets -manifest /private/manifest.json > data/assets-ref.json
```

Pass `-AssetLibrary data/assets-ref.json` to the Windows launcher, or `-asset-library data/assets-ref.json` to `video-produce`. Use `finecut-assets-attach -source ... -from ... -library ...` to attach to an existing direct `hyperframes-compile` plan. The local library reference, source-bound search/embedding ledger, acquired image bytes and license metadata are persisted in the private artifact store; replay does not call the network or model. Do not upload these private artifacts to GitHub.

## Scope and acceptance

An image is normalized to a bounded 576x300 JPEG. At most eight nonoverlapping illustrations are displayed in the explanatory layout's upper slot, never on top of presenter, captions or a source-bound card. Match scores are proxies; ambiguous and low-scoring results abstain. In addition to V3 structural and speech checks, the renderer hashes staged assets and measures the actual decoded MP4 at each illustration midpoint. A mismatch blocks acceptance. These measurements cannot establish exact human perception, copyright status, factual accuracy, or aesthetic quality. No new chart data or factual claims are invented.

The offline provider generates bounded abstract pictograms for recognized subjects (government institutions, container ships, solar panels, wind turbines and rabbits). It is deterministic and requires no image model. New photorealistic illustrations from an image model and advanced animation generation remain separate extensions; no external image model is required. Programmatic text cards remain the fallback for unknown topics. Automated network search currently recognizes a small fixed vocabulary, not arbitrary open-domain visual planning. No automatic promotion of the asset-enhanced profile: it must first be tested on independent real footage.

Validation: isolated Go race tests with actual FFmpeg synthetic frames, local matching and simulated Wikimedia responses; full repository and actual HyperFrames/ASR run need verification on a Go 1.25+ host. Network fetching was not tested against live Commons in the restricted environment.
