package model

// NodeArchive stores a restorable snapshot of a deleted node and every
// row that referenced it (tunnel hops, forward ports, federation bindings,
// kernels). Deletes archive by default; a purge removes the archive and the
// remaining traffic history.
type NodeArchive struct {
	ID     int64  `gorm:"primaryKey;autoIncrement"`
	NodeID int64  `gorm:"column:node_id;not null"`
	Name   string `gorm:"type:varchar(100);not null"`
	// Snapshot is the JSON snapshot (see NodeArchiveSnapshot). Stored as
	// text so it works on both PostgreSQL and sqlite.
	Snapshot  string `gorm:"type:text;not null"`
	DeletedAt int64  `gorm:"column:deleted_at;not null"`
	// Reason is "delete" or "migrate".
	Reason string `gorm:"type:varchar(20);not null;default:''"`
	// Kind distinguishes server archives ("node") from inbound archives
	// ("inbound").
	Kind string `gorm:"type:varchar(10);not null;default:'node'"`
}

func (NodeArchive) TableName() string { return "node_archive" }
