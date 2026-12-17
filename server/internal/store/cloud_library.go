package store

// LibraryMatch is a public playback reference, never a provider file identifier.
type LibraryMatch struct {
	FileID int64
	Name   string
	Size   int64
}

// Only verified collector output may map a hash to a public file. Ignore ambiguous
// copies and private paths. The library endpoint checks visibility again on play.
func (s *Store) PlayableMagnets(hashes []string) (map[string]LibraryMatch, error) {
	rows, err := s.db.Query(`SELECT c.info_hash, f.file_id, f.source_path, f.file_name, f.size_bytes,
      count(*) OVER (PARTITION BY c.info_hash)
    FROM cloud_tasks c
      CROSS JOIN LATERAL jsonb_array_elements(c.files) AS item
      JOIN work_files f ON f.file_name=item->>'name' AND f.size_bytes=(item->>'size')::bigint
      JOIN works w ON w.id=f.work_id
    WHERE c.owner_id=0 AND c.state='ready' AND c.info_hash=ANY($1::text[])
      AND f.present AND w.visible AND f.size_bytes>0`, hashes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matches := make(map[string]LibraryMatch)
	for rows.Next() {
		var hash, path string
		var m LibraryMatch
		var n int
		if err := rows.Scan(&hash, &m.FileID, &path, &m.Name, &m.Size, &n); err != nil {
			return nil, err
		}
		if n == 1 && !IsCloudPrivatePath(path) {
			matches[hash] = m
		}
	}
	return matches, rows.Err()
}
