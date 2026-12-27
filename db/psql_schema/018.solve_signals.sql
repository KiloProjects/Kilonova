CREATE TABLE problem_views (
    user_id         bigint      NOT NULL REFERENCES users(id)    ON DELETE CASCADE,
    problem_id      bigint      NOT NULL REFERENCES problems(id) ON DELETE CASCADE,
    first_viewed_at timestamptz NOT NULL DEFAULT NOW(),
    focused_seconds integer     NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, problem_id)
);
CREATE INDEX problem_views_first_viewed ON problem_views (first_viewed_at);
CREATE INDEX problem_views_problem ON problem_views (problem_id);

-- Only the first reveal of each kind is kept.
CREATE TABLE problem_reveals (
    user_id     bigint      NOT NULL REFERENCES users(id)    ON DELETE CASCADE,
    problem_id  bigint      NOT NULL REFERENCES problems(id) ON DELETE CASCADE,
    kind        text        NOT NULL CHECK (kind IN ('hint', 'tags', 'editorial', 'solution', 'resource')),
    revealed_at timestamptz NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, problem_id, kind)
);
CREATE INDEX problem_reveals_revealed ON problem_reveals (revealed_at);
CREATE INDEX problem_reveals_problem ON problem_reveals (problem_id);

-- Content users submit, not activity data: never expires. A row without versus_problem_id
-- compares the problem with what the user usually solves; answer 1 means problem_id was harder.
CREATE TABLE difficulty_votes (
    user_id           bigint      NOT NULL REFERENCES users(id)    ON DELETE CASCADE,
    problem_id        bigint      NOT NULL REFERENCES problems(id) ON DELETE CASCADE,
    versus_problem_id bigint               REFERENCES problems(id) ON DELETE CASCADE,
    answer            smallint    NOT NULL CHECK (answer IN (-1, 0, 1)),
    used_help         boolean, -- NULL means not answered
    solved            boolean     NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX difficulty_votes_self ON difficulty_votes (user_id, problem_id) WHERE versus_problem_id IS NULL;
CREATE UNIQUE INDEX difficulty_votes_pair ON difficulty_votes (user_id, problem_id, versus_problem_id) WHERE versus_problem_id IS NOT NULL;
CREATE INDEX difficulty_votes_problem ON difficulty_votes (problem_id);
CREATE INDEX difficulty_votes_versus ON difficulty_votes (versus_problem_id) WHERE versus_problem_id IS NOT NULL;

-- What survives the retention job: counts that name no user.
CREATE TABLE problem_signal_aggregates (
    problem_id              bigint      PRIMARY KEY REFERENCES problems(id) ON DELETE CASCADE,
    viewers                 integer     NOT NULL DEFAULT 0,
    solvers                 integer     NOT NULL DEFAULT 0,
    tag_solvers             integer     NOT NULL DEFAULT 0,
    helped_solvers          integer     NOT NULL DEFAULT 0,
    focused_seconds_solvers bigint      NOT NULL DEFAULT 0,
    focused_seconds_others  bigint      NOT NULL DEFAULT 0,
    updated_at              timestamptz NOT NULL DEFAULT NOW()
);

ALTER TABLE users ADD COLUMN activity_opt_out boolean NOT NULL DEFAULT false;
