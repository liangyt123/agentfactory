//go:build android

package main

import (
	"github.com/liangyt123/agentfactory/internal/privatecas"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func newTemplateRuleArtifactStore(root string, frozen bool) (artifact.Store, error) {
	if frozen {
		return privatecas.New(root, maxArtifact)
	}
	return artifact.NewFilesystem(root, maxArtifact)
}
