//go:build !android

package main

import "github.com/liangyt123/stepharbor/plugins/artifact"

func newTemplateRuleArtifactStore(root string, _ bool) (artifact.Store, error) {
	return artifact.NewFilesystem(root, maxArtifact)
}
