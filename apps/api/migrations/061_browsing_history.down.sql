-- Dropping these loses every reader's resource history and the mirrored
-- switches. The feed cursor goes with them, so a re-applied 061 drains the
-- feed again from an empty cursor and rebuilds browsing_history_control.
BEGIN;
DROP TABLE IF EXISTS browsing_history_control;
DROP TABLE IF EXISTS resource_view_history;
DELETE FROM cron_state WHERE name = 'browsing_history_changes';
COMMIT;
