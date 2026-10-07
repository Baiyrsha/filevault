package main

import (
	filev1 "filevault/gen/file/v1"
)

// fileRow is the projection shared by every metadata query.
const fileRow = `SELECT f.id, f.name, f.owner_id, u.username,
	COALESCE(f.team_id::text, ''), f.current_version, f.content_hash, f.size_bytes,
	f.mime_type, EXTRACT(EPOCH FROM f.created_at)::bigint,
	EXTRACT(EPOCH FROM f.updated_at)::bigint
	FROM files f JOIN users u ON u.id = f.owner_id`

const notDeleted = ` AND NOT f.is_deleted`

type scanner interface {
	Scan(dest ...any) error
}

func scanFile(row scanner) (*filev1.FileMetadata, error) {
	m := &filev1.FileMetadata{}
	err := row.Scan(&m.Id, &m.Name, &m.OwnerId, &m.OwnerName, &m.TeamId,
		&m.CurrentVersion, &m.ContentHash, &m.SizeBytes, &m.MimeType,
		&m.CreatedAtUnix, &m.UpdatedAtUnix)
	if err != nil {
		return nil, err
	}
	return m, nil
}
