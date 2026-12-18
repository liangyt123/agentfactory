package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"sort"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// The local operator inputs reviewed crops. This command does not grant review
// approval; it just removes model-authored pixels from the evidence route.
func runDocumentaryComparisonStage(args []string, output io.Writer) error {
	fs := flag.NewFlagSet("document-comparison-stage", flag.ContinueOnError)
	cas := fs.String("artifacts", "", "private CAS containing the reviewed original images")
	manifest := fs.String("manifest", "", "local approved documentary crop manifest")
	base := fs.String("append-to", "", "optional existing asset library reference JSON file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *cas == "" || *manifest == "" {
		return errors.New("document-comparison-stage requires -artifacts and -manifest")
	}
	var m struct {
		Schema string             `json:"schema"`
		ID     string             `json:"asset_id"`
		Panels []documentaryPanel `json:"panels"`
	}
	if err := readNarrativeFile(*manifest, 16<<10, &m); err != nil {
		return err
	}
	if m.Schema != "agentfactory.document-comparison/v1" {
		return errors.New("invalid document comparison manifest schema")
	}
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	ctx := context.Background()
	jpg, err := composeDocumentaryComparison(ctx, store, m.Panels)
	if err != nil {
		return err
	}
	library := fineassets.Library{Schema: fineassets.Schema}
	if *base != "" {
		ref, err := parseRecipeArtifactRef(*base)
		if err != nil || ref == nil {
			return errors.New("invalid base asset library reference")
		}
		library, err = readPrivateCarryJSON[fineassets.Library](ctx, store, *ref, maxArtifact)
		if err != nil {
			return err
		}
	}
	sha := fineassets.Digest(jpg)
	library.Assets = append(library.Assets, fineassets.Asset{ID: m.ID, Description: "Reviewed document comparison", OriginalSHA: sha, SHA: sha, JPEG: jpg})
	sort.Slice(library.Assets, func(i, j int) bool { return library.Assets[i].ID < library.Assets[j].ID })
	if err := library.Validate(); err != nil {
		return err
	}
	ref, err := saveJSON(ctx, store, library)
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(ref)
}
