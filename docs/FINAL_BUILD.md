# Final build

Changes that must be in the final build. Each is added when it's decided,
and stays here until it's built; then it's marked built, with the commit.

| # | Change | Decided | Status |
|---|--------|---------|--------|
| 1 | **Backups: what goes in is optional.** The backup dialog lets the user choose whether to include music (songs and covers), background images, and background videos, each shown with its size. The database (tasks, notes, sessions, stats, settings) is always included. Today every backup takes all of them, so one can reach 1 GB or more. | 2026-11-29 | Not built |
| 2 | **Phone: Do Not Disturb during focus is an option, off by default.** In Phone settings, During focus. The phone never turns Do Not Disturb on unless the user turns this on. (docs/android/DESIGN.md, Phone settings) | 2026-11-29 | Built (9e9f4dd) |
| 3 | **Phone: a proper calendar.** The Calendar tab becomes a real calendar: a month view to move through, days to open, and each day's sessions (both devices), task due dates and the desktop's blocking schedules. Today it's a single day's list. Revised 2026-11-30: an hour-by-hour day view and a week view (Monday to Sunday) instead of a month view, moved through a day or a week at a time. | 2026-11-29 | Built (a6fad69) |
