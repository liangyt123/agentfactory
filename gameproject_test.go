package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func validGameProjectFixture() GameProject {
	return GameProject{
		SchemaVersion: gameProjectSchema, ID: "jade-valley", Title: "Jade Valley", Platform: "browser",
		Perspective: "top_down_2d", Viewport: GameViewport{Width: 960, Height: 576},
		Assets: []GameAsset{
			{ID: "grass", Path: "assets/grass.png", Kind: "tile", Width: 32, Height: 32, SHA256: strings.Repeat("a", 64), Collision: GameCollision{Mode: "none", Anchor: &GamePoint{}, Offset: &GamePoint{}}},
			{ID: "elder", Path: "assets/elder.png", Kind: "character", Width: 64, Height: 96, SHA256: strings.Repeat("b", 64), Collision: GameCollision{Mode: "alpha_mask", AlphaThreshold: 96, Anchor: &GamePoint{X: .5, Y: .9}, Offset: &GamePoint{}}},
			{ID: "wolf", Path: "assets/wolf.png", Kind: "character", Width: 64, Height: 64, SHA256: strings.Repeat("c", 64), Collision: GameCollision{Mode: "polygon", Anchor: &GamePoint{X: .5, Y: .8}, Offset: &GamePoint{}, Polygon: []GamePoint{{.2, .5}, {.5, .1}, {.8, .5}, {.7, .9}, {.3, .9}}}},
			{ID: "sword", Path: "assets/sword.png", Kind: "item", Width: 32, Height: 32, SHA256: strings.Repeat("d", 64), Collision: GameCollision{Mode: "none", Anchor: &GamePoint{}, Offset: &GamePoint{}}},
		},
		Scenes: []GameScene{{
			ID: "jade-valley", Width: 128, Height: 96, TileSize: 32,
			Tiles:  map[string]GameTile{"G": {Walkable: true, AssetID: "grass"}, "W": {Walkable: false}},
			Layers: []GameLayer{{ID: "ground", Kind: "tilemap", Visible: true, Rows: []string{"GGGG", "GWWG", "GGGG"}}},
		}},
		Dialogues: []GameDialogue{{ID: "elder-talk", Start: "start-node", Nodes: []GameDialogueNode{
			{ID: "start-node", Text: "Welcome, cultivator.", Options: []GameDialogueOption{{Text: "Accept the trial", Next: "accepted-node", Action: "accept_quest"}}},
			{ID: "accepted-node", Text: "Bring back the spirit herb.", Options: []GameDialogueOption{{Text: "Understood", Next: "start-node"}}},
		}}},
		Items:     []GameItem{{ID: "spirit-sword", Name: "Spirit Sword", Kind: "equipment", StackLimit: 1}, {ID: "spirit-herb", Name: "Spirit Herb", Kind: "material", StackLimit: 99}},
		Skills:    []GameSkill{{ID: "sword-art", Name: "Sword Art", QiCost: 3, ManaCost: 0, Cooldown: 1.5, Range: 48}},
		Equipment: []GameEquipment{{ID: "sword-equip", ItemID: "spirit-sword", Slot: "weapon", Stats: map[string]float64{"attack": 5}, SkillID: "sword-art"}},
		Entities: []GameEntity{
			{ID: "player", SceneID: "jade-valley", Kind: "player", AssetID: "elder", X: 32, Y: 32},
			{ID: "elder-npc", SceneID: "jade-valley", Kind: "npc", AssetID: "elder", X: 64, Y: 32, DialogueID: "elder-talk", QuestID: "first-trial"},
			{ID: "spirit-wolf", SceneID: "jade-valley", Kind: "enemy", AssetID: "wolf", X: 96, Y: 64},
		},
		Quests:     []GameQuest{{ID: "first-trial", NPCID: "elder-npc", Objectives: []GameObjective{{Kind: "defeat", TargetID: "spirit-wolf", Count: 1}, {Kind: "collect", TargetID: "spirit-herb", Count: 3}}, Rewards: []GameItemStack{{ItemID: "spirit-sword", Count: 1}}}},
		Acceptance: []GameScenario{{ID: "first-trial-flow", Steps: []GameScenarioStep{{Action: "interact", TargetID: "elder-npc"}, {Action: "attack", TargetID: "spirit-wolf"}, {Action: "collect", TargetID: "spirit-herb"}, {Action: "equip", TargetID: "spirit-sword"}, {Action: "save"}, {Action: "load"}}, Assertions: []GameAssertion{{Path: "state.quest.first-trial.completed", Equals: true}, {Path: "state.inventory.spirit-sword.count", Minimum: floatPointer(1)}}}},
	}
}

func floatPointer(v float64) *float64 { return &v }

func TestGameProjectContractAcceptsLinkedPlayableProject(t *testing.T) {
	p := validGameProjectFixture()
	if err := ValidateGameProject(p); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeGameProject(raw)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.ID != p.ID || len(decoded.Quests) != 1 || len(decoded.Acceptance) != 1 {
		t.Fatal("round-trip lost project content")
	}
}

func TestGameProjectRejectsUnknownFieldsAndTrailingData(t *testing.T) {
	raw, _ := json.Marshal(validGameProjectFixture())
	withUnknown := strings.TrimSuffix(string(raw), "}") + `, "silent_default": true}`
	if _, err := DecodeGameProject([]byte(withUnknown)); err == nil {
		t.Fatal("unknown project field accepted")
	}
	if _, err := DecodeGameProject(append(raw, []byte("{}")...)); err == nil {
		t.Fatal("trailing JSON accepted")
	}
}

func TestGameProjectRejectsUnsafeAssetsAndImplicitCollisionDefaults(t *testing.T) {
	for name, mutate := range map[string]func(*GameProject){
		"path traversal":           func(p *GameProject) { p.Assets[0].Path = "../outside.png" },
		"invalid hash":             func(p *GameProject) { p.Assets[0].SHA256 = "not-a-hash" },
		"silent collider geometry": func(p *GameProject) { p.Assets[0].Collision.Radius = 12 },
		"bad anchor":               func(p *GameProject) { p.Assets[1].Collision.Anchor.X = 1.5 },
		"missing sprite asset":     func(p *GameProject) { p.Entities[0].AssetID = "missing" },
	} {
		t.Run(name, func(t *testing.T) {
			p := validGameProjectFixture()
			mutate(&p)
			if err := ValidateGameProject(p); err == nil {
				t.Fatal("invalid project accepted")
			}
		})
	}
}

func TestGameProjectRejectsBrokenWorldAndSystemReferences(t *testing.T) {
	for name, mutate := range map[string]func(*GameProject){
		"undefined map tile":         func(p *GameProject) { p.Scenes[0].Layers[0].Rows[0] = "GGGX" },
		"bad map width":              func(p *GameProject) { p.Scenes[0].Layers[0].Rows[0] = "GGG" },
		"missing NPC dialogue":       func(p *GameProject) { p.Entities[1].DialogueID = "" },
		"unknown dialogue edge":      func(p *GameProject) { p.Dialogues[0].Nodes[0].Options[0].Next = "missing-node" },
		"unknown quest reward":       func(p *GameProject) { p.Quests[0].Rewards[0].ItemID = "missing-item" },
		"unknown equipment skill":    func(p *GameProject) { p.Equipment[0].SkillID = "missing-skill" },
		"invalid scenario assertion": func(p *GameProject) { p.Acceptance[0].Assertions[0].Path = "window.location" },
	} {
		t.Run(name, func(t *testing.T) {
			p := validGameProjectFixture()
			mutate(&p)
			if err := ValidateGameProject(p); err == nil {
				t.Fatal("broken cross-reference accepted")
			}
		})
	}
}

func TestGameProjectRejectsQuestPrerequisiteCycles(t *testing.T) {
	p := validGameProjectFixture()
	p.Quests = append(p.Quests, GameQuest{ID: "second-trial", NPCID: "elder-npc", Prerequisites: []string{"first-trial"}, Objectives: []GameObjective{{Kind: "defeat", TargetID: "spirit-wolf", Count: 1}}})
	p.Quests[0].Prerequisites = []string{"second-trial"}
	if err := ValidateGameProject(p); err == nil {
		t.Fatal("quest prerequisite cycle accepted")
	}
}

func TestGameProjectRequiresExplicitAcceptanceScenario(t *testing.T) {
	p := validGameProjectFixture()
	p.Acceptance = nil
	if err := ValidateGameProject(p); err == nil {
		t.Fatal("project without executable acceptance scenarios accepted")
	}
}

func TestGameProjectEntityAppearance(t *testing.T) {
	p := validGameProjectFixture()
	entity := &p.Entities[1]
	entity.DisplayAnchor = &GamePoint{X: .25, Y: .5}
	enabled := false
	entity.Shadow = &GameShadow{Enabled: &enabled, Offset: &GamePoint{X: 40, Y: 16}, Scale: &GamePoint{X: .75, Y: .2}, Opacity: floatPointer(.5), Blur: floatPointer(4)}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeGameProject(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := decoded.Entities[1]
	if *got.DisplayAnchor != *entity.DisplayAnchor || *got.Shadow.Enabled || *got.Shadow.Offset != *entity.Shadow.Offset {
		t.Fatalf("appearance failed to round-trip: %+v", got)
	}
	entity.DisplayAnchor.X = 2
	if err := ValidateGameProject(p); err == nil || !strings.Contains(err.Error(), "display anchor") {
		t.Fatalf("invalid anchor: %v", err)
	}
	entity.DisplayAnchor.X = .25
	entity.Shadow.Scale.X = 0
	if err := ValidateGameProject(p); err == nil || !strings.Contains(err.Error(), "shadow override") {
		t.Fatalf("invalid shadow: %v", err)
	}
}
