package repo

import (
	"gorm.io/gorm"
)

// RealityTunnelHop is a Reality-shelled tunnel hop on a node plus its next
// hop target (for the outbound render).
type RealityTunnelHop struct {
	TunnelID   int64
	ChainType  string
	Port       int
	Inx        int
	ServerName string
	PrivateKey string
	ShortID    string
	NextHost   string
	NextPort   int
}

// ListRealityTunnelHops returns the Reality hops hosted on nodeID joined
// with their next-hop target (same tunnel, inx+1).
func (r *Repository) ListRealityTunnelHops(nodeID int64) ([]RealityTunnelHop, error) {
	if r == nil || r.db == nil {
		return nil, errRepoNil
	}
	rows, err := r.db.Raw(`
SELECT ct.tunnel_id, ct.chain_type, COALESCE(ct.port,0) AS port,
       COALESCE(ct.inx,0) AS inx,
       t.reality_server_name AS server_name,
       t.reality_private_key AS private_key,
       t.reality_short_id AS short_id,
       COALESCE(next_node.tcp_listen_addr, next_node.server_ip, '') AS next_host,
       COALESCE(next_ct.port,0) AS next_port
FROM chain_tunnel ct
JOIN tunnel t ON t.id = ct.tunnel_id AND t.shell = 'reality'
LEFT JOIN chain_tunnel next_ct
  ON next_ct.tunnel_id = ct.tunnel_id
 AND next_ct.inx = ct.inx + 1
LEFT JOIN node next_node ON next_node.id = next_ct.node_id
WHERE ct.node_id = ?
ORDER BY ct.tunnel_id, COALESCE(ct.inx,0)
`, nodeID).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RealityTunnelHop
	for rows.Next() {
		var h RealityTunnelHop
		if err := rows.Scan(&h.TunnelID, &h.ChainType, &h.Port, &h.Inx,
			&h.ServerName, &h.PrivateKey, &h.ShortID,
			&h.NextHost, &h.NextPort); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

var errRepoNil = gorm.ErrRecordNotFound
