package model

import "time"

type SiteSetting struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	UpdatedBy *int      `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
}
