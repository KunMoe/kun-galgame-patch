package dto

type GetMessageRequest struct {
	Type  string `query:"type"`
	Page  int    `query:"page" required:"true" minimum:"1" maximum:"1000000"`
	Limit int    `query:"limit" required:"true" minimum:"1" maximum:"50"`
}

type ReadMessageRequest struct {
	Type string `json:"type" minLength:"1" maxLength:"20"`
}
