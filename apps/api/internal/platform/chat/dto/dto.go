package dto

type CreateRoomRequest struct {
	Name   string `json:"name" minLength:"1" maxLength:"107"`
	Avatar string `json:"avatar" required:"false" maxLength:"1007"`
}

type JoinRoomRequest struct {
	Link string `json:"link" minLength:"1" maxLength:"17"`
}

type StartPrivateChatRequest struct {
	PeerUID int `json:"peer_uid" minimum:"1"`
}

type ListMessagesQuery struct {
	IDs    string `query:"ids" maxLength:"2000"`
	After  int    `query:"after" minimum:"0"`
	Before int    `query:"before" minimum:"0"`
	Limit  int    `query:"limit" minimum:"1" maximum:"100"`
}

type CreateMessageRequest struct {
	Content   string `json:"content" required:"false" maxLength:"2000"`
	FileURL   string `json:"file_url" required:"false" maxLength:"1007"`
	ReplyToID *int   `json:"reply_to_id" required:"false" minimum:"1"`
}

type UpdateMessageRequest struct {
	Content string `json:"content" minLength:"1" maxLength:"2000"`
}

type ReactionRequest struct {
	Emoji string `json:"emoji" minLength:"1" maxLength:"10"`
}

type SeenRequest struct {
	MessageIDs []int `json:"message_ids" minItems:"1" maxItems:"200"`
}
