package model

import "time"

type PatchResourceRepack struct {
	ResourceID         int       `json:"resource_id"`
	ArtifactUUID       string    `json:"artifact_uuid"`
	SourceArtifactUUID string    `json:"source_artifact_uuid"`
	Blake3             string    `json:"blake3"`
	Bytes              int64     `json:"bytes"`
	FileCount          int       `json:"file_count"`
	SourceBlake3       string    `json:"source_blake3"`
	CreatedAt          time.Time `json:"created_at"`
}
