package db

import (
	"context"
	"net/netip"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user/userpg"
	"github.com/KiloProjects/kilonova/infra/postgres"
)

type userContestIPs struct {
	userpg.User
	IPs []*netip.Addr `db:"ips"`
}

// ContestIPs returns the IPs used by each contestant that has any, each IP once, most recent first.
// Note that it returns the IPs over the ENTIRE given interval, disregarding USACO start times.
// TODO: ContestIPs should be called with a startTime of 1 hour before the contest, to match ContestFilter behaviour
func (s *DB) ContestIPs(ctx context.Context, contestID int, startTime, endTime time.Time) ([]*kilonova.ContestUserIPs, error) {
	vals, err := postgres.CollectPtr[userContestIPs](ctx, s.conn, `
	WITH used AS (
		SELECT user_id, ip_addr, MAX(last_checked_at) AS last_used FROM session_clients
			WHERE ip_addr IS NOT NULL AND tstzrange(created_at, last_checked_at, '[]') && tstzrange($2, $3, '[]')
			GROUP BY user_id, ip_addr
	) SELECT users.*, (SELECT array_agg(ip_addr ORDER BY last_used DESC) FROM used WHERE user_id = users.id) AS ips
		FROM users
		WHERE id IN (SELECT user_id FROM used) AND id IN (SELECT user_id FROM contest_registrations WHERE contest_id = $1)
		ORDER BY id`, contestID, startTime, endTime)
	if err != nil {
		return nil, err
	}
	ips := make([]*kilonova.ContestUserIPs, len(vals))
	for i, val := range vals {
		ips[i] = &kilonova.ContestUserIPs{
			User: val.Brief(),
			IPs:  val.IPs,
		}
	}
	return ips, nil
}
