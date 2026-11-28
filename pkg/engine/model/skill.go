package model

type SkillTag string

type Skill interface {
	Tag() SkillTag
}

// SkillProvider exposes immutable skill definitions, returning a copy of the list.
type SkillProvider interface {
	Skills() []Skill
}

type ActiveSkill interface {
	Skill
	Active(board *Board)
}
