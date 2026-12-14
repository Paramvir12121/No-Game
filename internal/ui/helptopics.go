package ui

// The instructions, in topics: each page's "?" opens its own, the "What's
// this?" links open theirs, and Settings → Instructions lists them all,
// with a search. A paragraph per line break pair; "• " starts a point.

type helpTopic struct{ key, title, text string }

var helpTopics = []helpTopic{
	{"start", "Getting started", `No-Game helps you focus: it blocks distracting apps and websites while you work, and keeps your tasks, notes and focus time. Everything stays on this computer.

Three steps get you going:
• Choose what to block. Open Block lists (the eye icon at the bottom of the bar on the left). A list called "Games" is ready to use. To choose which list a focus session blocks, go to Settings → Blocking → Focus blocking.
• Choose how hard it should be to give up. The timer restriction (top of Settings → Timers) and the blocking restriction (top of Settings → Blocking) decide what you must do before you can stop a session or loosen blocking.
• Start focusing. Press START SESSION on Home, or the Space bar.

A short guide walks you through these steps the first time you open No-Game. You can open it again from Settings → Instructions.

If the window ever stops updating (some graphics drivers do this after the computer wakes from sleep), choose Restart No-Game from the tray icon's menu. Your timer and blocking carry on.`},

	{"home", "Home", `Home is your dashboard. It's made of panels: the timer, your tasks, Today, a note, ambient sounds, the clock and the music player.

Arranging Home
• The round buttons along the bottom show and hide each panel; Mini timer, beside Notes, swaps the window for the timer alone (Ctrl+M). More holds Lock (keeps the panels where they are), Full screen (F11), Reset (puts every panel back where it started) and Help.
• The mini timer is a small window with the timer and your current task, kept on top of your other windows. It's slightly see-through, and solid while your mouse is over it: drag it anywhere while you work. When no timer runs, it switches between Pomodoro and Flow (or press F), and the mouse wheel over the time changes the focus length a minute a notch. The round button starts, pauses and resumes; beside it are Stop, Skip during a break, Flow's break (with the break you've earned) and, during focus, your music. Click the task line (or press T) for today's tasks: tick them, and their sub-tasks (a task's arrow shows them; the current task's show at once), make a task current with its target, or add one. Stopping, and anything else that needs the unlock, is asked in the mini timer itself. Right-click it to switch the mode, show the tasks, play the music, keep it on top or see-through, or open No-Game. At its top right, one button minimizes it (the tray icon's Mini timer brings it back) and one brings No-Game back. With the keyboard: Space starts or pauses, F switches Pomodoro and Flow, T shows the tasks, M plays or pauses the music, Esc closes the tasks or brings No-Game back. Settings → Appearance can make No-Game open as the mini timer.
• Move a panel by dragging its background or the dots along its top. Resize it from any corner, or click it and nudge it with the arrow keys. Panels never overlap.

What the colours mean
• The same colours mean the same thing everywhere: amber is focus; green is a break (and productive time and tasks done); red-orange is blocking (and distractions and tasks not done). Your accent colour is used for buttons and selections.
• While you focus, the background warms slightly; on a break it cools.
• While a session runs, a line under the big clock says what's blocked and until when (or, on a break, when focus starts again).

The panels
• Today shows the day at a glance: focus time against your goal, Pomodoros, your streak, tasks done, what's blocked right now, your restrictions, and any changes waiting to take effect. Tap the restrictions or the waiting changes to open them in Settings.
• Tasks: type in "Create new task" and press Enter to add a to-do. The line under the field shows what will be added.
• Sounds: tap a sound to play it and tap again to stop it. Several can play at once, each with its own volume slider; All sounds sets them all. The mixes along the top play several sounds together. Save mix turns what's playing into a mix of your own. Right-click a mix to delete it; the built-in mixes can be brought back from the same menu.
• Music: drop music files or folders onto the window to add them. For a folder, you choose whether its songs also go into a new playlist named after it, into the current playlist, or nowhere else. The list button on the player opens your music: All songs, Favourites (starred songs) and your playlists. Click a song to play it, drag to reorder, and use its playlist button to add it to a playlist. No-Game keeps its own copy of each song, so it still plays if you move the original.`},

	{"timer", "The Pomodoro timer", `The Pomodoro timer alternates focus and breaks: focus, then a short break, and after a set number of focus sessions, a long break.

• The four steppers set the length of Focus, Short break and Long break, and how many focus sessions come before the long break (the same settings as in Settings → Timers → Pomodoro). You can make several changes in a row: each new value shows in your accent colour, and 2 seconds after your last click they're all saved together, with a single confirmation if your timer restriction asks for one.
• The row of icons shows the whole set: a tomato for each focus session, a clock for each short break and a star for the long break. The outlined icon is the step running now (or next), and its name appears under the row.
• START SESSION (or Space) starts the next step. While it runs, use Pause, Skip, Stop or +5 (five more minutes).
• A focus session blocks the list chosen in Settings → Blocking → Focus blocking. Stopping or skipping a session asks for your timer restriction; if the session is also blocking apps, it asks for whichever restriction is stricter.

When a break ends
• The timer waits for you. It shows how long it has been and what the next session will earn you (your goal, your streak, the next task), with two buttons: Start now and Done for now.
• After a short break, whatever the focus session blocked stays blocked until the next session starts or you choose Done for now. Done for now needs the same unlock as stopping a session.
• After 5 minutes, the line under the clock turns red-orange and the background cools, as a nudge.
• Settings → Timers can start the next focus session automatically, a minute after a break ends.

Sounds and notifications
• Sound cues mark the start and end of each step. Turn them on or off, and hear each one, in Settings → Timers → Pomodoro.
• A notification tells you when a session or a break ends, names the task you worked on, and celebrates milestones: your first session of the day, reaching your daily goal, keeping your streak and a new best streak. Set the name it uses and its tone (Calm, Encouraging or Minimal) in Settings → Timers → Notifications.`},

	{"flow", "The Flow timer", `Flow is for long, open-ended work. Instead of counting down, focus counts up from zero, and you earn break time as you go: by default 1 minute of break for every 5 minutes of focus (half minutes work too, like 1 per 3½).

All the numbers below are defaults; change them in Settings → Timers → Flow.
• You can take a break once a session has run for 10 minutes. The break lasts as long as the break time you've saved up, up to 20 minutes. End it early and the rest is kept for next time.
• Break time you don't use runs out 12 hours after the session that earned it.
• The long break unlocks after 90 minutes of focus since the last one, even across several sessions. While a session runs, the LONG button fills up from the left as you get closer; hover over it to see how much is left.
• A session ends on its own at 120 minutes.
• If there's no keyboard, mouse or game controller input for 15 minutes, the session pauses itself. When you come back, you're asked whether that time should count.
• Flow blocks exactly as a Pomodoro session does, and its time counts as focus everywhere.
• Changes that make Flow easier (shorter sessions, longer breaks, breaks earned faster) ask for your timer restriction. Changes that make it stricter apply straight away.`},

	{"tasks", "Tasks", `There are two kinds of task, each on its own tab.

• Daily tasks repeat: every day, on weekdays, on weekends, or on the days you choose. You tick them off once each day.
• To-dos are done once. They can have a due date, a priority (Low, Medium or High) and steps.

Adding tasks
• Type a task in the field and press Enter.
• The buttons under the field set a to-do's due date, priority and number of Pomodoros, or a daily task's days. They write short codes into the text, which you can also type yourself, for example "Read ch.4 !2 ~3 tomorrow 9am" (priority 2, 3 Pomodoros, due tomorrow at 9) or "Gym *mon *thu" (every Monday and Thursday). Type # to pick from tags you've used before.
• The line under the field shows exactly what will be added.

Working with tasks
• Drag a task to reorder it.
• A task's play button starts a focus session on it. On Home, the target button makes a task the current one, so the timer records time for it.
• Deleting a task offers Undo for a few seconds. To undo a tick, just untick the task.
• History shows the last 60 days: for each daily task, whether it was done on its days, and for each to-do, whether it was done or missed.`},

	{"notes", "Notes", `Keep as many notes as you like.

• New note opens a blank note; it's kept as soon as you write in it. Notes save themselves a moment after you stop typing, or straight away with Ctrl+S.
• Pin a note to keep it at the top of the list. Search finds notes by title or text.
• The bin moves a note to the trash, with Undo for a few seconds. The trash keeps notes for 30 days, so you can restore them or delete them for good.
• The note panel on Home shows one note. Click its name to switch to another.
• Settings → Appearance → Notes sets the font of your notes (the app's font, Atkinson Hyperlegible, PT Serif or IBM Plex Mono) and their text size.`},

	{"calendar", "Calendar", `The calendar shows one week at a time.

• Each day shows the time you focused, as blocks with their tasks, and the tasks you did and didn't do.
• Schedule blocks appear in their own colours. A schedule block blocks a list at the same times each week (overnight too, like 23:00–06:00). It can have start and end dates, skip particular dates, and start a focus session by itself.
• Click an empty hour to schedule a block there, or click a block to edit it. The Schedule blocks button lists them all, with Skip today, edit and delete; the Block lists button next to it opens the lists the blocks use (Ctrl+B too).
• Skipping a block that's running right now counts as a pause: pausing must be allowed, and it uses one of the day's pauses.`},

	{"lists", "Block lists", `A block list is a named group of programs and websites. Schedule blocks, focus sessions and Focus now each choose a list to block.

• Programs: add a program by its file name (steam.exe), by its full path, or with a pattern (*launcher*.exe, or C:\Games\* for a whole folder). Installed apps… lists the programs in the Start menu so you can tick several at once; Running apps… lists what's running now. You can also browse for a program or use the quick-add buttons. Windows' own programs are never blocked.
• Websites: type a site or paste a link. A site covers its subdomains too: youtube.com also blocks www.youtube.com and m.youtube.com. Websites are blocked in every browser that uses Windows' proxy setting, with no browser extension. When you try a blocked website, No-Game opens a page in your browser saying what is blocking it and until when, with the timer and your current task (at most once every 3 minutes for a site; Settings › Blocking › Focus blocking turns it off).
• Press Save to keep your changes. Adding items takes effect at once. Removing items from a list that a block is using may need an unlock and a wait, and isn't possible while a strict block uses the list (you can ask for it to happen once that block ends).
• Focus now… blocks a list for a set time. Pause blocking… pauses whatever is blocking now, within the day's allowed pauses.
• Delete list is at the bottom of the editor.`},

	{"stats", "Stats", `Stats shows your activity over the range chosen at the top right.

• The tiles show your focus time and daily average, productive time (apps and websites you've marked productive), Pomodoros, completed sessions, tasks done and how often something was blocked.
• The charts show focus per day against your goal, the last 12 months, when in the day you focus, computer time by category, tasks done and missed, time per task, the apps and sites you use most, why sessions were stopped, and what was blocked.
• Add study time records time you studied without the timer: pick how long with the slider (up to an hour), when you finished (just now, or earlier at a time you type), and the task with one tap (one of today's, No task, or Other… to type one). Today's log lists everything recorded today.
• Coming back from breaks shows how long it took you to start focusing again after each break, on average and day by day, and how each wait ended: you came back, the next session started by itself, you chose Done for now, or you didn't come back within 2 hours.
• Unlocks lists each time the timer or blocking was loosened, and the reason given.
• The daily table and the CSV export are at the bottom.`},

	{"settings", "Settings", `Settings has eight tabs.

• General: whether ticking a task's last sub-task ticks the task off, and the volume. Changes here are saved as you make them.
• Appearance: colours, the background image or video, Scale (how big everything is, from 50% to 200%; 150% is the standard size) and the clock. Changes here are saved as you make them.
• Timers: the timer restriction, then Pomodoro, Flow, the current task and your goals. Changes wait until you press Save; Revert undoes them.
• Blocking: the blocking restriction, then focus blocking, protection (the password, pauses and Advanced options) and what keeps No-Game running. Changes wait until you press Save.
• Tracking & data: app, website and phone app tracking (each lists its 30 most used, with a category to give each: productive, neutral or distracting; a phone app's is the same on the phone), backup and restore, importing and updates.
• Devices: pairing No-Game for Android with this computer, and the phones paired.
• Instructions: these instructions and the keyboard shortcuts.
• Attributions: credits for the sounds, fonts and libraries No-Game uses.

If a number is out of range, the reason appears under its field. A change that makes the timer or blocking easier asks for an unlock (see Restrictions and unlocking).`},

	{"restrictions", "Restrictions and unlocking", `Restrictions decide how hard it is to give up. There are two, each set with a slider at the top of its tab.

The timer restriction (Settings → Timers)
• Asked when you stop or skip a focus session, or make the timer easier.
• No restriction: nothing is asked.
• Wait: a countdown (5 seconds to 5 minutes), then Confirm.
• Strict: you type a string of random characters, 20 at first and longer with each timer unlock that day, up to 50. It never asks for the password.

The blocking restriction (Settings → Blocking)
• Asked when you pause blocking, use Skip today, stop Focus now, weaken a block or a list, loosen your protection, quit No-Game, restore a backup or import.
• Password: asks for the password, then gives you a moment to think it over.
• Wait: a countdown first, and optionally the password too.
• Strict: the random characters and the password.
• Custom: set each part yourself under Protection → Advanced.

Good to know
• If a focus session is also blocking apps, stopping it asks for whichever restriction is stricter.
• Raising a restriction needs nothing; lowering one needs an unlock at the current level.
• In the unlock dialog, Backspace fixes a typo in the characters, and a wrong character gives you a new set. Wrong passwords lock unlocking for 30 seconds, then 2 minutes, then 10; the dialog counts down.`},

	{"waiting", "Changes that wait", `Some changes only take effect after a wait, so a moment's impulse can pass before blocking gets weaker.

• A block is protected while it's on, while it's paused, and for a short time before it starts. Weakening a protected block or the list it uses (turning it off, shortening it, removing items from its list) needs an unlock and then waits 15 minutes.
• A strict block can't be weakened, paused or skipped while it's protected. The message says until when, and for a change to a block or list you can choose Do it then: the change waits until the block is over.
• At other times, weakening a strict block waits a day, as changing or removing the password does.
• What focus sessions block (Settings → Blocking → Focus blocking) can only be weakened with an unlock, even between sessions: choosing a list that blocks less or nothing, a weaker action, turning off blocking during or between sessions, or removing items from the list. Between sessions the change applies at once; during a session it waits.
• Changes waiting to take effect are listed in Settings → Blocking → Protection, each with a Cancel button. Home's Today panel shows how many there are.`},

	{"backup", "Backups and importing", `• Back up… (in Settings → Tracking & data) saves all your data in one .zip file: tasks and their history, block lists, schedules, settings, notes, music and the background.
• Restore… replaces everything in No-Game with a backup, then restarts the app. It needs an unlock and isn't possible while a strict block is protected. Your current password, restrictions and protection settings are kept.
• Import from No-Game-Python… reads the old app's settings file: its schedules, its blocked apps (as block lists), and its password if you haven't set one.
• A backup contains your password in plain text, just as No-Game's data does, so keep it somewhere others can't read.`},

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
