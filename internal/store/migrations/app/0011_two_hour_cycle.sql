-- Sources are read every two hours by default (was 15 minutes): background work is aligned
-- to one cycle so that a NAS can spin its disks down when nobody uses arrgo.
UPDATE sources SET interval_s = 7200 WHERE interval_s = 900;
