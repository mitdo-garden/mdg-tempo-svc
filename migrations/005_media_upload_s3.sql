-- Media upload support via S3 object keys (bucket remains config-only).
ALTER TABLE media
  ADD COLUMN IF NOT EXISTS source VARCHAR(16) NOT NULL DEFAULT 'link',
  ADD COLUMN IF NOT EXISTS object_key VARCHAR(1024) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS file_name VARCHAR(255) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS mime_type VARCHAR(128) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS size_bytes BIGINT NOT NULL DEFAULT 0;

ALTER TABLE media
  ADD INDEX IF NOT EXISTS idx_media_object_key (object_key(255));
