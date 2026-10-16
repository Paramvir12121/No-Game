-- Schedule history for the calendar's past days: a deleted or changed
-- schedule ends (ended_at) instead of disappearing, and the version that
-- replaces it is drawn from shown_from on (unix times, 0 = no limit).
ALTER TABLE schedules ADD COLUMN shown_from INTEGER NOT NULL DEFAULT 0;
ALTER TABLE schedules ADD COLUMN ended_at INTEGER NOT NULL DEFAULT 0;

-- When "Skip today" was used (unix time); 0 = the whole day.
ALTER TABLE schedule_exceptions ADD COLUMN skipped_at INTEGER NOT NULL DEFAULT 0;
