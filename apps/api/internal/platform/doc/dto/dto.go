package dto

type DocCreateRequest struct {
	Category        string `json:"category" minLength:"1" maxLength:"64"`
	Name            string `json:"name" minLength:"1" maxLength:"128"`
	Title           string `json:"title" minLength:"1" maxLength:"255"`
	Description     string `json:"description" required:"false" maxLength:"2000"`
	Content         string `json:"content" minLength:"1"`
	BannerImageHash string `json:"banner_image_hash" required:"false" pattern:"^([0-9a-fA-F]{64})?$"`
	Date            string `json:"date" required:"false" pattern:"^([0-9]{4}-[0-9]{2}-[0-9]{2})?$"`
	Status          *int   `json:"status" required:"false" enum:"0,1"`
	Pin             *bool  `json:"pin" required:"false"`
}

type DocUpdateRequest struct {
	Category        *string `json:"category" required:"false" minLength:"1" maxLength:"64"`
	Name            *string `json:"name" required:"false" minLength:"1" maxLength:"128"`
	Title           *string `json:"title" required:"false" minLength:"1" maxLength:"255"`
	Description     *string `json:"description" required:"false" maxLength:"2000"`
	Content         *string `json:"content" required:"false" minLength:"1"`
	BannerImageHash *string `json:"banner_image_hash" required:"false"`
	Date            *string `json:"date" required:"false" pattern:"^([0-9]{4}-[0-9]{2}-[0-9]{2})?$"`
	Status          *int    `json:"status" required:"false" enum:"0,1"`
	Pin             *bool   `json:"pin" required:"false"`
}
