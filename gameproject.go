package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"path"
	"regexp"
	"strings"
)

const (
	gameProjectSchema   = "agentfactory.game-project/v1"
	maxGameProjectBytes = 8 << 20
)

var gameProjectID = regexp.MustCompile(`^[a-z][a-z0-9-]{1,63}$`)

type GamePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type GameCollision struct {
	Mode           string      `json:"mode"`
	AlphaThreshold int         `json:"alpha_threshold,omitempty"`
	Anchor         *GamePoint  `json:"anchor"`
	Offset         *GamePoint  `json:"offset"`
	Radius         float64     `json:"radius,omitempty"`
	Width          float64     `json:"width,omitempty"`
	Height         float64     `json:"height,omitempty"`
	Polygon        []GamePoint `json:"polygon,omitempty"`
}
type GameAsset struct {
	ID        string        `json:"id"`
	Path      string        `json:"path"`
	Kind      string        `json:"kind"`
	Width     int           `json:"width"`
	Height    int           `json:"height"`
	SHA256    string        `json:"sha256"`
	Collision GameCollision `json:"collision"`
}
type GameTile struct {
	Walkable bool   `json:"walkable"`
	AssetID  string `json:"asset_id,omitempty"`
}
type GameLayer struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Visible   bool     `json:"visible"`
	Collision bool     `json:"collision"`
	Rows      []string `json:"rows"`
}
type GameScene struct {
	ID       string              `json:"id"`
	Width    int                 `json:"width"`
	Height   int                 `json:"height"`
	TileSize int                 `json:"tile_size"`
	Tiles    map[string]GameTile `json:"tiles"`
	Layers   []GameLayer         `json:"layers"`
}
type GameDialogueOption struct {
	Text   string `json:"text"`
	Next   string `json:"next,omitempty"`
	Action string `json:"action,omitempty"`
}
type GameDialogueNode struct {
	ID      string               `json:"id"`
	Text    string               `json:"text"`
	Options []GameDialogueOption `json:"options"`
}
type GameDialogue struct {
	ID    string             `json:"id"`
	Start string             `json:"start"`
	Nodes []GameDialogueNode `json:"nodes"`
}
type GameObjective struct {
	Kind     string `json:"kind"`
	TargetID string `json:"target_id"`
	Count    int    `json:"count"`
}
type GameItemStack struct {
	ItemID string `json:"item_id"`
	Count  int    `json:"count"`
}
type GameQuest struct {
	ID            string          `json:"id"`
	NPCID         string          `json:"npc_id"`
	Prerequisites []string        `json:"prerequisites"`
	Objectives    []GameObjective `json:"objectives"`
	Rewards       []GameItemStack `json:"rewards"`
}
type GameItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	StackLimit int    `json:"stack_limit"`
}
type GameEquipment struct {
	ID      string             `json:"id"`
	ItemID  string             `json:"item_id"`
	Slot    string             `json:"slot"`
	Stats   map[string]float64 `json:"stats"`
	SkillID string             `json:"skill_id,omitempty"`
}
type GameSkill struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	QiCost   float64 `json:"qi_cost"`
	ManaCost float64 `json:"mana_cost"`
	Cooldown float64 `json:"cooldown"`
	Range    float64 `json:"range"`
}

// GameShadow describes a per-entity visual override in asset display units.
type GameShadow struct {
	Enabled *bool      `json:"enabled"`
	Offset  *GamePoint `json:"offset"`
	Scale   *GamePoint `json:"scale"`
	Opacity *float64   `json:"opacity"`
	Blur    *float64   `json:"blur"`
}

type GameEntity struct {
	DisplayAnchor *GamePoint  `json:"display_anchor,omitempty"`
	Shadow        *GameShadow `json:"shadow,omitempty"`
	ID            string      `json:"id"`
	SceneID       string      `json:"scene_id"`
	Kind          string      `json:"kind"`
	AssetID       string      `json:"asset_id"`
	X             float64     `json:"x"`
	Y             float64     `json:"y"`
	DialogueID    string      `json:"dialogue_id,omitempty"`
	QuestID       string      `json:"quest_id,omitempty"`
}
type GameAssertion struct {
	Path    string   `json:"path"`
	Equals  any      `json:"equals,omitempty"`
	Minimum *float64 `json:"minimum,omitempty"`
}
type GameScenarioStep struct {
	Action   string `json:"action"`
	TargetID string `json:"target_id,omitempty"`
	Value    string `json:"value,omitempty"`
}
type GameScenario struct {
	ID         string             `json:"id"`
	Steps      []GameScenarioStep `json:"steps"`
	Assertions []GameAssertion    `json:"assertions"`
}
type GameViewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}
type GameProject struct {
	SchemaVersion string          `json:"schema_version"`
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	Platform      string          `json:"platform"`
	Perspective   string          `json:"perspective"`
	Viewport      GameViewport    `json:"viewport"`
	Assets        []GameAsset     `json:"assets"`
	Scenes        []GameScene     `json:"scenes"`
	Entities      []GameEntity    `json:"entities"`
	Dialogues     []GameDialogue  `json:"dialogues"`
	Quests        []GameQuest     `json:"quests"`
	Items         []GameItem      `json:"items"`
	Equipment     []GameEquipment `json:"equipment"`
	Skills        []GameSkill     `json:"skills"`
	Acceptance    []GameScenario  `json:"acceptance"`
}

func DecodeGameProject(data []byte) (GameProject, error) {
	var project GameProject
	if len(data) == 0 || len(data) > maxGameProjectBytes {
		return project, errors.New("game project is empty or exceeds 8 MiB")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&project); err != nil {
		return project, fmt.Errorf("decode game project: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return project, errors.New("game project has trailing JSON data")
	}
	if err := ValidateGameProject(project); err != nil {
		return project, err
	}
	return project, nil
}

func validGameID(s string) bool { return gameProjectID.MatchString(s) }
func finite(v float64) bool     { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func addID(ids map[string]bool, id, kind string) error {
	if !validGameID(id) || ids[id] {
		return fmt.Errorf("invalid or duplicate %s id %q", kind, id)
	}
	ids[id] = true
	return nil
}

func safeAssetPath(p string) bool {
	if strings.ContainsAny(p, ":?#") {
		return false
	}
	if p == "" || strings.Contains(p, "\\") || strings.HasPrefix(p, "/") {
		return false
	}
	clean := path.Clean(p)
	return clean == p && fs.ValidPath(p) && clean != "." && clean != ".." && !strings.HasPrefix(clean, "../")
}

func validateCollision(c GameCollision) error {
	if c.Anchor == nil || c.Offset == nil || !finite(c.Anchor.X) || !finite(c.Anchor.Y) || c.Anchor.X < 0 || c.Anchor.X > 1 || c.Anchor.Y < 0 || c.Anchor.Y > 1 || !finite(c.Offset.X) || !finite(c.Offset.Y) {
		return errors.New("collision anchor must be normalized and offsets finite")
	}
	switch c.Mode {
	case "none":
		if len(c.Polygon) > 0 || c.Radius != 0 || c.Width != 0 || c.Height != 0 {
			return errors.New("no-collision profile cannot carry geometry")
		}
	case "alpha_mask":
		if c.AlphaThreshold < 1 || c.AlphaThreshold > 255 {
			return errors.New("alpha-mask threshold must be 1..255")
		}
	case "circle":
		if !finite(c.Radius) || c.Radius <= 0 {
			return errors.New("circle collision requires a positive radius")
		}
	case "rect":
		if !finite(c.Width) || !finite(c.Height) || c.Width <= 0 || c.Height <= 0 {
			return errors.New("rect collision requires positive width and height")
		}
	case "polygon":
		if len(c.Polygon) < 3 {
			return errors.New("polygon collision requires at least three points")
		}
		for _, p := range c.Polygon {
			if !finite(p.X) || !finite(p.Y) || p.X < 0 || p.X > 1 || p.Y < 0 || p.Y > 1 {
				return errors.New("polygon points must be normalized")
			}
		}
	default:
		return fmt.Errorf("unsupported collision mode %q", c.Mode)
	}
	return nil
}

func ValidateGameProject(p GameProject) error {
	if p.SchemaVersion != gameProjectSchema || !validGameID(p.ID) || strings.TrimSpace(p.Title) == "" || p.Platform != "browser" || p.Perspective != "top_down_2d" {
		return errors.New("unsupported or incomplete game project header")
	}
	if p.Viewport.Width < 320 || p.Viewport.Height < 240 || p.Viewport.Width > 8192 || p.Viewport.Height > 8192 {
		return errors.New("viewport dimensions must be 320..8192 by 240..8192")
	}
	assets := map[string]bool{}
	for _, a := range p.Assets {
		if err := addID(assets, a.ID, "asset"); err != nil {
			return err
		}
		if !safeAssetPath(a.Path) || a.Width <= 0 || a.Height <= 0 || len(a.SHA256) != 64 {
			return fmt.Errorf("asset %s requires a safe path, dimensions and SHA-256", a.ID)
		}
		switch a.Kind {
		case "tile", "character", "object", "item", "effect", "ui", "audio":
		default:
			return fmt.Errorf("asset %s has unsupported kind", a.ID)
		}
		if raw, err := hex.DecodeString(a.SHA256); err != nil || len(raw) != 32 {
			return fmt.Errorf("asset %s has invalid SHA-256", a.ID)
		}
		if err := validateCollision(a.Collision); err != nil {
			return fmt.Errorf("asset %s: %w", a.ID, err)
		}
	}
	scenes := map[string]GameScene{}
	for _, s := range p.Scenes {
		if _, ok := scenes[s.ID]; ok || !validGameID(s.ID) {
			return fmt.Errorf("invalid or duplicate scene id %q", s.ID)
		}
		if s.Width <= 0 || s.Height <= 0 || s.TileSize <= 0 || s.Width%s.TileSize != 0 || s.Height%s.TileSize != 0 || len(s.Tiles) == 0 || len(s.Layers) == 0 {
			return fmt.Errorf("scene %s has invalid dimensions, tiles or layers", s.ID)
		}
		for symbol, tile := range s.Tiles {
			if len([]rune(symbol)) != 1 {
				return fmt.Errorf("scene %s tile keys must be one character", s.ID)
			}
			if tile.AssetID != "" && !assets[tile.AssetID] {
				return fmt.Errorf("scene %s references unknown tile asset %s", s.ID, tile.AssetID)
			}
		}
		layerIDs := map[string]bool{}
		hasTilemap := false
		for _, l := range s.Layers {
			if err := addID(layerIDs, l.ID, "layer"); err != nil {
				return fmt.Errorf("scene %s: %w", s.ID, err)
			}
			if l.Kind != "tilemap" && l.Kind != "objects" && l.Kind != "foreground" && l.Kind != "background" {
				return fmt.Errorf("scene %s layer %s has invalid kind", s.ID, l.ID)
			}
			if l.Kind == "tilemap" {
				hasTilemap = true
				if len(l.Rows) != s.Height/s.TileSize {
					return fmt.Errorf("scene %s layer %s row count mismatch", s.ID, l.ID)
				}
				for _, row := range l.Rows {
					cells := []rune(row)
					if len(cells) != s.Width/s.TileSize {
						return fmt.Errorf("scene %s layer %s column count mismatch", s.ID, l.ID)
					}
					for _, cell := range cells {
						if _, ok := s.Tiles[string(cell)]; !ok {
							return fmt.Errorf("scene %s layer %s uses undefined tile %q", s.ID, l.ID, string(cell))
						}
					}
				}
			}
		}
		if !hasTilemap {
			return fmt.Errorf("scene %s requires a tilemap layer", s.ID)
		}
		scenes[s.ID] = s
	}
	dialogues := map[string]GameDialogue{}
	for _, d := range p.Dialogues {
		if _, ok := dialogues[d.ID]; ok || !validGameID(d.ID) || len(d.Nodes) == 0 {
			return fmt.Errorf("invalid dialogue %s", d.ID)
		}
		nodes := map[string]bool{}
		for _, n := range d.Nodes {
			if err := addID(nodes, n.ID, "dialogue node"); err != nil {
				return err
			}
			if strings.TrimSpace(n.Text) == "" {
				return fmt.Errorf("dialogue node %s has empty text", n.ID)
			}
		}
		if !nodes[d.Start] {
			return fmt.Errorf("dialogue %s has unknown start node", d.ID)
		}
		for _, n := range d.Nodes {
			for _, o := range n.Options {
				if strings.TrimSpace(o.Text) == "" || (o.Next != "" && !nodes[o.Next]) {
					return fmt.Errorf("dialogue %s node %s has invalid option", d.ID, n.ID)
				}
			}
		}
		dialogues[d.ID] = d
	}
	items := map[string]GameItem{}
	for _, it := range p.Items {
		if err := addID(boolMap(items), it.ID, "item"); err != nil {
			return err
		}
		if strings.TrimSpace(it.Name) == "" || it.StackLimit < 1 || it.StackLimit > 9999 {
			return fmt.Errorf("item %s has invalid name or stack limit", it.ID)
		}
		switch it.Kind {
		case "material", "consumable", "equipment", "quest":
		default:
			return fmt.Errorf("item %s has invalid kind", it.ID)
		}
		items[it.ID] = it
	}
	entities := map[string]GameEntity{}
	for _, e := range p.Entities {
		if a := e.DisplayAnchor; a != nil && (!finite(a.X) || !finite(a.Y) || a.X < 0 || a.X > 1 || a.Y < 0 || a.Y > 1) {
			return fmt.Errorf("entity %s: display anchor must be normalized", e.ID)
		}
		if s := e.Shadow; s != nil && !validGameShadow(s) {
			return fmt.Errorf("entity %s: invalid shadow override", e.ID)
		}
		if err := addID(boolMap(entities), e.ID, "entity"); err != nil {
			return err
		}
		scene, sceneOK := scenes[e.SceneID]
		if !sceneOK || !assets[e.AssetID] || !finite(e.X) || !finite(e.Y) || e.X < 0 || e.Y < 0 || e.X >= float64(scene.Width) || e.Y >= float64(scene.Height) {
			return fmt.Errorf("entity %s has invalid scene, asset or out-of-bounds position", e.ID)
		}
		switch e.Kind {
		case "player", "npc", "enemy", "prop", "pickup":
		default:
			return fmt.Errorf("entity %s has invalid kind", e.ID)
		}
		if e.DialogueID != "" && !dialogueExists(dialogues, e.DialogueID) {
			return fmt.Errorf("entity %s references unknown dialogue", e.ID)
		}
		if e.Kind == "npc" && e.DialogueID == "" {
			return fmt.Errorf("NPC %s requires a dialogue graph", e.ID)
		}
		entities[e.ID] = e
	}
	quests := map[string]bool{}
	for _, q := range p.Quests {
		if err := addID(quests, q.ID, "quest"); err != nil {
			return err
		}
		npc, ok := entities[q.NPCID]
		if !ok || npc.Kind != "npc" || len(q.Objectives) == 0 {
			return fmt.Errorf("quest %s requires an NPC and objectives", q.ID)
		}
		for _, o := range q.Objectives {
			if o.Count < 1 {
				return fmt.Errorf("quest %s has invalid objective count", q.ID)
			}
			switch o.Kind {
			case "defeat", "collect", "interact", "talk":
			default:
				return fmt.Errorf("quest %s has invalid objective kind", q.ID)
			}
			if o.Kind == "collect" {
				if _, ok := items[o.TargetID]; !ok {
					return fmt.Errorf("quest %s references unknown item %s", q.ID, o.TargetID)
				}
			} else if _, ok := entities[o.TargetID]; !ok {
				return fmt.Errorf("quest %s references unknown entity %s", q.ID, o.TargetID)
			}
		}
		for _, r := range q.Rewards {
			if _, ok := items[r.ItemID]; !ok || r.Count < 1 {
				return fmt.Errorf("quest %s has invalid reward", q.ID)
			}
		}
	}
	for _, q := range p.Quests {
		for _, pre := range q.Prerequisites {
			if !quests[pre] {
				return fmt.Errorf("quest %s references unknown prerequisite %s", q.ID, pre)
			}
		}
	}
	if err := validateQuestDAG(p.Quests); err != nil {
		return err
	}
	skills := map[string]bool{}
	for _, s := range p.Skills {
		if err := addID(skills, s.ID, "skill"); err != nil {
			return err
		}
		if strings.TrimSpace(s.Name) == "" || !finite(s.QiCost) || !finite(s.ManaCost) || !finite(s.Cooldown) || !finite(s.Range) || s.QiCost < 0 || s.ManaCost < 0 || s.Cooldown < 0 || s.Range < 0 {
			return fmt.Errorf("skill %s has invalid values", s.ID)
		}
	}
	equipment := map[string]bool{}
	for _, e := range p.Equipment {
		if err := addID(equipment, e.ID, "equipment"); err != nil {
			return err
		}
		it, ok := items[e.ItemID]
		if !ok || it.Kind != "equipment" || e.Slot == "" {
			return fmt.Errorf("equipment %s must reference an equipment item and slot", e.ID)
		}
		if e.SkillID != "" && !skills[e.SkillID] {
			return fmt.Errorf("equipment %s references unknown skill", e.ID)
		}
		for k, v := range e.Stats {
			if strings.TrimSpace(k) == "" || !finite(v) {
				return fmt.Errorf("equipment %s has invalid stat modifier", e.ID)
			}
		}
	}
	for _, e := range p.Entities {
		if e.QuestID != "" && !quests[e.QuestID] {
			return fmt.Errorf("entity %s references unknown quest", e.ID)
		}
	}
	scenarioIDs := map[string]bool{}
	for _, s := range p.Acceptance {
		if err := addID(scenarioIDs, s.ID, "acceptance scenario"); err != nil {
			return err
		}
		if len(s.Steps) == 0 || len(s.Assertions) == 0 {
			return fmt.Errorf("acceptance scenario %s needs steps and assertions", s.ID)
		}
		for _, step := range s.Steps {
			switch step.Action {
			case "move", "interact", "attack", "cast", "collect", "equip", "buy", "save", "load", "wait":
			default:
				return fmt.Errorf("scenario %s has unsupported action %s", s.ID, step.Action)
			}
		}
		for _, a := range s.Assertions {
			if !strings.HasPrefix(a.Path, "state.") {
				return fmt.Errorf("scenario %s assertion path must start with state.", s.ID)
			}
		}
	}
	if len(p.Scenes) == 0 || len(p.Entities) == 0 || len(p.Acceptance) == 0 {
		return errors.New("game project needs scenes, entities and executable acceptance scenarios")
	}
	return nil
}

func boolMap[T any](m map[string]T) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}
func dialogueExists(m map[string]GameDialogue, id string) bool { _, ok := m[id]; return ok }
func validateQuestDAG(quests []GameQuest) error {
	byID := map[string]GameQuest{}
	for _, q := range quests {
		byID[q.ID] = q
	}
	state := map[string]uint8{}
	var visit func(string) error
	visit = func(id string) error {
		if state[id] == 1 {
			return fmt.Errorf("quest prerequisite cycle at %s", id)
		}
		if state[id] == 2 {
			return nil
		}
		state[id] = 1
		for _, p := range byID[id].Prerequisites {
			if err := visit(p); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	for id := range byID {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

func validGameShadow(s *GameShadow) bool {
	return s.Enabled != nil && s.Offset != nil && s.Scale != nil && s.Opacity != nil && s.Blur != nil &&
		finite(s.Offset.X) && finite(s.Offset.Y) && math.Abs(s.Offset.X) <= 4096 && math.Abs(s.Offset.Y) <= 4096 &&
		finite(s.Scale.X) && finite(s.Scale.Y) && s.Scale.X > 0 && s.Scale.X <= 4 && s.Scale.Y > 0 && s.Scale.Y <= 4 &&
		finite(*s.Opacity) && *s.Opacity >= 0 && *s.Opacity <= 1 && finite(*s.Blur) && *s.Blur >= 0 && *s.Blur <= 64
}
