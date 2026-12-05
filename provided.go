package conn

import (
	"embed"
	"io/fs"
)

//go:embed agents/*.md
var providedAgents embed.FS

//go:embed skills
var providedSkills embed.FS

// Agents is the provided agent files, rooted at agents/.
func Agents() fs.FS {
	sub, err := fs.Sub(providedAgents, "agents")
	if err != nil {
		panic(err)
	}

	return sub
}

// Skills is the provided skill folders, rooted at skills/.
func Skills() fs.FS {
	sub, err := fs.Sub(providedSkills, "skills")
	if err != nil {
		panic(err)
	}

	return sub
}
