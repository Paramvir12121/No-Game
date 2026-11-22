package ui

// The instructions, in topics: each page's "?" opens its own, the "What's
// this?" links open theirs, and Settings → Instructions lists them all,
// with a search. A paragraph per line break pair; "• " starts a point.

type helpTopic struct{ key, title, text string }

var helpTopics = []helpTopic{
	{"start", "Getting started", `No-Game blocks distracting apps and websites while you focus, and keeps your tasks, notes and focus time. Everything stays on this computer.

• Pick what to block. Block lists (the eye at the foot of the rail on the left) holds lists of programs and websites; "Games" comes ready. Settings → Blocking → Focus blocking picks the list a focus session blocks.
• Choose how hard loosening is: the timer restriction at the top of Settings → Timers, and the blocking restriction at the top of Settings → Blocking.
• Start a focus session: START SESSION on Home, or Space.

The getting-started guide walks through these three, after asking the name and tone the notifications use: it opens by itself the first time, and again from Settings → Instructions.

Should the window stop changing (it can after the computer wakes from sleep, with some graphics drivers), Restart No-Game in the tray menu starts it afresh: the timer and blocking carry on.`},

	{"home", "Home", `Home is made of panels: the timer, your tasks, Today, a note, ambient sounds, the clock and the music player.

• The round buttons at the bottom show and hide each panel. More opens Lock (keeps the panels in place), Full screen (F11), Reset (puts the panels back where they started) and Help.
• While a session runs, a line under the big clock says what it blocks and until when (or, on a break, when focus is back), in the session's colour. The session's own time and task are on the timer.
• Colours mean the same everywhere: amber is focus, green a break (and time on productive apps, tasks done), red-orange blocking (and distractions, tasks not done). Your accent colour is for buttons and what is selected. While you focus the background warms a little, and on a break it cools.
• Drag a panel by its background or the dots on its top edge; resize it from a corner; click it and use the arrow keys to nudge it. Panels never overlap.
• Today shows the day's numbers (focus against your goal, Pomodoros, the streak, tasks done), what is blocked now, how hard loosening is, and how many changes wait to take effect. Tap the restrictions or the changes waiting to open them in Settings.
• "Create new task" adds a to-do as you press Enter; the line under it says what it will add.
• Sounds: tap a sound to play it, again to stop it; several play together. Each sound playing gets a slider under the tiles, and All sounds sets them all (as Settings → Volume's Sounds does). A mix along the top plays its sounds at its volumes; Save mix keeps the sounds playing as a mix of your own, after the others. Right-click any mix to delete it; the ones that come with No-Game come back from the same menu.
• Music: drop music files or folders onto the window to add songs. For a folder you choose where its songs go besides All songs: a new playlist named after it, the current playlist, or nowhere else. The list button on the player opens Music: All songs, Favourites (the starred songs) and your playlists along the top, the most recent first. Click a song to play it, drag it to change the order, and use its playlist button to put it in a playlist. Songs are copied into No-Game's data folder, so they play on if the originals move.`},

	{"timer", "The Pomodoro timer", `Focus, then a short break; after the set number of focus sessions, a long break.

• The steppers set Focus, Short break, Long break and Long break after (how many focus sessions come before it), as Settings → Timers → Pomodoro does. Make as many changes as you like: a value you pick shows in the accent colour, and 2 seconds after your last click they are made together, with one confirmation if the timer's protection asks for one (as with Flow's).
• The row of icons is the set: a tomato for each focus session, a clock for each short break, a star for the long break. The outlined one is the one running or next, named under the row.
• START SESSION (or Space) starts the next step; Pause, Skip, Stop and +5 change a running one.
• A focus session blocks the list chosen in Settings → Blocking → Focus blocking. Stopping or skipping one asks the timer restriction, or, for a session that blocks apps, whichever of the timer and blocking restrictions asks more.
• When a break ends, the timer waits for you: it counts the time since, says what the next session earns (your goal, your streak, the next task), and offers Start now or Done for now. After a short break, what the focus session blocked stays blocked until the next session starts or you choose Done for now (Settings → Blocking → Focus blocking); Done for now then asks for the same unlock as stopping a session. The line under the clock turns ember after 5 minutes, and the scene cools.
• Settings → Timers can start the next focus session on its own, a minute after a break ends.
• Sound cues tell the start and end of each step; Settings → Timers → Pomodoro turns them on or off and plays them.
• A notification tells when a session or a break ends, naming the task, and marks the day: the first session, the daily goal reached, the streak kept, a new best streak. Settings → Timers → Notifications sets the name it calls you by and its tone: Calm, Encouraging or Minimal.`},

	{"flow", "The Flow timer", `Flow is for long, open-ended work: focus counts up from zero and earns break time as it goes, 1 minute per 5 minutes of focus unless you change it (in half minutes too: 1 per 3½).

• A break can be taken once a session has run 10 minutes, and lasts as long as the break time saved up (at most 20 minutes). Ending a break early keeps the rest for the next one.
• Break time not taken is lost 12 hours after the session that earned it.
• The long break opens after 90 minutes of focus since the last one, over several sessions if need be. While a session runs, LONG fills up from the left as that focus adds up; its tooltip says how much is left.
• A session ends at 120 minutes. After 15 minutes away from the keyboard, mouse and game controller it pauses itself; coming back asks whether that time counts.
• Flow blocks as a Pomodoro session does, and its time counts as focus everywhere.
• Changing Flow's numbers in a way that loosens it (shorter sessions, longer breaks, breaks earned faster) asks the timer restriction; a tighter change is made at once. All of it is under Settings → Timers → Flow.`},

	{"tasks", "Tasks", `Two kinds of task, each on its own tab:

• Daily tasks repeat every day, on weekdays, on weekends or on the days you pick, and are ticked off once a day.
• To-dos are done once, and can have a due date, a priority (Low, Medium or High) and steps.
• Type a task in the field and press Enter. The buttons under it set a to-do's due date, priority and pomodoros, or a daily task's days; they write the words into the text, which can be typed too: "Read ch.4 !2 ~3 tomorrow 9am", "Gym *mon *thu". Type # to be offered the tags used before.
• The line under the field says what will be added. Drag a task to reorder it. Its play button starts a focus session on it; on Home, the target button makes a task the current one, which the timer records time for.
• Deleting a task offers Undo for a few seconds; a task ticked off by mistake is unticked.
• History shows the last 60 days: each daily task done or not on its days, and each to-do done or missed.`},

	{"notes", "Notes", `As many notes as you like.

• New note opens a blank one, kept once you write in it. A note is saved a moment after you stop typing, and at once with Ctrl+S.
• Pinned notes stay at the top of the list; search finds notes by title or text.
• The bin moves a note to the trash, with Undo for a few seconds. The trash keeps notes 30 days, to restore or delete for good.
• Home's note panel shows one note; its name opens a menu of the others.
• Settings → Appearance → Notes sets the notes' font (the app's, Atkinson Hyperlegible, PT Serif or JetBrains Mono) and text size.`},

	{"calendar", "Calendar", `One week at a time.

• Each day shows the time focused, as blocks with their tasks, and the tasks done and not done.
• Schedule blocks are drawn in their colours: weekly times that block a list (overnight too, such as 23:00–06:00), with date ranges and skip dates. A block can start a focus session by itself.
• Click an empty hour to schedule a block there, or a block to edit it. Schedule blocks lists them all, with Skip today, edit and delete.
• Skipping a block that is on right now counts as a pause: pauses must be allowed, and it uses one of the day's.`},

	{"lists", "Block lists", `A block list is a group of programs and websites. Schedule blocks, focus sessions and Focus now each pick one.

• Programs: add a program by name (steam.exe), by full path, or with a pattern (*launcher*.exe, or C:\Games\* for a folder). Installed apps… lists the programs in the Start Menu to tick several at once; Running apps… lists the ones running; or browse for one, or use the quick-add buttons. Windows' own programs are never blocked.
• Websites: type a site or paste a link; youtube.com also covers www.youtube.com and m.youtube.com. They are blocked in every browser that follows Windows' proxy setting, with no extension.
• Press Save. Adding applies at once; taking items off a list a block is using may need an unlock and wait, and isn't possible while a strict block uses it (it can be made once that block ends).
• Focus now… blocks a list for a while; Pause blocking… pauses what is blocking now, within the day's pauses.
• Delete list is at the foot of the editor.`},

	{"stats", "Stats", `Stats shows the range chosen at the top right.

• Tiles: focus time, daily average, productive time (apps and websites marked productive), Pomodoros, completed sessions, tasks done and times blocked.
• Charts: focus per day against your goal, the last 12 months, when you focus, computer time by category, tasks done and missed, time by task, the apps and sites used most, why sessions were stopped, and what was blocked.
• The manual timer records work that doesn't fit a Pomodoro; Add time… records time afterwards; Today's log lists it.
• Coming back from breaks: how long it took to start focus again after each break, on average and day by day, and each break with how its wait ended (back, started on its own, Done for now, or not back within 2 hours).
• Unlocks lists each time the timer or blocking was loosened, and why.
• The daily table and CSV export are at the end.`},

	{"settings", "Settings", `• Appearance: colours, the background image or video, Scale (how big everything is, 50% to 200%, as Windows' Scale; 150% is the standard size), the clock, volume. Each change is saved as you make it.
• Timers: the timer restriction, then Pomodoro, Flow, the current task and your goals. Changes wait for Save; Revert takes them back.
• Blocking: the blocking restriction, then focus blocking, protection (the password, pauses, Advanced) and what keeps No-Game running. Changes wait for Save.
• Tracking & data: app and website tracking, backup and restore, importing, updates.
• Instructions: these instructions and the keyboard shortcuts. Attributions: credits for the sounds, fonts and libraries.

A number out of range is said under its field. A change that loosens the timer or blocking asks for an unlock (see Restrictions and unlocking).`},

	{"restrictions", "Restrictions and unlocking", `Two restrictions set how hard loosening is, each on a slider at the top of its tab.

• The timer restriction (Settings → Timers) is asked for stopping or skipping a focus session and for loosening the timer. No restriction asks nothing. Wait counts down first (5 seconds to 5 minutes), then Confirm. Strict asks for random characters to type, 20 at first and longer with each of the day's timer unlocks, at most 50. It never asks for the password.
• The blocking restriction (Settings → Blocking) is asked for pausing, Skip today, stopping Focus now, weakening a block or a list, loosening the protection, quitting, restoring a backup and importing. Password only asks for the password, then a moment to think it over. Wait counts down first, and can ask for the password too. Strict asks for the characters and the password. Custom is set one by one under Protection → Advanced.
• A focus session that blocks apps asks whichever of the two asks more.
• Raising a level needs nothing; lowering one takes an unlock at the level there is.
• In the unlock dialog, Backspace fixes a typo in the characters; unlocking with a wrong character brings a new set. Wrong passwords lock unlocking for 30 seconds, then 2 minutes, then 10, counted down in the dialog.`},

	{"waiting", "Changes that wait", `Some changes take effect only after a wait, so a moment's impulse passes before blocking is weakened.

• A block is protected while it is on, while it is paused, and in the protected time before it starts. Weakening a protected block or the list it uses (turning it off, shortening it, taking items off its list) needs an unlock, then waits 15 minutes.
• A strict block can't be weakened, paused or skipped while it is protected. Its refusal says until when, and a change to a block or list can be asked for then instead ("Do it then"): it waits until the block is over.
• At other times, weakening a strict block waits a day, as changing or removing the password does.
• What focus sessions block (Settings → Blocking → Focus sessions) is weakened only with an unlock, between sessions too: a list that blocks less or none, a weaker action, no blocking in breaks or between sessions, or items taken off the list they use. Between sessions it is made at once; during one it waits.
• The changes waiting are listed in Settings → Blocking → Protection, each with Cancel; Home's Today panel says how many there are.`},

	{"backup", "Backups and importing", `• Back up… (Settings → Tracking & data) saves one .zip file with all your data: tasks, history, block lists, schedules, settings, notes, music and the background.
• Restore… replaces all current data with a backup and restarts No-Game. It needs an unlock and isn't possible while a strict block is protected; the current password, restrictions and protection settings are kept.
• Import from No-Game-Python… reads the old app's config file: its schedules, its blocked apps as block lists, and its password if none is set.
• A backup holds your password in plain text, as the data does: keep it where others can't read it.`},

	{"shortcuts", "Keyboard shortcuts", ""}, // the table: shortcutHelp
}

// helpFor is the topic with key k.
func helpFor(k string) helpTopic {
	for _, t := range helpTopics {
		if t.key == k {
			return t
		}
	}
	panic("no help topic " + k)
}
