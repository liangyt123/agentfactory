# Documentary comparison without model-authored pixels

Use `image_slots[].use = document_compare` when a shot is meant to compare two
actual records. Give it exactly two ordered `fields`, each with a preceding,
already completed caption `cue` ID and a literal `excerpt` of that approved cue.
This binds what the shot claims to compare; the excerpt is not itself an audit of
what the original document says. Use `explanation` (no fields) for conceptual art.
An unclassified image slot cannot pass the current production contract.

The trusted source reviewer must inspect both original page images, verify the
field and location in each, and approve the crops and reveal. Store the page
images in the private content-addressed store as JPEG/PNG. In a local
`agentfactory.document-comparison/v1` manifest put an `asset_id` and two `panels`:
each uses `field` (same cue and excerpt), `reviewed_source_image` (CAS ref),
`source_location` (page/section), and `crop_xywh` (four source-pixel integers).
Don't substitute a generic search image, remake a document, or add generated
numbers.

```sh
agentfactory document-comparison-stage -artifacts /private/cas \
  -manifest /private/reviewed-crops.json > /private/asset-library-ref.json
```

Use `-append-to existing-library-ref.json` to retain other approved assets.
This command produces a library reference, **not approval**. In the existing
asset reveal approval, bind the compiled image ID/digest and the two exact
`panels` as the image's `documentary` array alongside its existing mode
`facts` and word anchors. Use the normal pinned asset-library and reveal
approval flags. When compiling the scene, the program rereads the two original
source objects, checks their bytes, recomposes the two crops and compares the
result to both the approved digest and the actual staged JPEG. A substitute
does not pass even if its `synthetic` flag was turned off.

This route enforces source binding and does not infer the truth of an unseen
or fraudulent document, certify crop readability, or promote an unreviewed
candidate. Unavailable evidence is a sourcing blocker, not a reason to
dispatch to the schematic author.
