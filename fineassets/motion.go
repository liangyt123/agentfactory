package fineassets

// MotionStage is an absolute frame interval with a fixed opacity percentage.
// Adjacent intervals never overlap and cover exactly the original placement.
type MotionStage struct {
	Start, End int64
	Opacity    int
}

func MotionStages(p Placement) []MotionStage {
	if !p.Motion || p.End-p.Start < 60 {
		return []MotionStage{{p.Start, p.End, 100}}
	}
	return []MotionStage{
		{p.Start, p.Start + 3, 25}, {p.Start + 3, p.Start + 6, 50},
		{p.Start + 6, p.Start + 9, 75}, {p.Start + 9, p.End - 9, 100},
		{p.End - 9, p.End - 6, 75}, {p.End - 6, p.End - 3, 50}, {p.End - 3, p.End, 25},
	}
}

func motionSamples(p Placement) []MotionStage {
	s := MotionStages(p)
	if len(s) == 1 {
		return s
	}
	return []MotionStage{s[0], s[2], s[3], s[4], s[6]}
}
