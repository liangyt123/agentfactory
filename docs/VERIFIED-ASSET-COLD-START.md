# Verified-asset cold start (research only)

The existing template-rule SQLite stores an optional catalog of bounded, scoped
CAS references in the existing observed evidence-window contract. Registering a
catalog makes reviewed bytes available; it does not choose the first shot, infer
speaker intent, set any reference timestamp, or approve a delivery.

```sh
agentfactory template-rule-assets register -artifacts "$CAS" -db "$DB" \
  -base-rule 'audience-editorial@observed2' -rule 'audience-editorial@asset-trial1' \
  -trial-db "$FRESH_DB" -sources "$REVIEWED_ASSET_APPROVAL" \
  -source-assets "$DIGEST_NAMED_SOURCE_DIR" -asset-id foreign_holders

agentfactory template-rule-assets prepare -artifacts "$CAS" -db "$FRESH_DB" \
  -rule 'audience-editorial@asset-trial1' -source "$BARE_NARRATION" \
  -approved-narration "$REVIEWED_NARRATION" -target-asr "$TARGET_ASR" \
  -director-choice "$TYPED_CHOICE" -out "$FRESH_PRIVATE_DIR"
```

The acquisition verifier uses the already-reviewed source, MIME, digest and
source witness texts. The existing StepHarbor `resolve_template_rule`
capability verifies the immutable version and material references. The same
reference verification also runs when its resolution is read later. No node
or separate artifact store was introduced.

The explicit choice includes the exact rule hash, narration hash, asset ID,
target cue index, retained and incoming layer IDs, and release-on-entry
relation. The program does not inspect narration wording to decide whether
that choice is appropriate. It binds the reviewed narration to its actual
independent ASR clock, checks the cue lies within that source, and returns
a typed receipt and the exact neutral-extension document bytes in a new
private directory. Layer IDs are structural declarations on this slice,
not a validated/rendered composition. The example selection was explicitly
made for this scoped trial, not obtained from a live director model.

Do not open the materialized raw bytes as a web page. The eventual director
uses only explicitly typed/authorized assets, and a renderer must sanitize
and compile an appropriate document representation. `render_status: not_run`
is intentional; there is no HyperFrames output, production approval, or
generalization claim. Wrong version, unknown asset ID, changed cue binding,
and missing or altered CAS bytes stop before writing a work directory.
