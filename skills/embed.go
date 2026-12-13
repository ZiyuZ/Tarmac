package skills

import "embed"

// TarmacSkill holds the bundled Agent Skill markdown (skills/tarmac/SKILL.md).
//
//go:embed tarmac/SKILL.md
var TarmacSkill string

// References contains the topic guides linked from TarmacSkill.
//
//go:embed tarmac/references/*.md
var References embed.FS
