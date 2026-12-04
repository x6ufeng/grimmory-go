package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// KoboSyncSnapshot is the set of book IDs last acknowledged by a device.
type KoboSyncSnapshot struct {
	UserID           int64            `json:"-"`
	LastSuccessfulID string           `json:"lastSuccessfulSyncPointId"`
	OngoingID        string           `json:"ongoingSyncPointId"`
	Books            map[int64]string `json:"books"` // bookId -> revision (updated_at)
	UpdatedAt        string           `json:"updatedAt"`
}

func (s *Store) GetKoboSnapshot(ctx context.Context, userID int64) (*KoboSyncSnapshot, error) {
	var raw sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT snapshot_json FROM kobo_sync_point WHERE user_id=?`, userID).Scan(&raw)
	if err == sql.ErrNoRows || raw.String == "" {
		return &KoboSyncSnapshot{UserID: userID, Books: map[int64]string{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var snap KoboSyncSnapshot
	if err := json.Unmarshal([]byte(raw.String), &snap); err != nil {
		return &KoboSyncSnapshot{UserID: userID, Books: map[int64]string{}}, nil
	}
	snap.UserID = userID
	if snap.Books == nil {
		snap.Books = map[int64]string{}
	}
	return &snap, nil
}

func (s *Store) SaveKoboSnapshot(ctx context.Context, snap KoboSyncSnapshot) error {
	snap.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	raw, _ := json.Marshal(snap)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kobo_sync_point (user_id, last_successful_id, ongoing_id, snapshot_json, updated_at)
		VALUES (?, ?, ?, ?, datetime('now'))
		ON CONFLICT(user_id) DO UPDATE SET last_successful_id=excluded.last_successful_id,
			ongoing_id=excluded.ongoing_id, snapshot_json=excluded.snapshot_json, updated_at=datetime('now')`,
		snap.UserID, snap.LastSuccessfulID, snap.OngoingID, string(raw))
	return err
}

// BookRevision returns a stable revision string used to detect changes.
func (s *Store) BookRevisions(ctx context.Context, userID int64) (map[int64]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT b.id, COALESCE(b.metadata_updated_at, b.added_on, '')
		FROM book b WHERE b.deleted=0`)
	_ = userID
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var rev sql.NullString
		if err := rows.Scan(&id, &rev); err != nil {
			return nil, err
		}
		out[id] = rev.String
	}
	return out, rows.Err()
}
