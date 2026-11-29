package domain

import "time"

type Result[T any] struct {
	Data        T         `json:"data"`
	CollectedAt time.Time `json:"collected_at"`
	Source      string    `json:"source"`
	Complete    bool      `json:"complete"`
	Warnings    []string  `json:"warnings,omitempty"`
}
