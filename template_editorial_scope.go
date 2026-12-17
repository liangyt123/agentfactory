package main

import "errors"

// The approved active mechanisms are per input. Unactivated mechanisms do
// not request assets or acquire time just because the template has a rule.
type editorialScope struct {
	Active       []string              `json:"active_mechanisms"`
	Dependencies []editorialDependency `json:"dependencies,omitempty"`
}
type editorialDependency struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

const productionEditorialRuleSchema = "agentfactory.editorial-preflight/v3"

func selectEditorialScope(version string, scope *editorialScope, t narrativeTarget, reaction, comparison map[string]editorialAnchor) (map[string]bool, error) {
	if version == editorialRuleSchema && scope == nil {
		// Historic v2 keeps its diagnostic two-family contract. Its active role
		// checks below retain the original order and rules, including missing assets.
		return map[string]bool{"reaction": true, "comparison": true}, nil
	}
	if scope == nil || len(scope.Active) == 0 || len(scope.Active) > 2 || len(scope.Dependencies) > 2 {
		return nil, errors.New("replica requires an explicit nonempty approved mechanism scope")
	}
	type span struct{ lo, hi int64 }
	spans := map[string]span{}
	active := map[string]bool{}
	for _, k := range scope.Active {
		if active[k] {
			return nil, errors.New("duplicate activated editorial mechanism")
		}
		var anchors map[string]editorialAnchor
		var first string
		switch k {
		case "reaction":
			anchors = reaction
			first = "reaction_base"
		case "comparison":
			anchors = comparison
			first = "shared_object"
		default:
			return nil, errors.New("unsupported editorial mechanism in selected scope")
		}
		lo, err := nativeChapterCue(t, anchors[first].Cue)
		if err != nil {
			return nil, err
		}
		hi, err := nativeChapterCue(t, anchors["return"].Cue)
		if err != nil || lo >= hi {
			return nil, errors.New("activated mechanism has no exact trigger and later release")
		}
		spans[k] = span{lo: lo, hi: hi}
		active[k] = true
	}
	if active["reaction"] && active["comparison"] {
		x, y := spans["reaction"], spans["comparison"]
		if x.lo < y.hi && y.lo < x.hi {
			return nil, errors.New("approved mechanism visual ownership overlaps")
		}
	}
	edges := map[editorialDependency]bool{}
	for _, e := range scope.Dependencies {
		if e.Before == e.After || !active[e.Before] || !active[e.After] || edges[e] || spans[e.Before].hi > spans[e.After].lo {
			return nil, errors.New("approved editorial trigger dependency is unfulfilled")
		}
		edges[e] = true
	}
	return active, nil
}
