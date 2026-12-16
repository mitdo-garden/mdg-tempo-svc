package db

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gorm.io/gorm"
)

// ApplyMigrations executes SQL files in migrationsDir once, ordered by filename.
// Applied versions are tracked in schema_migrations.
func ApplyMigrations(ctx context.Context, gdb *gorm.DB, migrationsDir string, logger *slog.Logger) error {
	if gdb == nil {
		return fmt.Errorf("nil database")
	}
	if strings.TrimSpace(migrationsDir) == "" {
		return fmt.Errorf("migrations dir is required")
	}
	if logger == nil {
		logger = slog.Default()
	}

	if err := gdb.WithContext(ctx).Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version VARCHAR(128) NOT NULL PRIMARY KEY,
			applied_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
	`).Error; err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := os.ReadDir(migrationsDir)
	if err != nil {
		return fmt.Errorf("read migrations dir: %w", err)
	}

	files := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		if len(name) < 5 || name[3] != '_' {
			continue
		}
		if !isDigits(name[:3]) {
			continue
		}
		files = append(files, name)
	}
	sort.Strings(files)

	if err := bootstrapLegacyVersions(ctx, gdb, files, logger); err != nil {
		return err
	}

	for _, name := range files {
		version := strings.TrimSuffix(name, ".sql")
		var applied int64
		if err := gdb.WithContext(ctx).
			Raw("SELECT COUNT(*) FROM schema_migrations WHERE version = ?", version).
			Scan(&applied).Error; err != nil {
			return fmt.Errorf("check migration %s: %w", version, err)
		}
		if applied > 0 {
			logger.Info("migration already applied", "version", version)
			continue
		}

		path := filepath.Join(migrationsDir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}

		stmts := splitSQLStatements(string(raw))
		for _, stmt := range stmts {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if err := gdb.WithContext(ctx).Exec(stmt).Error; err != nil {
				return fmt.Errorf("apply migration %s: %w", version, err)
			}
		}

		if err := gdb.WithContext(ctx).
			Exec("INSERT INTO schema_migrations(version) VALUES (?)", version).Error; err != nil {
			return fmt.Errorf("record migration %s: %w", version, err)
		}
		logger.Info("migration applied", "version", version)
	}

	return nil
}

func bootstrapLegacyVersions(ctx context.Context, gdb *gorm.DB, files []string, logger *slog.Logger) error {
	var tracked int64
	if err := gdb.WithContext(ctx).
		Raw("SELECT COUNT(*) FROM schema_migrations").
		Scan(&tracked).Error; err != nil {
		return fmt.Errorf("count schema_migrations: %w", err)
	}
	if tracked > 0 {
		return nil
	}

	hasTempos, err := hasTable(ctx, gdb, "tempos")
	if err != nil {
		return err
	}
	if !hasTempos {
		// Fresh database: run all migration files from scratch.
		return nil
	}

	for _, name := range files {
		version := strings.TrimSuffix(name, ".sql")
		applied, err := inferAlreadyApplied(ctx, gdb, version)
		if err != nil {
			return err
		}
		if !applied {
			continue
		}
		if err := gdb.WithContext(ctx).
			Exec("INSERT IGNORE INTO schema_migrations(version) VALUES (?)", version).Error; err != nil {
			return fmt.Errorf("baseline migration %s: %w", version, err)
		}
		logger.Info("migration baseline recorded", "version", version)
	}

	return nil
}

func inferAlreadyApplied(ctx context.Context, gdb *gorm.DB, version string) (bool, error) {
	switch version {
	case "001_init":
		return hasTable(ctx, gdb, "tempos")
	case "002_drop_position":
		hasPosX, err := hasColumn(ctx, gdb, "tempos", "pos_x")
		if err != nil {
			return false, err
		}
		hasPosY, err := hasColumn(ctx, gdb, "tempos", "pos_y")
		if err != nil {
			return false, err
		}
		return !hasPosX && !hasPosY, nil
	case "003_user_telegram":
		return hasTable(ctx, gdb, "user_telegram")
	case "004_telegram_link_code":
		return hasColumn(ctx, gdb, "user_telegram", "link_code")
	case "005_media_upload_s3":
		hasSource, err := hasColumn(ctx, gdb, "media", "source")
		if err != nil {
			return false, err
		}
		hasObjectKey, err := hasColumn(ctx, gdb, "media", "object_key")
		if err != nil {
			return false, err
		}
		hasFileName, err := hasColumn(ctx, gdb, "media", "file_name")
		if err != nil {
			return false, err
		}
		hasMimeType, err := hasColumn(ctx, gdb, "media", "mime_type")
		if err != nil {
			return false, err
		}
		hasSizeBytes, err := hasColumn(ctx, gdb, "media", "size_bytes")
		if err != nil {
			return false, err
		}
		return hasSource && hasObjectKey && hasFileName && hasMimeType && hasSizeBytes, nil
	default:
		return false, nil
	}
}

func hasTable(ctx context.Context, gdb *gorm.DB, table string) (bool, error) {
	var n int64
	err := gdb.WithContext(ctx).
		Raw("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?", table).
		Scan(&n).Error
	if err != nil {
		return false, fmt.Errorf("check table %s: %w", table, err)
	}
	return n > 0, nil
}

func hasColumn(ctx context.Context, gdb *gorm.DB, table, column string) (bool, error) {
	var n int64
	err := gdb.WithContext(ctx).
		Raw("SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?", table, column).
		Scan(&n).Error
	if err != nil {
		return false, fmt.Errorf("check column %s.%s: %w", table, column, err)
	}
	return n > 0, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func splitSQLStatements(src string) []string {
	var (
		out          []string
		buf          strings.Builder
		inSingle     bool
		inDouble     bool
		inBacktick   bool
		lineComment  bool
		blockComment bool
	)

	for i := 0; i < len(src); i++ {
		ch := src[i]
		next := byte(0)
		if i+1 < len(src) {
			next = src[i+1]
		}

		if lineComment {
			if ch == '\n' {
				lineComment = false
				buf.WriteByte(ch)
			}
			continue
		}
		if blockComment {
			if ch == '*' && next == '/' {
				blockComment = false
				i++
			}
			continue
		}

		if !inSingle && !inDouble && !inBacktick {
			if ch == '-' && next == '-' {
				lineComment = true
				i++
				continue
			}
			if ch == '#' {
				lineComment = true
				continue
			}
			if ch == '/' && next == '*' {
				blockComment = true
				i++
				continue
			}
		}

		switch ch {
		case '\'':
			if !inDouble && !inBacktick {
				if inSingle && next == '\'' {
					buf.WriteByte(ch)
					i++
					buf.WriteByte(src[i])
					continue
				}
				inSingle = !inSingle
			}
		case '"':
			if !inSingle && !inBacktick {
				if inDouble && next == '"' {
					buf.WriteByte(ch)
					i++
					buf.WriteByte(src[i])
					continue
				}
				inDouble = !inDouble
			}
		case '`':
			if !inSingle && !inDouble {
				inBacktick = !inBacktick
			}
		case ';':
			if !inSingle && !inDouble && !inBacktick {
				stmt := strings.TrimSpace(buf.String())
				if stmt != "" {
					out = append(out, stmt)
				}
				buf.Reset()
				continue
			}
		}

		buf.WriteByte(ch)
	}

	if tail := strings.TrimSpace(buf.String()); tail != "" {
		out = append(out, tail)
	}
	return out
}
