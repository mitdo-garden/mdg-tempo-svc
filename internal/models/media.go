package models

import "time"

const (
	MediaImage = "image"
	MediaAudio = "audio"
	MediaVideo = "video"
	MediaFile  = "file"

	MediaSourceLink   = "link"
	MediaSourceUpload = "upload"
)

// Media is an attachment on a tempo.
type Media struct {
	ID        string    `gorm:"primaryKey;size:36" json:"id"`
	TempoID   string    `gorm:"size:36;not null;index:idx_media_tempo" json:"tempoId"`
	Kind      string    `gorm:"size:16;not null" json:"kind"`
	Source    string    `gorm:"size:16;not null;default:'link'" json:"source"`
	URL       string    `gorm:"size:2048;not null;default:''" json:"url"`
	ObjectKey string    `gorm:"size:1024;not null;default:'';index:idx_media_object_key" json:"objectKey"`
	FileName  string    `gorm:"size:255;not null;default:''" json:"fileName"`
	MimeType  string    `gorm:"size:128;not null;default:''" json:"mimeType"`
	SizeBytes int64     `gorm:"not null;default:0" json:"sizeBytes"`
	Title     string    `gorm:"size:255;not null;default:''" json:"title"`
	SortOrder int       `gorm:"not null;default:0" json:"sortOrder"`
	CreatedAt time.Time `json:"createdAt"`
}

func (Media) TableName() string { return "media" }

func (m Media) ToDTO() MediaDTO {
	return MediaDTO{
		ID:        m.ID,
		Kind:      m.Kind,
		URL:       m.URL,
		Title:     m.Title,
		Source:    m.Source,
		FileName:  m.FileName,
		MimeType:  m.MimeType,
		SizeBytes: m.SizeBytes,
	}
}

func ValidMediaKind(kind string) bool {
	switch kind {
	case MediaImage, MediaAudio, MediaVideo, MediaFile:
		return true
	default:
		return false
	}
}

func (m Media) IsUpload() bool {
	return m.Source == MediaSourceUpload && m.ObjectKey != ""
}
