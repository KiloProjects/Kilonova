-- Stop running a subtask's tests once one of them scores 0%. It never changes a score, so existing problems get it too.
ALTER TABLE problems ADD COLUMN skip_failed_subtasks boolean NOT NULL DEFAULT true;
