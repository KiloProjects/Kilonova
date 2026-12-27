package db_test

import (
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/db"
	"github.com/KiloProjects/kilonova/internal/testdb"
	"github.com/stretchr/testify/require"
)

func TestContestIPs(t *testing.T) {
	ctx := t.Context()
	conn := testdb.Open(t, "kn_db_contest_ips", 0)
	start := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	end := start.Add(3 * time.Hour)
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := conn.Pool().Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	// Bob did not register, Carol was only online before the contest, Dan has no known IP, Erin only has IPv6.
	exec(`INSERT INTO users (id, name, email, password) VALUES (1, 'alice', 'a@x', ''), (2, 'bob', 'b@x', ''), (3, 'carol', 'c@x', ''), (4, 'dan', 'd@x', ''), (5, 'erin', 'e@x', '');
		INSERT INTO sessions (id, user_id, expires_at) SELECT id, uid, NOW() FROM (VALUES ('a1', 1), ('a2', 1), ('b', 2), ('c', 3), ('d', 4), ('e', 5)) s (id, uid)`)
	exec("INSERT INTO contests (id, name, start_time, end_time) VALUES (1, 'c', $1, $2)", start, end)
	exec("INSERT INTO contest_registrations (contest_id, user_id) VALUES (1, 1), (1, 3), (1, 4), (1, 5)")
	client := func(session string, userID int, ip any, agent string, from, to time.Duration) {
		t.Helper()
		exec("INSERT INTO session_clients (session_id, user_id, ip_addr, user_agent, created_at, last_checked_at) VALUES ($1, $2, $3, $4, $5, $6)",
			session, userID, ip, agent, start.Add(from), start.Add(to))
	}
	client("a1", 1, "10.0.0.1", "firefox", -time.Hour, time.Hour) // began before the contest
	client("a1", 1, "10.0.0.2", "firefox", time.Hour, 2*time.Hour)
	client("a2", 1, "10.0.0.1", "chrome", time.Minute, 10*time.Minute) // the same address again
	client("a2", 1, "10.0.0.3", "chrome", 4*time.Hour, 5*time.Hour)    // after the contest
	client("a1", 1, "2001:db8::1", "firefox", 0, 30*time.Minute)
	client("a2", 1, "2001:0DB8:0:0:0:0:0:1", "chrome", 0, 90*time.Minute) // the same address, spelled out
	client("a2", 1, "2001:db8::2", "chrome", -2*time.Hour, -time.Hour)    // before the contest
	client("b", 2, "10.0.0.4", "", 0, time.Hour)
	client("c", 3, "10.0.0.5", "", -2*time.Hour, -time.Hour)
	client("d", 4, nil, "", 0, time.Hour)
	client("e", 5, "2001:db8::1", "", 0, time.Hour) // shared with Alice
	client("e", 5, "fe80::1", "", 0, 2*time.Hour)

	got, err := db.NewPSQL(conn).ContestIPs(ctx, 1, start, end)
	require.NoError(t, err)
	ips := make(map[string][]string)
	for _, u := range got {
		for _, ip := range u.IPs {
			ips[u.User.Name] = append(ips[u.User.Name], ip.String())
		}
	}
	require.Len(t, got, 2)
	require.Equal(t, map[string][]string{
		"alice": {"10.0.0.2", "2001:db8::1", "10.0.0.1"},
		"erin":  {"fe80::1", "2001:db8::1"},
	}, ips)
}
