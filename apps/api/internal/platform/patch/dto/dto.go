package dto

type PatchCreateRequest struct {
	GalgameID int `json:"galgame_id" minimum:"1"`
}

type PatchUpdateRequest struct {
	VndbID string `json:"vndb_id" minLength:"1" maxLength:"20"`
}

type PatchResourceCreateRequest struct {
	GalgameID    int      `json:"galgame_id" minimum:"1"`
	Storage      string   `json:"storage" enum:"s3,user"`
	Name         string   `json:"name" required:"false" maxLength:"300"`
	ModelName    string   `json:"model_name" required:"false" maxLength:"1007"`
	ArtifactUUID string   `json:"artifact_uuid" required:"false" maxLength:"64"`
	S3Key        string   `json:"s3_key" required:"false" maxLength:"2048"`
	Content      string   `json:"content" required:"false" maxLength:"1007"`
	Size         string   `json:"size" minLength:"1"`
	Code         string   `json:"code" required:"false" maxLength:"1007"`
	Password     string   `json:"password" required:"false" maxLength:"1007"`
	Note         string   `json:"note" required:"false" maxLength:"10007"`
	Type         []string `json:"type" minItems:"1" maxItems:"10"`
	Language     []string `json:"language" minItems:"1" maxItems:"10"`
	Platform     []string `json:"platform" minItems:"1" maxItems:"10"`
}

type PatchResourceUpdateRequest struct {
	PatchResourceCreateRequest
	Reason string `json:"reason" required:"false" maxLength:"500"`
}

type ResourceFileHistoryRequest struct {
	Page  int `query:"page" required:"true" minimum:"1" maximum:"1000000"`
	Limit int `query:"limit" required:"true" minimum:"1" maximum:"30"`
}
