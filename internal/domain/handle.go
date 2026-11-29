package domain

type Handle struct {
	PID      int32  `json:"pid"`
	Process  string `json:"process"`
	Type     string `json:"type"`
	Name     string `json:"name,omitempty"`
	HandleID string `json:"handle_id,omitempty"`
}
