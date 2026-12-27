package db

import (
	"context"
	"errors"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/KiloProjects/kilonova/util/slicealg"
	"github.com/jackc/pgx/v5"
)

// Contest Questions/Answers and Announcements

type dbContestQuestion struct {
	ID        int       `db:"id"`
	AuthorID  int       `db:"author_id"`
	ContestID int       `db:"contest_id"`
	Question  string    `db:"question"`
	CreatedAt time.Time `db:"created_at"`

	RespondedAt *time.Time `db:"responded_at"`
	Response    *string    `db:"response"`
}

type dbContestAnnouncement struct {
	ID           int       `db:"id"`
	ContestID    int       `db:"contest_id"`
	Announcement string    `db:"announcement"`
	CreatedAt    time.Time `db:"created_at"`
}

func (s *DB) CreateContestQuestion(ctx context.Context, contestID, authorID int, text string) (int, error) {
	var id int
	err := s.conn.QueryRow(ctx, `INSERT INTO contest_questions (author_id, contest_id, question) VALUES ($1, $2, $3) RETURNING id`, authorID, contestID, text).Scan(&id)
	if err != nil {
		return -1, err
	}
	return id, nil
}

type QuestionFilter struct {
	ID        *int
	ContestID *int
	AuthorID  *int

	Limit  int
	Offset int
}

func (s *DB) ContestQuestions(ctx context.Context, filter QuestionFilter) ([]*kilonova.ContestQuestion, error) {
	fb := newFilterBuilder()
	if v := filter.ID; v != nil {
		fb.AddConstraint("id = %s", v)
	}
	if v := filter.ContestID; v != nil {
		fb.AddConstraint("contest_id = %s", v)
	}
	if v := filter.AuthorID; v != nil {
		fb.AddConstraint("author_id = %s", v)
	}

	rows, _ := s.conn.Query(
		ctx,
		"SELECT * FROM contest_questions WHERE "+fb.Where()+" ORDER BY created_at DESC "+FormatLimitOffset(filter.Limit, filter.Offset),
		fb.Args()...,
	)
	qs, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[dbContestQuestion])
	if errors.Is(err, pgx.ErrNoRows) {
		return []*kilonova.ContestQuestion{}, nil
	}
	if err != nil {
		return nil, err
	}
	return slicealg.Map(qs, s.internalToContestQuestion), nil

}

func (s *DB) ContestQuestion(ctx context.Context, id int) (opt.Option[kilonova.ContestQuestion], error) {
	return toSingular(ctx, QuestionFilter{ID: &id, Limit: 1}, s.ContestQuestions)
}

func (s *DB) AnswerContestQuestion(ctx context.Context, questionID int, response string) error {
	_, err := s.conn.Exec(ctx, "UPDATE contest_questions SET responded_at = NOW(), response = $1 WHERE id = $2", response, questionID)
	return err
}

func (s *DB) CreateContestAnnouncement(ctx context.Context, contestID int, text string) (int, error) {
	var id int
	err := s.conn.QueryRow(ctx, `INSERT INTO contest_announcements (contest_id, announcement) VALUES ($1, $2) RETURNING id`, contestID, text).Scan(&id)
	if err != nil {
		return -1, err
	}
	return id, nil
}

func (s *DB) ContestAnnouncements(ctx context.Context, contestID int) ([]*kilonova.ContestAnnouncement, error) {
	var answers []*dbContestAnnouncement
	err := Select(s.conn, ctx, &answers, `SELECT * FROM contest_announcements WHERE contest_id = $1 ORDER BY created_at DESC`, contestID)
	if errors.Is(err, pgx.ErrNoRows) {
		return []*kilonova.ContestAnnouncement{}, nil
	} else if err != nil {
		return []*kilonova.ContestAnnouncement{}, err
	}
	return slicealg.Map(answers, s.internalToContestAnnouncement), nil
}

func (s *DB) ContestAnnouncement(ctx context.Context, id int) (*kilonova.ContestAnnouncement, error) {
	var answer dbContestAnnouncement
	err := Get(s.conn, ctx, &answer, `SELECT * FROM contest_announcements WHERE id = $1`, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return s.internalToContestAnnouncement(&answer), err
}

func (s *DB) UpdateContestAnnouncement(ctx context.Context, announcementID int, text string) error {
	_, err := s.conn.Exec(ctx, "UPDATE contest_announcements SET announcement = $1 WHERE id = $2", text, announcementID)
	return err
}

func (s *DB) DeleteContestAnnouncement(ctx context.Context, announcementID int) error {
	_, err := s.conn.Exec(ctx, "DELETE FROM contest_announcements WHERE id = $1", announcementID)
	return err
}

func (s *DB) internalToContestQuestion(q *dbContestQuestion) *kilonova.ContestQuestion {
	return &kilonova.ContestQuestion{
		ID:         q.ID,
		AuthorID:   q.AuthorID,
		AskedAt:    q.CreatedAt,
		ContestID:  q.ContestID,
		Text:       q.Question,
		ResponedAt: q.RespondedAt,
		Response:   q.Response,
	}
}

func (s *DB) internalToContestAnnouncement(ann *dbContestAnnouncement) *kilonova.ContestAnnouncement {
	return &kilonova.ContestAnnouncement{
		ID:        ann.ID,
		CreatedAt: ann.CreatedAt,
		ContestID: ann.ContestID,
		Text:      ann.Announcement,
	}
}
