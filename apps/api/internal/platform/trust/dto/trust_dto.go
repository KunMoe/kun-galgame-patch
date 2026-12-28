package dto

type SubmitReportRequest struct {
	SubjectKind string `json:"subject_kind" enum:"patch_resource,user"`
	SubjectID   string `json:"subject_id" minLength:"1" maxLength:"64"`
	ReasonKey   string `json:"reason_key" minLength:"1" maxLength:"64"`
	Note        string `json:"note" required:"false" maxLength:"1000"`
	Snapshot    string `json:"snapshot" required:"false" maxLength:"2000"`
	SubjectURL  string `json:"subject_url" required:"false" maxLength:"512" pattern:"^(https?://.+)?$"`
}

type SubmitReportResponse struct {
	ReportID int64 `json:"report_id"`
}

type ListReviewItemsRequest struct {
	Status int `query:"status" default:"-1"`
	Source int `query:"source" default:"-1"`
	Page   int `query:"page" default:"1" minimum:"1" maximum:"1000000"`
	Limit  int `query:"limit" default:"30" minimum:"1" maximum:"200"`
}

type TrustCallback struct {
	DispositionID int64  `json:"disposition_id" required:"false"`
	SubjectKind   string `json:"subject_kind" required:"false"`
	SubjectID     string `json:"subject_id" required:"false"`
	Action        int16  `json:"action" required:"false"`
	ReasonCode    string `json:"reason_code" required:"false"`
}
