package models

import (
	"regexp"
	"time"
)

var labelColors = [...]string{
	"#3B82F6", "#10B981", "#F59E0B", "#8B5CF6",
	"#EF4444", "#EC4899", "#06B6D4", "#84CC16",
}

// LabelColor returns the color of a label that has none of its own. It depends
// only on the ID, so a label keeps it when it is renamed.
func LabelColor(id int) string {
	return labelColors[id%len(labelColors)]
}

var hexColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// IsHexColor recognizes six-digit RGB values with a leading hash.
func IsHexColor(color string) bool {
	return hexColorPattern.MatchString(color)
}

// Label represents a global label for categorizing items.
type Label struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// LabelUsage is a global label together with the number of items it is assigned to.
type LabelUsage struct {
	Label
	ItemCount int `json:"item_count"`
}
