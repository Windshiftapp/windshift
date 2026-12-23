package models

import "time"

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
