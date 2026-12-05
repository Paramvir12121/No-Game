-- Sub-tasks count in the task log as tasks of their own: ticking one
-- records it done that day, and closing a day records the sub-tasks left
-- undone as missed. subtask_id is the sub-task an entry is about (null:
-- the task itself). A daily task's sub-tasks are done for the day they
-- were ticked on, read from here, so they start each day unticked.
ALTER TABLE task_log ADD COLUMN subtask_id INTEGER;
DROP INDEX task_log_once;
CREATE UNIQUE INDEX task_log_once ON task_log (task_id, coalesce(subtask_id, 0), day, status);
CREATE INDEX task_log_subtask ON task_log (subtask_id);
-- A sub-task removed keeps its history, as a deleted task's does: its
-- entries no longer point at it or at its task (so they can't be taken
-- for the task's own).
CREATE TRIGGER subtasks_log_unlink BEFORE DELETE ON subtasks
BEGIN
    UPDATE task_log SET task_id = NULL, subtask_id = NULL WHERE subtask_id = OLD.id;
END;
